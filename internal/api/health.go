package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"go.opentelemetry.io/otel/attribute"

	"github.com/wiebe-xyz/funnelbarn/internal/metrics"
	"github.com/wiebe-xyz/funnelbarn/internal/tracing"
)

// healthPingTimeout bounds the liveness/readiness database ping. It must stay
// below the probes' timeoutSeconds in deploy/k8s/*/deployment.yaml, so that the
// prober waits for this handler's verdict instead of pre-empting it.
const healthPingTimeout = 2 * time.Second

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	// Ping on a context detached from the caller's cancellation. kube-probe
	// defaults to timeoutSeconds: 1 and the probes did not set it, so any ping
	// slower than a second was cancelled by the prober before this handler's
	// own budget expired. Ping then returned context.Canceled, which was logged
	// at Error and filed as a BugBarn issue whose entire message was "context
	// canceled" — the prober's clock, reported as a database fault, with no
	// trace of what the database was actually doing. Detached, a slow ping is
	// measured against our own budget: it either fails for a real reason, which
	// is logged at Warn and answered 503, or it succeeds.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), healthPingTimeout)
	defer cancel()

	if s.db != nil {
		start := time.Now()
		err := s.db.Ping(ctx)
		metrics.HealthPingSeconds.Observe(time.Since(start).Seconds())
		if err != nil {
			// The level comes from the stall tracker: Warn for a ping that
			// outruns its budget, such as during a node stall, which lost no
			// data and must not open an issue (FUN-59); Error once when the
			// stalls add up to an incident (spec 012 FR-024). The 503 below is
			// the signal the prober acts on.
			level, outage := s.pingOutage.Fail()
			slog.Log(ctx, level, "health check db ping failed", outage,
				"err", err, "handled", true, "timeout", healthPingTimeout.String())
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{
				"status": "unhealthy",
				"error":  "database unavailable",
				"time":   time.Now().UTC().Format(time.RFC3339),
			})
			return
		}
		if lasted, ok := s.pingOutage.Recover(); ok {
			slog.InfoContext(ctx, "health check db ping recovered", "lasted", lasted.Round(time.Millisecond).String())
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"time":    time.Now().UTC().Format(time.RFC3339),
		"version": s.version,
	})
}

// handleVersion reports what is running: the version the deploy stated
// (FUNNELBARN_VERSION), and the commit and build time baked into the binary.
// Deploy smokes compare it with what they just rolled out. It lives under /api
// so the ingress sends it to the API pods; a bare /version would reach the SPA.
func (s *Server) handleVersion(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"version": s.version,
		"commit":  s.commit,
		"built":   s.buildTime,
	})
}

// handleReady is the readiness probe. It answers 503 while the Ready gate
// fails, and otherwise as handleHealth does. The gate failing is expected while
// a writer migrates, so it logs at Warn.
func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	if s.ready != nil {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), healthPingTimeout)
		defer cancel()
		if err := s.ready(ctx); err != nil {
			slog.WarnContext(ctx, "not ready", "reason", err.Error(), "handled", true)
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{
				"status": "not_ready",
				"reason": err.Error(),
				"time":   time.Now().UTC().Format(time.RFC3339),
			})
			return
		}
	}
	s.handleHealth(w, r)
}

func (s *Server) handleGetProjectHealth(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("id")
	if projectID == "" {
		jsonError(w, "project id required", http.StatusBadRequest)
		return
	}
	ctx, span := tracing.StartSpan(r.Context(), "health.getProjectHealth",
		attribute.String("project.id", projectID),
	)
	defer span.End()

	health, err := s.projectHealth.GetProjectHealth(ctx, projectID)
	if err != nil {
		tracing.RecordError(span, err)
		slog.ErrorContext(ctx, "get project health", "project_id", projectID, "err", err)
		jsonError(w, "internal server error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, health)
}

func (s *Server) handleResetProjectHealth(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("id")
	if projectID == "" {
		jsonError(w, "project id required", http.StatusBadRequest)
		return
	}
	if err := s.projectHealth.ResetProjectHealth(r.Context(), projectID); err != nil {
		slog.ErrorContext(r.Context(), "reset project health", "project_id", projectID, "err", err)
		jsonError(w, "internal server error", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
