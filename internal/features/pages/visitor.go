package pages

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/wiebe-xyz/funnelbarn/internal/domain"
)

// ErrNoVisitor means no page view carries the session that was asked for.
var ErrNoVisitor = errors.New("visitor not found")

// maxSteps bounds the events returned for one screen of visits.
const maxSteps = 2000

// Visitor is everything one visitor did, newest visit first.
type Visitor struct {
	VisitorRow
	Sessions []Visit `json:"sessions"`
	// Truncated says the visits shown have more events than are listed.
	Truncated bool `json:"truncated"`
	Limit     int  `json:"limit"`
	Offset    int  `json:"offset"`
}

// Visit is one session of a visitor.
type Visit struct {
	SessionID string    `json:"session_id"`
	Started   time.Time `json:"started"`
	Source    string    `json:"source"`
	Campaign  string    `json:"campaign"`
	Views     int64     `json:"views"`
	// Recordings are those of this session that can be played.
	Recordings []domain.Recording `json:"recordings"`
	Steps      []Step             `json:"steps"`
}

// Step is one event of a visit, in the order it happened.
type Step struct {
	Name       string          `json:"name"`
	Page       string          `json:"page"`
	At         time.Time       `json:"at"`
	Properties json.RawMessage `json:"properties,omitempty"`
}

// visitorSessions finds the session ids of the visitor behind one session, by
// the same rule the visitor list groups on.
func (s *ReadStore) visitorSessions(ctx context.Context, projectID, sessionID string) (string, []any, error) {
	var person, device, browser, os, ip string
	err := s.rdb.QueryRowContext(ctx, `SELECT
			(SELECT COALESCE(MAX(u.user_id_hash), '') FROM page_visits u
				WHERE u.project_id = p.project_id AND u.session_id = p.session_id),
			p.device, p.browser, p.os,
			COALESCE((SELECT s.ip FROM sessions s WHERE s.id = p.session_id AND s.project_id = p.project_id), '')
		FROM page_visits p WHERE p.project_id = ? AND p.session_id = ?
		ORDER BY p.occurred_at DESC, p.id DESC LIMIT 1`, projectID, sessionID).
		Scan(&person, &device, &browser, &os, &ip)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, ErrNoVisitor
	}
	if err != nil {
		return "", nil, err
	}
	switch {
	case person != "":
		return `SELECT session_id FROM page_visits WHERE project_id = ? AND user_id_hash = ? AND user_id_hash <> ''`,
			[]any{projectID, person}, nil
	case ip != "":
		return `SELECT p.session_id FROM sessions s
				JOIN page_visits p ON p.project_id = s.project_id AND p.session_id = s.id
				WHERE s.ip = ? AND s.project_id = ? AND p.device = ? AND p.browser = ? AND p.os = ?
				AND NOT EXISTS (SELECT 1 FROM page_visits u
					WHERE u.project_id = p.project_id AND u.session_id = p.session_id AND u.user_id_hash <> '')`,
			[]any{ip, projectID, device, browser, os}, nil
	default:
		return `SELECT ?`, []any{sessionID}, nil
	}
}

// Visitor reads the visitor behind a session: limit visits from offset.
func (s *ReadStore) Visitor(ctx context.Context, projectID, environment, sessionID string, limit, offset int) (Visitor, error) {
	sessions, args, err := s.visitorSessions(ctx, projectID, sessionID)
	if err != nil {
		return Visitor{}, fmt.Errorf("visitor: %w", err)
	}
	with := `WITH v AS MATERIALIZED (SELECT * FROM page_visits WHERE project_id = ? AND session_id IN (` + sessions + `)`
	args = append([]any{projectID}, args...)
	if environment != "" {
		with += ` AND environment = ?`
		args = append(args, environment)
	}
	with += `) `

	out := Visitor{Sessions: []Visit{}, Limit: limit, Offset: offset}
	if out.VisitorRow, err = s.visitorTotals(ctx, with, args); err != nil {
		return Visitor{}, fmt.Errorf("visitor: totals: %w", err)
	}
	if out.Sessions, err = s.visits(ctx, with, args, limit, offset); err != nil {
		return Visitor{}, fmt.Errorf("visitor: visits: %w", err)
	}
	if out.Truncated, err = s.steps(ctx, projectID, out.Sessions); err != nil {
		return Visitor{}, fmt.Errorf("visitor: events: %w", err)
	}
	if err := s.visitRecordings(ctx, projectID, out.Sessions); err != nil {
		return Visitor{}, fmt.Errorf("visitor: recordings: %w", err)
	}
	return out, nil
}

