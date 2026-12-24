package pages

import (
	"context"
	"fmt"

	"github.com/wiebe-xyz/funnelbarn/internal/domain"
)

// Recordings is one screen of the recordings of sessions that saw a page,
// newest first.
type Recordings struct {
	Recordings []domain.Recording `json:"recordings"`
	Total      int64              `json:"total"`
	Limit      int                `json:"limit"`
	Offset     int                `json:"offset"`
}

// Only recordings that can be played, of sessions with a matching view. A
// filter that matches no view therefore matches no recording.
const matchingRecordings = ` FROM recordings
	WHERE project_id = ? AND is_bot = 0 AND has_snapshot = 1 AND chunk_count > 0
	AND session_id IN (SELECT session_id FROM v)`

// Recordings lists what can be watched for a page under the page's filters.
func (s *ReadStore) Recordings(ctx context.Context, q DetailQuery, limit, offset int) (Recordings, error) {
	with, args := q.matching()
	args = append(args, q.ProjectID)
	out := Recordings{Recordings: []domain.Recording{}, Limit: limit, Offset: offset}
	if err := s.rdb.QueryRowContext(ctx, with+`SELECT COUNT(*)`+matchingRecordings, args...).Scan(&out.Total); err != nil {
		return Recordings{}, fmt.Errorf("page recordings: count: %w", err)
	}

	rows, err := s.rdb.QueryContext(ctx, with+`SELECT id, project_id, session_id, environment,
			first_chunk_index, last_chunk_index, chunk_count, has_snapshot, duration_ms, started_at, ended_at, created_at,
			device_type, user_agent, is_bot, page_url`+matchingRecordings+`
		ORDER BY started_at DESC, id LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return Recordings{}, fmt.Errorf("page recordings: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var r domain.Recording
		if err := rows.Scan(&r.ID, &r.ProjectID, &r.SessionID, &r.Environment,
			&r.FirstChunkIndex, &r.LastChunkIndex, &r.ChunkCount, &r.HasSnapshot, &r.DurationMs, &r.StartedAt, &r.EndedAt, &r.CreatedAt,
			&r.DeviceType, &r.UserAgent, &r.IsBot, &r.PageURL); err != nil {
			return Recordings{}, fmt.Errorf("page recordings: %w", err)
		}
		out.Recordings = append(out.Recordings, r)
	}
	if err := rows.Err(); err != nil {
		return Recordings{}, fmt.Errorf("page recordings: %w", err)
	}
	return out, nil
}
