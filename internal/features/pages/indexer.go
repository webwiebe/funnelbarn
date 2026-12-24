package pages

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/wiebe-xyz/funnelbarn/internal/writewatch"
)

const (
	// batchSize bounds one indexing transaction: the write pool has a single
	// connection, and ingest waits while it is held.
	batchSize = 500
	// writeBudget bounds how long one batch keeps the write connection. What
	// is not read by then waits for the next batch.
	writeBudget = time.Second
	// rewindRows is how far the indexer reads again when the row under its
	// cursor has gone. SQLite may reuse the rowids of deleted newest rows.
	rewindRows = 10000

	idleWait    = 15 * time.Second
	catchUpWait = 250 * time.Millisecond
	errorWait   = 5 * time.Minute
)

// Indexer derives page visits and daily totals from events. It runs in the
// writer only.
type Indexer struct {
	db        *sql.DB
	retention int // days; 0 keeps everything
	lastPurge time.Time
	budget    time.Duration // per batch
	behind    bool          // the last step left events unread
}

// NewIndexer returns an indexer over the write pool, keeping retentionDays of
// derived rows.
func NewIndexer(db *sql.DB, retentionDays int) *Indexer {
	return &Indexer{db: db, retention: retentionDays, budget: writeBudget}
}

// Run indexes until ctx ends. It reads batch after batch while behind, with a
// pause between them so queued writes run, and then waits for new events.
func (x *Indexer) Run(ctx context.Context) {
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
		case <-time.After(x.tick(ctx)):
		}
	}
}

// tick does one round of work and returns how long to wait before the next.
func (x *Indexer) tick(ctx context.Context) time.Duration {
	defer writewatch.Job("page indexer")()
	_, err := x.Step(ctx)
	rolled := 0
	if err == nil {
		rolled, err = x.Rollup(ctx)
	}
	if err == nil && time.Since(x.lastPurge) >= 24*time.Hour {
		if err = x.Purge(ctx, time.Now()); err == nil {
			x.lastPurge = time.Now()
		}
	}
	switch {
	case ctx.Err() != nil:
		return 0
	case err != nil:
		slog.Error("page indexer", "err", err)
		return errorWait
	case x.behind || rolled == rollupLimit:
		return catchUpWait
	}
	return idleWait
}

// Step indexes the next batch of events in one transaction and returns how many
// it read. A batch ends early when it has held the write connection for its
// budget, after at least one event.
func (x *Indexer) Step(ctx context.Context) (read int, err error) {
	tx, err := beginWrite(ctx, x.db)
	if err != nil {
		return 0, fmt.Errorf("begin: %w", err)
	}
	x.behind = false
	started := time.Now()
	defer func() {
		if rbErr := tx.Rollback(); rbErr != nil && !errors.Is(rbErr, sql.ErrTxDone) && err == nil {
			err = rbErr
		}
	}()

	batch, err := nextBatch(ctx, tx)
	if err != nil || len(batch) == 0 {
		return 0, err
	}
	done, err := applyWithin(ctx, tx, batch, started, x.budget)
	if err != nil {
		return 0, err
	}
	if err := saveCursor(ctx, tx, batch[done-1]); err != nil {
		return 0, fmt.Errorf("save cursor: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit: %w", err)
	}
	x.behind = done < len(batch) || len(batch) == batchSize
	return done, nil
}

// nextBatch returns the events after the cursor.
func nextBatch(ctx context.Context, tx *sql.Tx) ([]event, error) {
	after, err := cursor(ctx, tx)
	if err != nil {
		return nil, fmt.Errorf("cursor: %w", err)
	}
	batch, err := readEvents(ctx, tx, after)
	if err != nil {
		return nil, fmt.Errorf("read events: %w", err)
	}
	return batch, nil
}

// applyWithin applies events in order until the budget, counted from started, is
// used up, and returns how many it applied. It applies at least one.
func applyWithin(ctx context.Context, tx *sql.Tx, batch []event, started time.Time, budget time.Duration) (int, error) {
	for i, ev := range batch {
		if i > 0 && time.Since(started) >= budget {
			return i, nil
		}
		if err := apply(ctx, tx, ev); err != nil {
			return 0, fmt.Errorf("index event %s: %w", ev.id, err)
		}
	}
	return len(batch), nil
}

// saveCursor records the last event read.
func saveCursor(ctx context.Context, tx *sql.Tx, last event) error {
	const save = `INSERT INTO page_cursor (id, last_rowid, event_id) VALUES (1, ?, ?)
		ON CONFLICT (id) DO UPDATE SET last_rowid = excluded.last_rowid, event_id = excluded.event_id`
	_, err := tx.ExecContext(ctx, save, last.rowid, last.id)
	return err
}

// beginWrite starts a transaction that holds the write lock before its first
// read. A transaction that reads first fails with SQLITE_BUSY_SNAPSHOT when
// another connection, such as Litestream, commits before its first write, and
// busy_timeout does not cover that.
func beginWrite(ctx context.Context, db *sql.DB) (*sql.Tx, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE page_cursor SET id = id WHERE 0`); err != nil {
		return nil, errors.Join(err, tx.Rollback())
	}
	return tx, nil
}

// cursor returns the rowid to continue after.
func cursor(ctx context.Context, tx *sql.Tx) (int64, error) {
	var last int64
	var id string
	err := tx.QueryRowContext(ctx, `SELECT last_rowid, event_id FROM page_cursor WHERE id = 1`).Scan(&last, &id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var at string
	err = tx.QueryRowContext(ctx, `SELECT id FROM events WHERE rowid = ?`, last).Scan(&at)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if at == id {
		return last, nil
	}
	var newest int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(rowid), 0) FROM events`).Scan(&newest); err != nil {
		return 0, err
	}
	// Reading a row again changes nothing: visits are unique per event.
	last = min(last, newest)
	if last < rewindRows {
		return 0, nil
	}
	return last - rewindRows, nil
}
