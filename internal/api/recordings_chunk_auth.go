package api

import (
	"context"
	"log/slog"
	"net/http"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/wiebe-xyz/funnelbarn/internal/domain"
	"github.com/wiebe-xyz/funnelbarn/internal/tracing"
)

// authenticateChunkKey resolves the API key on a chunk request to a project and
// opens the recordings.ingest_chunk span. On success the caller owns the span
// and ends it; on failure the response is written and no span is left open.
func (s *Server) authenticateChunkKey(w http.ResponseWriter, r *http.Request) (context.Context, trace.Span, string, bool) {
	projectID, _, ok := s.ingest.APIKeyProjectScope(r)
	if !ok {
		// Warn, not Error: a caller presenting a key we do not accept is not a
		// fault in this service. It happens routinely — rotated keys,
		// misconfigured clients, and crawlers poking the endpoint. bblog
		// forwards Error and above to BugBarn, so this stays out of the issue
		// list; a surge shows up as the 401 rate on this path in
		// funnelbarn_http_requests_total, which is where a rate belongs.
		slog.WarnContext(r.Context(), "recording chunk: unauthorized",
			"user_agent", r.Header.Get("User-Agent"),
			"request_id", RequestIDFromContext(r.Context()),
		)
		jsonError(w, "unauthorized", http.StatusUnauthorized)
		return nil, nil, "", false
	}

	ctx, span := tracing.StartSpan(r.Context(), "recordings.ingest_chunk",
		attribute.String("project.id", projectID),
	)

	// The global env-var key (FUNNELBARN_API_KEY) resolves with an empty
	// project ID. Recording chunks must be attributed to a specific project, so
	// this key cannot be used here. A common misconfiguration is setting
	// BUGBARN_FUNNELBARN_API_KEY (or equivalent cross-barn env vars) to the
	// global key instead of a per-project key from the project settings page.
	if projectID == "" {
		slog.WarnContext(ctx, "recording chunk: global API key cannot be used for recording; project-scoped key required",
			"user_agent", r.Header.Get("User-Agent"),
			"request_id", RequestIDFromContext(ctx),
		)
		jsonError(w, "recording requires a project-scoped API key — use the key from the project settings page, not the global FUNNELBARN_API_KEY", http.StatusUnauthorized)
		span.End()
		return nil, nil, "", false
	}
	return ctx, span, projectID, true
}

// loadChunkProject loads the project a chunk is filed under and writes the
// error response when it cannot.
func (s *Server) loadChunkProject(ctx context.Context, span trace.Span, w http.ResponseWriter, r *http.Request, projectID string) (domain.Project, bool) {
	proj, err := s.projects.GetProject(ctx, projectID)
	if err != nil {
		// A key that resolves to a project that no longer exists is a client
		// misconfiguration (404), not a server fault — log it so the case is
		// distinguishable, but keep it off the span's error count.
		if domain.IsNotFound(err) {
			slog.WarnContext(ctx, "recording chunk: project not found for API key",
				"project_id", projectID,
				"user_agent", r.Header.Get("User-Agent"),
				"request_id", RequestIDFromContext(ctx),
			)
		} else {
			tracing.RecordError(span, err)
		}
		mapServiceError(w, err, "handleIngestRecordingChunk")
		return domain.Project{}, false
	}
	return proj, true
}
