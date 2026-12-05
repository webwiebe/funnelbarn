package agents

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"
)

// ReadStore is the query side of the agents store. It holds only the read
// pool, and the slice has no write side.
type ReadStore struct {
	rdb *sql.DB
}

// NewStore returns the agents store over the read pool rdb. The write pool is
// unused because the slice only reads; it is accepted so every slice is
// constructed the same way.
func NewStore(_, rdb *sql.DB) *ReadStore {
	return &ReadStore{rdb: rdb}
}

var eventName = regexp.MustCompile(`^[a-z0-9_]+$`)

// agentEventsQuery builds the read with the names as literals. SQLite uses the
// partial index idx_events_agent_report (migration 00044) only when it can see
// which names are asked for, and bound parameters hide them (#630).
func agentEventsQuery(names []string) (string, error) {
	quoted := make([]string, len(names))
	for i, n := range names {
		if !eventName.MatchString(n) {
			return "", fmt.Errorf("agent events: %q is not an event name", n)
		}
		quoted[i] = "'" + n + "'"
	}
	return `SELECT name, occurred_at, session_id, COALESCE(user_id_hash, ''), COALESCE(properties, '')
		FROM events
		WHERE project_id = ? AND occurred_at >= ? AND occurred_at <= ?
		  AND name IN (` + strings.Join(quoted, ",") + `)
		ORDER BY occurred_at, rowid`, nil
}

// AgentEvents returns the project's events named in names that occurred in
// [from, to], oldest first. An event whose properties do not decode keeps an
// empty property map.
func (s *ReadStore) AgentEvents(ctx context.Context, projectID string, names []string, from, to time.Time) ([]AgentEvent, error) {
	if len(names) == 0 {
		return nil, nil
	}
	q, err := agentEventsQuery(names)
	if err != nil {
		return nil, err
	}
	start := time.Now()
	rows, err := s.rdb.QueryContext(ctx, q, projectID, from, to)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []AgentEvent
	var firstRow, decode time.Duration
	var propBytes int
	for rows.Next() {
		if len(out) == 0 {
			firstRow = time.Since(start)
		}
		var e AgentEvent
		var props string
		if err := rows.Scan(&e.Name, &e.OccurredAt, &e.SessionID, &e.UserIDHash, &props); err != nil {
			return nil, err
		}
		e.Properties = map[string]any{}
		if props != "" {
			began := time.Now()
			_ = json.Unmarshal([]byte(props), &e.Properties)
			decode += time.Since(began)
			propBytes += len(props)
		}
		out = append(out, e)
	}
	// The stages of the read, so a slow report shows where its time went (#630).
	slog.InfoContext(ctx, "agent events read", "rows", len(out), "props_bytes", propBytes,
		"first_row_ms", firstRow.Milliseconds(), "total_ms", time.Since(start).Milliseconds(),
		"decode_ms", decode.Milliseconds())
	return out, rows.Err()
}
