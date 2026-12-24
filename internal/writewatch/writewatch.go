// Package writewatch reports when the database's write connection is not free.
// The write pool has one connection, so whatever keeps it makes ingest wait and,
// after enough attempts, park records as dead letters.
package writewatch

import (
	"context"
	"database/sql"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wiebe-xyz/funnelbarn/internal/bblog"
)

const (
	// Limit is how long a write may wait before it is reported.
	Limit = 5 * time.Second
	// Every is how often the write connection is tried.
	Every = 5 * time.Second
	// reportEvery is how often the longest of those tries is logged.
	reportEvery = 10 * time.Minute

	issue = "write connection held"
)

// probe takes the write lock and changes nothing.
const probe = `UPDATE page_cursor SET id = id WHERE 0`

var (
	mu      sync.Mutex
	running = map[string]int{}
)

// Job names a background job that is about to write, so that a report can say
// what ran while the connection was not free. Call the returned func when the
// job ends.
func Job(name string) (done func()) {
	mu.Lock()
	defer mu.Unlock()
	running[name]++
	return func() {
		mu.Lock()
		defer mu.Unlock()
		if running[name]--; running[name] == 0 {
			delete(running, name)
		}
	}
}

// jobs lists the background jobs running now.
func jobs() string {
	mu.Lock()
	defer mu.Unlock()
	names := make([]string, 0, len(running))
	for name := range running {
		names = append(names, name)
	}
	slices.Sort(names)
	return strings.Join(names, ", ")
}

// Watch tries the write connection until ctx ends.
func Watch(ctx context.Context, db *sql.DB) {
	seen := window{since: time.Now()}
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(Every):
			seen.add(ctx, Check(ctx, db, time.After(Limit)), time.Now())
		}
	}
}

// window collects the waits of one report period.
type window struct {
	since   time.Time
	longest time.Duration
	tries   int
}

// add records a wait, and logs and restarts the period when it is over. A hold
// shorter than the time between two tries can be missed.
func (w *window) add(ctx context.Context, waited time.Duration, now time.Time) {
	w.longest = max(w.longest, waited)
	w.tries++
	if now.Sub(w.since) < reportEvery {
		return
	}
	slog.InfoContext(ctx, "write connection waits",
		"longest", w.longest.Round(time.Millisecond).String(), "tries", w.tries)
	*w = window{since: now}
}

// Check takes the write connection once. When overdue fires before it has it,
// Check logs an Error, which opens a BugBarn issue, with the wait and the
// background jobs that were running then. It returns how long it waited.
func Check(ctx context.Context, db *sql.DB, overdue <-chan time.Time) (waited time.Duration) {
	started := time.Now()
	result := make(chan error, 1)
	go func() {
		_, err := db.ExecContext(ctx, probe)
		result <- err
	}()

	select {
	case err := <-result:
		if err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "write connection probe failed", "err", err)
		}
		return time.Since(started)
	case <-overdue:
	}
	during := jobs()
	err := <-result
	waited = time.Since(started)
	if ctx.Err() != nil {
		return waited
	}
	attrs := []any{
		bblog.Fingerprint(issue), "waited", waited.Round(time.Millisecond).String(),
		"jobs", during, "handled", true,
	}
	if err != nil {
		attrs = append(attrs, "err", err)
	}
	slog.ErrorContext(ctx, "the database write connection was not free", attrs...)
	return waited
}
