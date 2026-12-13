package repository

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/wiebe-xyz/funnelbarn/internal/domain"
)

// OrphanCounts reports rows whose project_id matches no project. Every read
// path is project-scoped, so such rows are unreachable: stored, indexed and
// backed up, but invisible to the product. 372 of them accumulated over three
// weeks in June 2026 and went unnoticed until an audit two months later.
type OrphanCounts struct {
	Events   int64
	Sessions int64
	Funnels  int64
	// APIKeys counts keys whose project is gone. Unlike the others these are
	// not merely unreachable — until #257 they still authenticated, so every
	// event they admitted was accepted with a 202 and then dead-lettered.
	APIKeys int64
}

// Total returns the number of orphaned rows across all tables.
func (o OrphanCounts) Total() int64 {
	return o.Events + o.Sessions + o.Funnels + o.APIKeys
}

// CountOrphanedRows counts rows whose project_id matches no row in projects.
// Foreign keys and a BEFORE-INSERT trigger both refuse these now, so a non-zero
// result means a guard has been bypassed and is worth an alert, not a metric.
func (s *ReadStore) CountOrphanedRows(ctx context.Context) (OrphanCounts, error) {
	const q = `
		SELECT
			(SELECT COUNT(*) FROM events   e WHERE NOT EXISTS (SELECT 1 FROM projects p WHERE p.id = e.project_id)),
			(SELECT COUNT(*) FROM sessions s WHERE NOT EXISTS (SELECT 1 FROM projects p WHERE p.id = s.project_id)),
			(SELECT COUNT(*) FROM funnels  f WHERE NOT EXISTS (SELECT 1 FROM projects p WHERE p.id = f.project_id)),
			(SELECT COUNT(*) FROM api_keys k WHERE NOT EXISTS (SELECT 1 FROM projects p WHERE p.id = k.project_id))`
	var out OrphanCounts
	if err := s.rdb.QueryRowContext(ctx, q).Scan(&out.Events, &out.Sessions, &out.Funnels, &out.APIKeys); err != nil {
		return OrphanCounts{}, err
	}
	return out, nil
}

// ListEvents returns a paginated list of events for a project.
func (s *ReadStore) ListEvents(ctx context.Context, projectID string, limit, offset int) ([]domain.Event, error) {
	return s.ListEventsFiltered(ctx, projectID, domain.EventListFilter{}, limit, offset)
}

// eventWindow is the filter every event read shares: one project, a time range
// and an optional environment (empty keeps every environment). limit applies to
// the top-N reads and falls back to 10 when it is not positive.
type eventWindow struct {
	project  string
	env      string
	from, to time.Time
	limit    int
}

// envPredicate is the optional environment filter and its two arguments.
func envPredicate(env string) (string, []any) {
	return "(? = '' OR environment = ?)", []any{env, env}
}

// where returns the WHERE condition for the window and its arguments, in the
// order the placeholders appear.
func (w eventWindow) where() (string, []any) {
	envSQL, envArgs := envPredicate(w.env)
	return "project_id = ? AND occurred_at >= ? AND occurred_at <= ? AND " + envSQL,
		append([]any{w.project, w.from, w.to}, envArgs...)
}

// topN is the row limit of a top-N read.
func (w eventWindow) topN() int {
	if w.limit <= 0 {
		return 10
	}
	return w.limit
}

// CountEvents returns the total event count for a project in a time range.
func (s *ReadStore) CountEvents(ctx context.Context, projectID string, from, to time.Time, env string) (int64, error) {
	return countWindow(ctx, s.rdb, eventWindow{project: projectID, from: from, to: to, env: env}, "COUNT(*)")
}

// countWindow runs SELECT <expr> FROM events over the window and scans one
// integer. expr is an internal constant, never user input.
func countWindow(ctx context.Context, db *sql.DB, w eventWindow, expr string) (int64, error) {
	cond, args := w.where()
	var n int64
	err := db.QueryRowContext(ctx, fmt.Sprintf("SELECT %s FROM events WHERE %s", expr, cond), args...).Scan(&n)
	return n, err
}

