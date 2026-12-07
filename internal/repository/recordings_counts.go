package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/wiebe-xyz/funnelbarn/internal/domain"
)

// recordingHostExpr extracts the host of recordings.page_url (stored as
// scheme://host/path, see enrich.RecordingPageURL). A row without a scheme
// separator groups under the empty host.
const recordingHostExpr = `CASE WHEN instr(page_url, '://') > 0
	THEN substr(substr(page_url, instr(page_url, '://') + 3), 1,
	            instr(substr(page_url, instr(page_url, '://') + 3) || '/', '/') - 1)
	ELSE '' END`

// RecordingCounts counts the recordings of a project that started in the
// window, grouped by environment and, with opts.ByHost, by page host. Each
// group carries the number of recordings, how many are playable (hold the full
// snapshot) and the newest start time. It reads counts and times only.
func (s *ReadStore) RecordingCounts(ctx context.Context, projectID string, opts domain.RecordingCountOpts) ([]domain.RecordingCount, error) {
	args := []any{projectID, opts.From, opts.To}
	envFilter := ""
	if opts.Environment != "" {
		envFilter = " AND environment = ?"
		args = append(args, opts.Environment)
	}
	hostSelect, group := "''", "environment"
	if opts.ByHost {
		hostSelect, group = recordingHostExpr, "environment, host"
	}
	q := fmt.Sprintf(`
		SELECT environment, host, COUNT(*), COALESCE(SUM(has_snapshot), 0), MAX(started_at)
		FROM (
			SELECT environment, has_snapshot, started_at, %s AS host
			FROM recordings
			WHERE project_id = ? AND started_at >= ? AND started_at <= ?%s
		)
		GROUP BY %s
		ORDER BY environment, host`, hostSelect, envFilter, group)

	rows, err := s.rdb.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.RecordingCount
	for rows.Next() {
		var c domain.RecordingCount
		var newest string
		if err := rows.Scan(&c.Environment, &c.Host, &c.Recordings, &c.Playable, &newest); err != nil {
			return nil, err
		}
		if c.NewestStartedAt, err = parseStoredTime(newest); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// parseStoredTime reads a DATETIME the driver returned as text, because an
// aggregate has no declared column type to convert by.
func parseStoredTime(v string) (time.Time, error) {
	for _, layout := range []string{
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05.999999999 -0700 MST",
		time.RFC3339Nano,
		"2006-01-02 15:04:05",
	} {
		if t, err := time.Parse(layout, v); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("parse stored time %q", v)
}
