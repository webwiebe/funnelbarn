package pipeline

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"go.opentelemetry.io/otel/attribute"

	"github.com/wiebe-xyz/funnelbarn/internal/domain"
	"github.com/wiebe-xyz/funnelbarn/internal/geoip"
	"github.com/wiebe-xyz/funnelbarn/internal/metrics"
	"github.com/wiebe-xyz/funnelbarn/internal/repository"
	"github.com/wiebe-xyz/funnelbarn/internal/spool"
	"github.com/wiebe-xyz/funnelbarn/internal/tracing"
)

// errProcessRecord marks a record whose payload could not be turned into an
// event. It is retried like a persist failure, under its own log message.
var errProcessRecord = errors.New("process record")

// Applier turns one ingest record into stored rows. The spool worker
// calls it today; a queue consumer calls the same code, so both paths store a
// record the same way. Applying a record twice stores it once (PersistEvent
// skips a known ingest_id), so a redelivery is safe.
type Applier struct {
	Store  *repository.Store
	Geo    *geoip.Lookup
	Health *Monitor
}

// apply stores one record. geoEnabled is read once per batch by the caller.
//
// The error says what the caller should do with the record:
//   - nil: stored, or skipped as a duplicate.
//   - wraps domain.ErrProjectUnresolvable: it can never apply; dead-letter
//     it now instead of retrying.
//   - wraps ErrInvalidPayload: it can never apply either; dead-letter it
//     now, at Warn.
//   - wraps errProcessRecord, or any other error: retry it.
func (a *Applier) apply(ctx context.Context, record spool.Record, geoEnabled bool) error {
	event, err := SafeProcess(record)
	if err != nil {
		return fmt.Errorf("%w: %w", errProcessRecord, err)
	}

	eventStart := time.Now()

	// Each DB operation gets a 30s timeout so a stuck write can't block the worker.
	opCtx, opCancel := context.WithTimeout(ctx, 30*time.Second)
	defer opCancel()
	opCtx, span := tracing.StartSpan(opCtx, "worker.persist_event",
		attribute.String("ingest.id", record.IngestID),
		attribute.String("project.slug", record.ProjectSlug),
	)
	defer span.End()

	// Resolve project from the slug stored in the spool record.
	projectID, projectErr := resolveEventProject(opCtx, a.Store, record.ProjectSlug)
	switch {
	case projectErr == nil:
		event.ProjectID = projectID
	case errors.Is(projectErr, domain.ErrProjectUnresolvable):
		// Unrecoverable: retrying an insert that must fail the
		// project_id foreign key only burns attempts.
		tracing.RecordError(span, projectErr)
		slog.Error("worker dead-lettering record: project cannot be resolved",
			"err", projectErr, "handled", false,
			"ingest_id", record.IngestID,
			"project_slug", record.ProjectSlug,
			"event_name", event.Name,
		)
		return projectErr
	default:
		// A transient lookup failure (DB busy, timeout). Return it so the
		// record is retried and a dead letter names this cause.
		tracing.RecordError(span, projectErr)
		return fmt.Errorf("resolve project %q: %w", record.ProjectSlug, projectErr)
	}

	var geoResult *geoip.GeoResult
	if geoEnabled {
		geoResult = a.Geo.Lookup(event.ClientIP)
		// Geo is on but resolving nothing usually means the real
		// client IP isn't reaching us (proxy/forwarding config).
		hit := geoResult != nil && geoResult.CountryCode != ""
		metrics.GeoLookups.Inc()
		if hit {
			metrics.GeoHits.Inc()
		}
		if alert, n := a.Health.RecordGeo(hit); alert {
			slog.Error("geo enrichment resolved 0 countries over recent lookups; check FUNNELBARN_TRUSTED_PROXIES and client-IP forwarding",
				"handled", false, "lookups", n)
		}
	}

	err = PersistEvent(opCtx, a.Store, event, geoResult)
	metrics.EventProcessingDuration.Observe(time.Since(eventStart).Seconds())
	if err != nil {
		tracing.RecordError(span, err)
		return err
	}
	return nil
}

// applyEntries applies spool entries in order from offset and returns the new
// offset. It writes the cursor after each stored record. A failing record stops
// the batch so the next tick retries it; after maxRetries failures, or
// at once for an unresolvable project, the record is dead-lettered.
func (a *Applier) applyEntries(ctx context.Context, spoolDir string, entries []spool.RecordAtOffset, offset int64, retryCounts map[string]int) int64 {
	// Check geo_enabled once per batch to avoid a DB round-trip per event.
	geoEnabled := a.Geo != nil
	if geoEnabled {
		val, _, _ := a.Store.GetInstanceSetting(ctx, "geo_enabled")
		geoEnabled = val != "false"
	}

	for _, entry := range entries {
		if entry.Malformed != nil {
			offset = skipMalformed(spoolDir, entry, offset)
			continue
		}
		record := entry.Record

		err := a.apply(ctx, record, geoEnabled)
		if errors.Is(err, ErrInvalidPayload) {
			slog.Warn("worker dead-lettering record: invalid payload",
				"err", err, "handled", true, "ingest_id", record.IngestID)
			delete(retryCounts, record.IngestID)
			offset = deadLetterRecord(spoolDir, record, entry.EndOffset, "invalid_payload")
			continue
		}
		if errors.Is(err, domain.ErrProjectUnresolvable) {
			delete(retryCounts, record.IngestID)
			offset = deadLetterRecord(spoolDir, record, entry.EndOffset, "unresolved_project")
			continue
		}
		if err != nil {
			stage := "persist"
			if errors.Is(err, errProcessRecord) {
				stage = "process"
			}
			retryCounts[record.IngestID]++
			// Warn: the next tick tries again, and the dead-letter line below
			// is the Error. A stall of the disk fails one attempt and passes
			// the next, which must not open a BugBarn issue.
			slog.Warn("worker "+stage+" record",
				"ingest_id", record.IngestID,
				"attempt", retryCounts[record.IngestID],
				"err", err,
				"handled", true,
			)
			if retryCounts[record.IngestID] >= maxRetries {
				slog.Error("worker dead-lettering record after "+stage+" failures",
					"ingest_id", record.IngestID,
					"project_slug", record.ProjectSlug,
					"attempts", retryCounts[record.IngestID],
					"err", err,
				)
				delete(retryCounts, record.IngestID)
				offset = deadLetterRecord(spoolDir, record, entry.EndOffset, "dead_letter")
			} else {
				metrics.EventErrors.WithLabelValues("retry").Inc()
			}
			return offset
		}

		metrics.EventsProcessed.Inc()
		delete(retryCounts, record.IngestID)
		offset = entry.EndOffset
		if err := spool.WriteCursor(spoolDir, offset); err != nil {
			slog.Error("worker write cursor", "err", err)
		}
	}
	return offset
}

// resolveEventProject looks up the project a spool record belongs to. A record
// with no slug, or one whose slug can never resolve, comes back wrapped in
// domain.ErrProjectUnresolvable: events.project_id is NOT NULL REFERENCES
// projects(id), so persisting it could only ever fail the foreign key.
func resolveEventProject(ctx context.Context, store *repository.Store, slug string) (string, error) {
	if slug == "" {
		return "", fmt.Errorf("%w: spool record carries no project slug", domain.ErrProjectUnresolvable)
	}
	proj, err := store.EnsureProject(ctx, slug)
	if err != nil {
		return "", err
	}
	return proj.ID, nil
}
