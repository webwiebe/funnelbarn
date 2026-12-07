package api

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// --------------------------------------------------------------------------
// captureHandler is a slog.Handler that records all log records in memory.
// --------------------------------------------------------------------------

type captureHandler struct {
	mu      sync.Mutex
	records []slog.Record
	attrs   []slog.Attr
	groups  []string
}

func (h *captureHandler) Enabled(_ context.Context, _ slog.Level) bool { return true }

func (h *captureHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.records = append(h.records, r.Clone())
	return nil
}

func (h *captureHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	clone := &captureHandler{records: h.records}
	clone.attrs = append(clone.attrs, h.attrs...)
	clone.attrs = append(clone.attrs, attrs...)
	return clone
}

func (h *captureHandler) WithGroup(name string) slog.Handler {
	clone := &captureHandler{records: h.records}
	clone.groups = append(clone.groups, h.groups...)
	clone.groups = append(clone.groups, name)
	return clone
}

// loggedText returns all logged messages and attributes concatenated.
func (h *captureHandler) loggedText() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var sb strings.Builder
	for _, r := range h.records {
		sb.WriteString(r.Message)
		sb.WriteString(" ")
		r.Attrs(func(a slog.Attr) bool {
			sb.WriteString(a.Key)
			sb.WriteString("=")
			sb.WriteString(a.Value.String())
			sb.WriteString(" ")
			return true
		})
	}
	return sb.String()
}

// --------------------------------------------------------------------------
// TestRequestLoggerDoesNotLogPassword verifies that password fields submitted
// in a login request body are never written to the log output.
// --------------------------------------------------------------------------

func TestRequestLoggerDoesNotLogPassword(t *testing.T) {
	// Install a capturing slog handler as the global logger.
	capture := &captureHandler{}
	orig := slog.Default()
	slog.SetDefault(slog.New(capture))
	t.Cleanup(func() { slog.SetDefault(orig) })

	srv, _ := newTestServer(t)

	const secretPassword = "super-secret-password-12345"

	body, _ := json.Marshal(map[string]string{
		"username": "admin",
		"password": secretPassword,
	})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()

	srv.ServeHTTP(rr, req)

	logged := capture.loggedText()
	if strings.Contains(logged, secretPassword) {
		t.Errorf("password found in log output: %q", logged)
	}
}

// TestRequestIDInContext_PropagatedToHandlers verifies that request_id set in
// context is non-empty and has the expected format.
func TestRequestIDInContext_PropagatedToHandlers(t *testing.T) {
	// Verify that request_id set in context is non-empty
	var capturedID string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedID = RequestIDFromContext(r.Context())
		w.WriteHeader(200)
	})
	wrapped := requestLogger(handler)
	req := httptest.NewRequest("GET", "/test", nil)
	w := httptest.NewRecorder()
	wrapped.ServeHTTP(w, req)

	if capturedID == "" {
		t.Error("request_id was not propagated to handler context")
	}
	if len(capturedID) != 16 { // 8 bytes hex = 16 chars
		t.Errorf("unexpected request_id length: %d (value: %s)", len(capturedID), capturedID)
	}
}

// TestRequestIDPropagation verifies that the request_id is present in the
// context after requestLogger runs and can be retrieved by handlers.
func TestRequestIDPropagation(t *testing.T) {
	var capturedID string

	// A simple handler that reads the request ID from context.
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedID = RequestIDFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})

	handler := requestLogger(inner)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if capturedID == "" {
		t.Error("expected request_id in context, got empty string")
	}
	if len(capturedID) != 16 {
		t.Errorf("expected 16-char hex request_id, got %q (len %d)", capturedID, len(capturedID))
	}
}

// Every response says how long the server took, whether the handler sets the
// status itself or lets the first Write imply 200. The testing probe gates on
// this value instead of on the time the CI host measured.
func TestRequestLoggerSetsServerTiming(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"explicit status": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) },
		"implied status":  func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) },
	} {
		t.Run(name, func(t *testing.T) {
			rr := httptest.NewRecorder()
			requestLogger(h).ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/x", nil))

			got := rr.Header().Get("Server-Timing")
			if !strings.HasPrefix(got, "app;dur=") {
				t.Fatalf("Server-Timing = %q, want app;dur=<ms>", got)
			}
			if _, err := strconv.ParseFloat(strings.TrimPrefix(got, "app;dur="), 64); err != nil {
				t.Errorf("Server-Timing duration %q is not a number: %v", got, err)
			}
		})
	}
}

// A 5xx whose handler already logged the root cause at Error logs the
// "request failed" envelope at Warn, so one failure opens one BugBarn issue
// (FUN-60 and FUN-91 were the same R2 failure). A 5xx nobody explained stays
// at Error.
func TestRequestFailedLevelFollowsWhetherHandlerReported(t *testing.T) {
	for _, tc := range []struct {
		name     string
		reported bool
		want     slog.Level
	}{
		{"reported by the handler", true, slog.LevelWarn},
		{"unexplained", false, slog.LevelError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			capture := installCapture(t)
			h := requestLogger(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.reported {
					noteFailureReported(r.Context())
				}
				w.WriteHeader(http.StatusInternalServerError)
			}))
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/v1/x", nil))

			capture.mu.Lock()
			defer capture.mu.Unlock()
			for _, r := range capture.records {
				if r.Message == "request failed" {
					if r.Level != tc.want {
						t.Fatalf("level = %v, want %v", r.Level, tc.want)
					}
					return
				}
			}
			t.Fatal("no request failed line was logged")
		})
	}
}