// visitorTotals describes the visitor as of their latest view in v.
func (s *ReadStore) visitorTotals(ctx context.Context, with string, args []any) (VisitorRow, error) {
	var v VisitorRow
	err := s.rdb.QueryRowContext(ctx, with+`, n AS (
			SELECT COUNT(DISTINCT session_id) AS visits, COUNT(*) AS views, COUNT(DISTINCT page) AS pages,
				SUM(engaged) AS engaged, MAX(user_id_hash) <> '' AS identified,
				(SELECT id FROM v ORDER BY occurred_at, id LIMIT 1) AS first_id,
				(SELECT id FROM v ORDER BY occurred_at DESC, id DESC LIMIT 1) AS last_id
			FROM v
		)
		SELECT e.session_id, COALESCE(s.ip, ''), e.country, e.device, e.browser, e.os, e.connection_class,
			n.identified, n.visits, n.views, n.pages, n.engaged, f.occurred_at, e.occurred_at
		FROM n
		JOIN page_visits f ON f.id = n.first_id
		JOIN page_visits e ON e.id = n.last_id
		LEFT JOIN sessions s ON s.id = e.session_id AND s.project_id = e.project_id`, args...).
		Scan(&v.SessionID, &v.IP, &v.Country, &v.Device, &v.Browser, &v.OS, &v.Connection,
			&v.Identified, &v.Visits, &v.Views, &v.Pages, &v.Engaged, &v.FirstSeen, &v.LastSeen)
	// A visitor with nothing in the chosen environment is not found there.
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNoVisitor
	}
	return v, err
}

func (s *ReadStore) visits(ctx context.Context, with string, args []any, limit, offset int) ([]Visit, error) {
	rows, err := s.rdb.QueryContext(ctx, with+`, n AS (
			SELECT session_id, COUNT(*) AS views, MIN(id) AS first_id FROM v GROUP BY session_id
		)
		SELECT n.session_id, f.occurred_at, f.source, f.utm_campaign, n.views
		FROM n JOIN page_visits f ON f.id = n.first_id
		ORDER BY f.occurred_at DESC, n.session_id LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Visit{}
	for rows.Next() {
		v := Visit{Recordings: []domain.Recording{}, Steps: []Step{}}
		if err := rows.Scan(&v.SessionID, &v.Started, &v.Source, &v.Campaign, &v.Views); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// ofSessions is the IN list and arguments that select the shown visits, and
// where each visit sits.
func ofSessions(projectID string, visits []Visit) (string, []any, map[string]int) {
	args := []any{projectID}
	at := map[string]int{}
	for i, v := range visits {
		args = append(args, v.SessionID)
		at[v.SessionID] = i
	}
	return ` WHERE project_id = ? AND session_id IN (?` + strings.Repeat(`,?`, len(visits)-1) + `)`, args, at
}

func (s *ReadStore) steps(ctx context.Context, projectID string, visits []Visit) (bool, error) {
	if len(visits) == 0 {
		return false, nil
	}
	where, args, at := ofSessions(projectID, visits)
	rows, err := s.rdb.QueryContext(ctx, `SELECT session_id, name, COALESCE(url, ''), occurred_at, COALESCE(properties, '')
		FROM events`+where+` ORDER BY occurred_at, rowid LIMIT ?`, append(args, maxSteps+1)...)
	if err != nil {
		return false, err
	}
	defer func() { _ = rows.Close() }()
	read := 0
	for rows.Next() {
		var session, url, properties string
		var step Step
		if err := rows.Scan(&session, &step.Name, &url, &step.At, &properties); err != nil {
			return false, err
		}
		if read++; read > maxSteps {
			return true, nil
		}
		step.Page, _ = Key(url)
		if json.Valid([]byte(properties)) {
			step.Properties = json.RawMessage(properties)
		}
		v := &visits[at[session]]
		v.Steps = append(v.Steps, step)
	}
	return false, rows.Err()
}

func (s *ReadStore) visitRecordings(ctx context.Context, projectID string, visits []Visit) error {
	if len(visits) == 0 {
		return nil
	}
	where, args, at := ofSessions(projectID, visits)
	rows, err := s.rdb.QueryContext(ctx, `SELECT `+recordingColumns+` FROM recordings`+where+`
		AND is_bot = 0 AND has_snapshot = 1 AND chunk_count > 0 ORDER BY started_at, id`, args...)
	if err != nil {
		return err
	}
	found, err := scanRecordings(rows)
	if err != nil {
		return err
	}
	for _, r := range found {
		v := &visits[at[r.SessionID]]
		v.Recordings = append(v.Recordings, r)
	}
	return nil
}
