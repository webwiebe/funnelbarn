package bblog

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"runtime/debug"
	"time"
)

// ReportPanic sends a panic event to BugBarn if the endpoint and API key are configured.
// It reads from environment directly so it works even when the normal config is not initialized.
func ReportPanic(endpoint, apiKey string, r any) {
	if endpoint == "" || apiKey == "" {
		return
	}

	project := os.Getenv("FUNNELBARN_SELF_PROJECT")
	if project == "" {
		project = "funnelbarn"
	}

	body, _ := json.Marshal(panicEnvelope(r, time.Now()))

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/api/v1/events", bytes.NewReader(body))
	if err != nil {
		// Deliberately not using slog here: this runs during panic recovery, and
		// routing through the logging fan-out risks recursing back into a crash.
		fmt.Fprintln(os.Stderr, "bblog: ReportPanic: failed to build panic report request:", err)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-BugBarn-Api-Key", apiKey)
	req.Header.Set("X-BugBarn-Project", project)
	_, _ = http.DefaultClient.Do(req)
}

// panicEnvelope is the BugBarn event for a crash. BugBarn titles an issue from
// body and exception, so a payload without them arrives as an untitled error.
// The environment matches what the running service reports: FUNNELBARN_ENVIRONMENT,
// production when unset.
func panicEnvelope(r any, now time.Time) map[string]any {
	environment := os.Getenv("FUNNELBARN_ENVIRONMENT")
	if environment == "" {
		environment = "production"
	}
	message := fmt.Sprint(r)
	return map[string]any{
		"timestamp":    now.UTC().Format(time.RFC3339Nano),
		"severityText": "FATAL",
		"body":         "panic: " + message,
		"exception":    map[string]any{"type": "panic", "message": message},
		"attributes": map[string]any{
			"environment": environment,
			"stack":       string(debug.Stack()),
		},
		"sender": map[string]any{"sdk": map[string]any{"name": "funnelbarn.bblog", "version": "1"}},
	}
}