// queryList runs q and collects one value per row with scan. It returns a nil
// slice when no row matches, like the hand-written loops it replaces.
func queryList[T any](ctx context.Context, db *sql.DB, q string, args []any, scan func(*sql.Rows) (T, error)) ([]T, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []T
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// TopPages returns the most visited pages for a project in a time range.
func (s *ReadStore) TopPages(ctx context.Context, projectID string, from, to time.Time, limit int, env string) ([]domain.PageStat, error) {
	w := eventWindow{project: projectID, from: from, to: to, env: env, limit: limit}
	cond, args := w.where()
	q := `
		SELECT COALESCE(url, '(unknown)'), COUNT(*) as views
		FROM events
		WHERE ` + cond + `
		GROUP BY url
		ORDER BY views DESC
		LIMIT ?`
	return queryList(ctx, s.rdb, q, append(args, w.topN()), func(rows *sql.Rows) (ps domain.PageStat, err error) {
		err = rows.Scan(&ps.URL, &ps.Views)
		return
	})
}

// TopReferrers returns the most common referrer domains.
func (s *ReadStore) TopReferrers(ctx context.Context, projectID string, from, to time.Time, limit int, env string) ([]domain.ReferrerStat, error) {
	w := eventWindow{project: projectID, from: from, to: to, env: env, limit: limit}
	cond, args := w.where()
	q := `
		SELECT COALESCE(referrer_domain, '(direct)'), COUNT(*) as visits
		FROM events
		WHERE ` + cond + `
		GROUP BY referrer_domain
		ORDER BY visits DESC
		LIMIT ?`
	return queryList(ctx, s.rdb, q, append(args, w.topN()), func(rows *sql.Rows) (rs domain.ReferrerStat, err error) {
		err = rows.Scan(&rs.Domain, &rs.Visits)
		return
	})
}

// topUTMColumn executes the common UTM breakdown query for the given column.
// column is an internal constant (utm_source, utm_medium, utm_campaign) — never user input.
func topUTMColumn(ctx context.Context, db *sql.DB, w eventWindow, column string) ([]domain.UTMStat, error) {
	cond, args := w.where()
	q := fmt.Sprintf(`
		SELECT COALESCE(%s, '(none)'), COUNT(*) as count
		FROM events
		WHERE %s AND %s != ''
		GROUP BY %s
		ORDER BY count DESC
		LIMIT ?`, column, cond, column, column)
	return queryList(ctx, db, q, append(args, w.topN()), func(rows *sql.Rows) (us domain.UTMStat, err error) {
		err = rows.Scan(&us.Value, &us.Count)
		return
	})
}

// TopUTMSources returns the most common UTM sources.
func (s *ReadStore) TopUTMSources(ctx context.Context, projectID string, from, to time.Time, limit int, env string) ([]domain.UTMStat, error) {
	return topUTMColumn(ctx, s.rdb, eventWindow{project: projectID, from: from, to: to, env: env, limit: limit}, "utm_source")
}

// UniqueSessionCount returns distinct session IDs in a time range.
func (s *ReadStore) UniqueSessionCount(ctx context.Context, projectID string, from, to time.Time, env string) (int64, error) {
	return countWindow(ctx, s.rdb, eventWindow{project: projectID, from: from, to: to, env: env}, "COUNT(DISTINCT session_id)")
}

// CountNewEvents returns new event count since a given time.
func (s *ReadStore) CountNewEvents(ctx context.Context, projectID string, since time.Time, env string) (int64, error) {
	const q = `SELECT COUNT(*) FROM events WHERE project_id = ? AND occurred_at >= ? AND (? = '' OR environment = ?)`
	var n int64
	err := s.rdb.QueryRowContext(ctx, q, projectID, since, env, env).Scan(&n)
	return n, err
}

// GetEventByIngestID fetches an event by its ingest ID (idempotency check).
func (s *ReadStore) GetEventByIngestID(ctx context.Context, ingestID string) (*domain.Event, error) {
	const q = `
		SELECT id, project_id, session_id, COALESCE(user_id_hash,''), name,
			COALESCE(url,''), COALESCE(referrer,''), COALESCE(referrer_domain,''),
			COALESCE(utm_source,''), COALESCE(utm_medium,''), COALESCE(utm_campaign,''), COALESCE(utm_term,''), COALESCE(utm_content,''),
			COALESCE(properties,''), COALESCE(user_agent,''), COALESCE(browser,''), COALESCE(os,''), COALESCE(device_type,''), COALESCE(country_code,''),
			ingest_id, occurred_at, created_at, COALESCE(environment,'')
		FROM events WHERE ingest_id = ? LIMIT 1`
	rows, err := s.rdb.QueryContext(ctx, q, ingestID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events, err := scanEvents(rows)
	if err != nil || len(events) == 0 {
		return nil, err
	}
	return &events[0], nil
}

// DailyEventCounts returns daily event counts for a project over a time range.
func (s *ReadStore) DailyEventCounts(ctx context.Context, projectID string, from, to time.Time, env string) ([]domain.TimeSeriesPoint, error) {
	return s.timeSeries(ctx, eventWindow{project: projectID, from: from, to: to, env: env},
		"substr(occurred_at, 1, 10)", "day", "COUNT(*)")
}

// HourlyEventCounts returns hourly event counts for a project over a time range.
func (s *ReadStore) HourlyEventCounts(ctx context.Context, projectID string, from, to time.Time, env string) ([]domain.TimeSeriesPoint, error) {
	return s.timeSeries(ctx, eventWindow{project: projectID, from: from, to: to, env: env},
		"substr(occurred_at, 1, 13) || ':00:00'", "hour", "COUNT(*)")
}

// DailyUniqueSessions returns daily unique session counts.
func (s *ReadStore) DailyUniqueSessions(ctx context.Context, projectID string, from, to time.Time, env string) ([]domain.TimeSeriesPoint, error) {
	return s.timeSeries(ctx, eventWindow{project: projectID, from: from, to: to, env: env},
		"substr(occurred_at, 1, 10)", "day", "COUNT(DISTINCT session_id)")
}

// timeSeries groups the window by a bucket expression. bucketExpr and measure
// are internal constants, never user input.
func (s *ReadStore) timeSeries(ctx context.Context, w eventWindow, bucketExpr, alias, measure string) ([]domain.TimeSeriesPoint, error) {
	cond, args := w.where()
	q := fmt.Sprintf(`
		SELECT %s as %s, %s as count
		FROM events
		WHERE %s
		GROUP BY %s
		ORDER BY %s`, bucketExpr, alias, measure, cond, alias, alias)
	return queryList(ctx, s.rdb, q, args, func(rows *sql.Rows) (p domain.TimeSeriesPoint, err error) {
		err = rows.Scan(&p.Time, &p.Count)
		return
	})
}

// BounceRate computes the fraction of sessions with only 1 event.
func (s *ReadStore) BounceRate(ctx context.Context, projectID string, from, to time.Time, env string) (float64, error) {
	cond, args := eventWindow{project: projectID, from: from, to: to, env: env}.where()
	q := `
		WITH session_counts AS (
			SELECT session_id, COUNT(*) as cnt
			FROM events
			WHERE ` + cond + `
			GROUP BY session_id
		)
		SELECT
			CAST(SUM(CASE WHEN cnt = 1 THEN 1 ELSE 0 END) AS REAL) /
			CAST(COUNT(*) AS REAL)
		FROM session_counts`
	return queryNullFloat(ctx, s.rdb, q, args)
}

// AvgEventsPerSession computes average events per session.
func (s *ReadStore) AvgEventsPerSession(ctx context.Context, projectID string, from, to time.Time, env string) (float64, error) {
	cond, args := eventWindow{project: projectID, from: from, to: to, env: env}.where()
	q := `
		WITH session_counts AS (
			SELECT session_id, COUNT(*) as cnt
			FROM events
			WHERE ` + cond + `
			GROUP BY session_id
		)
		SELECT AVG(cnt) FROM session_counts`
	return queryNullFloat(ctx, s.rdb, q, args)
}

// queryNullFloat scans one nullable float; NULL (no rows to aggregate) is 0.
func queryNullFloat(ctx context.Context, db *sql.DB, q string, args []any) (float64, error) {
	var v sql.NullFloat64
	if err := db.QueryRowContext(ctx, q, args...).Scan(&v); err != nil {
		return 0, err
	}
	if !v.Valid {
		return 0, nil
	}
	return v.Float64, nil
}

func scanEvents(rows *sql.Rows) ([]domain.Event, error) {
	var events []domain.Event
	for rows.Next() {
		var e domain.Event
		if err := rows.Scan(
			&e.ID, &e.ProjectID, &e.SessionID, &e.UserIDHash, &e.Name,
			&e.URL, &e.Referrer, &e.ReferrerDomain,
			&e.UTMSource, &e.UTMMedium, &e.UTMCampaign, &e.UTMTerm, &e.UTMContent,
			&e.Properties, &e.UserAgent, &e.Browser, &e.OS, &e.DeviceType, &e.CountryCode,
			&e.IngestID, &e.OccurredAt, &e.CreatedAt, &e.Environment,
		); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	return events, rows.Err()
}

// SessionsForPage returns distinct session IDs that have at least one event
// with the given URL within the time range. Used to link flow nodes to recordings.
func (s *ReadStore) SessionsForPage(ctx context.Context, projectID, page string, from, to time.Time, limit int) ([]string, error) {
	if limit <= 0 {
		limit = 100
	}
	const q = `
		SELECT DISTINCT session_id
		FROM events
		WHERE project_id = ? AND url = ? AND occurred_at >= ? AND occurred_at <= ?
		ORDER BY session_id LIMIT ?`
	rows, err := s.rdb.QueryContext(ctx, q, projectID, page, from, to, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
