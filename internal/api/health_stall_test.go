package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// flippingPinger fails while down is set.
type flippingPinger struct{ down bool }

func (p *flippingPinger) Ping(context.Context) error {
	if p.down {
		return context.DeadlineExceeded
	}
	return nil
}

// A disk stall that lasts is an incident: the pings that fail add up to the
// outage threshold and the next one logs at Error, once. A single failed ping
// stays at Warn (FUN-59), and recovery is logged at Info.
func TestHealthPingStallReachesErrorOnlyWhenItLasts(t *testing.T) {
	capture := installCapture(t)
	srv, _ := newTestServer(t)
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	srv.pingOutage.Now = func() time.Time { return now }
	pinger := &flippingPinger{down: true}
	srv.db = pinger

	probe := func() int {
		rr := httptest.NewRecorder()
		srv.handleHealth(rr, httptest.NewRequest(http.MethodGet, "/api/v1/health", nil))
		return rr.Code
	}
	count := func(level slog.Level) int {
		n := 0
		for _, l := range levelsLogged(capture) {
			if l == level {
				n++
			}
		}
		return n
	}

	if code := probe(); code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", code)
	}
	if count(slog.LevelError) != 0 || count(slog.LevelWarn) != 1 {
		t.Fatalf("one failed ping must log one Warn and no Error: %s", capture.loggedText())
	}

	for i := 0; i < 4; i++ { // probes every 10s: the stall reaches 40s
		now = now.Add(10 * time.Second)
		probe()
	}
	if count(slog.LevelError) != 1 {
		t.Fatalf("a stall of 40s must log Error once, got %d: %s", count(slog.LevelError), capture.loggedText())
	}

	pinger.down = false
	now = now.Add(10 * time.Second)
	if code := probe(); code != http.StatusOK {
		t.Fatalf("status after recovery = %d, want 200", code)
	}
	if !strings.Contains(capture.loggedText(), "ping recovered lasted=40s") {
		t.Errorf("recovery must be logged with how long the stall lasted: %s", capture.loggedText())
	}
}

// A ping that fails for a reason other than a stall also feeds the tracker, so
// the first failure is a Warn and the answer stays 503.
func TestHealthPingOtherFailureAnswers503AtWarn(t *testing.T) {
	capture := installCapture(t)
	srv, _ := newTestServer(t)
	srv.db = &ctxRecordingPinger{err: errors.New("disk I/O error")}

	rr := httptest.NewRecorder()
	srv.handleHealth(rr, httptest.NewRequest(http.MethodGet, "/api/v1/health", nil))
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rr.Code)
	}
	for _, l := range levelsLogged(capture) {
		if l >= slog.LevelError {
			t.Errorf("first failed ping logged at %v: %s", l, capture.loggedText())
		}
	}
}
