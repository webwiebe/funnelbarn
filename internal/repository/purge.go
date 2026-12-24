package repository

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

// purgeLimits bounds how long a retention purge keeps the write connection. The
// write pool has a single connection, and ingest waits while it is held.
type purgeLimits struct {
	batch    int           // rows per statement at the start
	minBatch int           // smallest batch a slow purge shrinks to
	budget   time.Duration // a slower statement halves the next batch
	timeout  time.Duration // a statement running longer is cut off
	pause    time.Duration // between statements, so queued writes run
}

var retentionLimits = purgeLimits{
	batch:    500,
	minBatch: 25,
	budget:   500 * time.Millisecond,
	timeout:  5 * time.Second,
	pause:    100 * time.Millisecond,
}

// retention is one retention delete. query takes its arguments from args, which
// gets the batch size of the statement.
type retention struct {
	table string
	query string
	args  func(cutoff time.Time, batch int) []any
	done  func(deleted, batch int) bool
}

// Events carry the time the sender gave, so rowid order says nothing about age.
// idx_events_occurred finds the old ones.
var oldEvents = retention{
	table: "events",
	query: `DELETE FROM events WHERE rowid IN
		(SELECT rowid FROM events WHERE occurred_at < ? LIMIT ?)`,
	args: func(cutoff time.Time, batch int) []any { return []any{cutoff, batch} },
	done: func(deleted, batch int) bool { return deleted < batch },
}

// An evaluation's created_at is the time it was stored, so the old rows are the
// ones with the lowest rowids. The delete looks at those only: flag_evaluations
// has no index that leads with created_at, and a search on it reads the whole
// table while it holds the write connection.
var oldEvaluations = retention{
	table: "flag_evaluations",
	query: `DELETE FROM flag_evaluations WHERE rowid IN
		(SELECT rowid FROM (SELECT rowid, created_at FROM flag_evaluations ORDER BY rowid LIMIT ?)
		 WHERE created_at < ?)`,
	args: func(cutoff time.Time, batch int) []any { return []any{batch, cutoff} },
	done: func(deleted, _ int) bool { return deleted == 0 },
}

// purge deletes what r names as older than cutoff, one small statement at a
// time, and returns the total deleted. It checks ctx between statements and
// returns the count so far together with ctx.Err() when the context ends.
func (s *Store) purge(ctx context.Context, r retention, cutoff time.Time, limits purgeLimits) (int64, error) {
	var total int64
	var longest time.Duration
	batch := limits.batch
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		n, took, err := s.purgeBatch(ctx, r.query, r.args(cutoff, batch), limits.timeout)
		longest = max(longest, took)
		cutOff := errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil
		switch {
		case cutOff && batch > limits.minBatch:
			// The statement rolled back. Try again with less.
		case err != nil:
			return total, fmt.Errorf("purge %s in batches of %d: %w", r.table, batch, err)
		default:
			total += int64(n)
			if r.done(n, batch) {
				slog.InfoContext(ctx, "retention purge", "table", r.table, "rows", total,
					"longest_statement", longest.Round(time.Millisecond).String())
				return total, nil
			}
		}
		if cutOff || took > limits.budget {
			batch = max(batch/2, limits.minBatch)
		}
		select {
		case <-ctx.Done():
		case <-time.After(limits.pause):
		}
	}
}

// purgeBatch runs one delete and returns how many rows went and how long the
// statement ran. Waiting for the write connection does not count towards the
// timeout.
func (s *Store) purgeBatch(ctx context.Context, query string, args []any, timeout time.Duration) (int, time.Duration, error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = conn.Close() }()

	stmtCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	started := time.Now()
	res, err := conn.ExecContext(stmtCtx, query, args...)
	took := time.Since(started)
	if err != nil {
		if stmtCtx.Err() != nil {
			err = stmtCtx.Err()
		}
		return 0, took, err
	}
	n, err := res.RowsAffected()
	return int(n), took, err
}

// PurgeOldEvents deletes events older than the given cutoff time and returns the number deleted.
func (s *Store) PurgeOldEvents(ctx context.Context, cutoff time.Time) (int64, error) {
	return s.purge(ctx, oldEvents, cutoff, retentionLimits)
}

// PurgeOldEvaluations deletes flag evaluations older than cutoff and returns the number deleted.
func (s *Store) PurgeOldEvaluations(ctx context.Context, cutoff time.Time) (int64, error) {
	return s.purge(ctx, oldEvaluations, cutoff, retentionLimits)
}
