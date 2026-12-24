package pages

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// rollupLimit bounds one round of recomputation. The rest stays marked.
const rollupLimit = 200

type pageDay struct {
	project, environment, day, page string
}

// Rollup recomputes the totals of marked page days, one short transaction each,
// and returns how many it did.
func (x *Indexer) Rollup(ctx context.Context) (int, error) {
	dirty, err := x.dirtyDays(ctx)
	if err != nil {
		return 0, fmt.Errorf("list dirty pages: %w", err)
	}
	for i, d := range dirty {
		if err := x.rollupDay(ctx, d); err != nil {
			return i, fmt.Errorf("roll up %s on %s: %w", d.page, d.day, err)
		}
	}
	return len(dirty), nil
}

func (x *Indexer) dirtyDays(ctx context.Context) ([]pageDay, error) {
	rows, err := x.db.QueryContext(ctx, `SELECT project_id, environment, day, page FROM page_dirty LIMIT ?`, rollupLimit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []pageDay
	for rows.Next() {
		var d pageDay
		if err := rows.Scan(&d.project, &d.environment, &d.day, &d.page); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (x *Indexer) rollupDay(ctx context.Context, d pageDay) (err error) {
	tx, err := x.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if rbErr := tx.Rollback(); rbErr != nil && !errors.Is(rbErr, sql.ErrTxDone) && err == nil {
			err = rbErr
		}
	}()

	const where = ` WHERE project_id = ? AND day = ? AND page = ? AND environment = ?`
	args := []any{d.project, d.day, d.page, d.environment}
	const insert = `INSERT INTO page_daily (project_id, environment, day, page, device,
			views, visits, returning_visits, entries, exits, engaged, bounces)
		SELECT project_id, environment, day, page, device,
			COUNT(*), COUNT(DISTINCT session_id), COUNT(DISTINCT CASE WHEN returning_visit THEN session_id END),
			SUM(is_entry), SUM(is_exit), SUM(engaged), SUM(is_entry AND is_exit AND NOT engaged)
		FROM page_visits` + where + ` GROUP BY device`
	for _, q := range []string{`DELETE FROM page_daily` + where, insert, `DELETE FROM page_dirty` + where} {
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Purge deletes derived rows older than the retention, in batches.
func (x *Indexer) Purge(ctx context.Context, now time.Time) error {
	if x.retention <= 0 {
		return nil
	}
	cutoff := now.AddDate(0, 0, -x.retention)
	day := cutoff.UTC().Format(time.DateOnly)
	for _, p := range []struct {
		query string
		arg   any
	}{
		{`DELETE FROM page_visits WHERE id IN (SELECT id FROM page_visits WHERE occurred_at < ? LIMIT ?)`, cutoff},
		{`DELETE FROM page_daily WHERE rowid IN (SELECT rowid FROM page_daily WHERE day < ? LIMIT ?)`, day},
	} {
		for {
			res, err := x.db.ExecContext(ctx, p.query, p.arg, batchSize)
			if err != nil {
				return fmt.Errorf("purge pages: %w", err)
			}
			n, err := res.RowsAffected()
			if err != nil {
				return fmt.Errorf("purge pages: %w", err)
			}
			if n < batchSize {
				break
			}
		}
	}
	return nil
}
