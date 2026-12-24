package pages

import (
	"context"
	"fmt"
	"time"
)

// VisitorsQuery asks for one screen of the visitors behind the matching views.
// An empty Page means every page.
type VisitorsQuery struct {
	DetailQuery
	// Repeat keeps only visitors seen in more than one visit.
	Repeat        bool
	Sort          string
	Ascending     bool
	Limit, Offset int
}

// VisitorRow is one visitor. A visitor is the user the site identified, and
// otherwise one IP address with one browser, system and device.
type VisitorRow struct {
	// SessionID is the latest visit, and names the visitor in the other calls.
	SessionID  string    `json:"session_id"`
	IP         string    `json:"ip"`
	Country    string    `json:"country"`
	Device     string    `json:"device"`
	Browser    string    `json:"browser"`
	OS         string    `json:"os"`
	Connection string    `json:"connection"`
	Identified bool      `json:"identified"`
	Visits     int64     `json:"visits"`
	Views      int64     `json:"views"`
	Pages      int64     `json:"pages"`
	Engaged    int64     `json:"engaged"`
	FirstSeen  time.Time `json:"first_seen"`
	LastSeen   time.Time `json:"last_seen"`
}

// Visitors is one screen of the visitor list.
type Visitors struct {
	Visitors []VisitorRow `json:"visitors"`
	// Total is how many visitors match, across all screens, and Repeat how many
	// of them visited more than once.
	Total  int64 `json:"total"`
	Repeat int64 `json:"repeat"`
	Limit  int   `json:"limit"`
	Offset int   `json:"offset"`
}

// visitorSortColumns is the allow-list of what the visitor list sorts on.
var visitorSortColumns = map[string]string{
	"ip": "l.ip", "country": "l.country", "device": "l.device", "browser": "l.browser", "os": "l.os",
	"visits": "g.visits", "views": "g.views", "pages": "g.pages", "engaged": "g.engaged",
	"first_seen": "f.occurred_at", "last_seen": "e.occurred_at",
}

// visitors extends the views v with who made them, as the tables r (each view)
// and g (each visitor).
const visitors = `, k AS MATERIALIZED (
		SELECT v.*, COALESCE(s.ip, '') AS ip,
			COALESCE((SELECT MAX(u.user_id_hash) FROM page_visits u
				WHERE u.project_id = v.project_id AND u.session_id = v.session_id), '') AS person
		FROM v LEFT JOIN sessions s ON s.id = v.session_id AND s.project_id = v.project_id
	), r AS MATERIALIZED (
		SELECT *,
			ROW_NUMBER() OVER (PARTITION BY visitor ORDER BY occurred_at DESC, id DESC) AS latest,
			ROW_NUMBER() OVER (PARTITION BY visitor ORDER BY occurred_at, id) AS earliest
		FROM (SELECT *, CASE
				WHEN person <> '' THEN 'u|' || person
				WHEN ip <> '' THEN 'a|' || ip || '|' || device || '|' || browser || '|' || os
				ELSE 's|' || session_id END AS visitor FROM k)
	), g AS MATERIALIZED (
		SELECT COUNT(DISTINCT session_id) AS visits, COUNT(*) AS views, COUNT(DISTINCT page) AS pages,
			SUM(engaged) AS engaged,
			MAX(CASE WHEN latest = 1 THEN id END) AS last_id, MAX(CASE WHEN earliest = 1 THEN id END) AS first_id
		FROM r GROUP BY visitor
	) `

// Visitors lists who saw the matching views.
func (s *ReadStore) Visitors(ctx context.Context, q VisitorsQuery) (Visitors, error) {
	column, ok := visitorSortColumns[q.Sort]
	if !ok {
		return Visitors{}, fmt.Errorf("page visitors: unknown sort %q", q.Sort)
	}
	direction := "DESC"
	if q.Ascending {
		direction = "ASC"
	}
	with, args := q.matching()
	with += visitors
	out := Visitors{Visitors: []VisitorRow{}, Limit: q.Limit, Offset: q.Offset}

	count := with + `SELECT COUNT(*), COUNT(CASE WHEN visits > 1 THEN 1 END) FROM g`
	if err := s.rdb.QueryRowContext(ctx, count, args...).Scan(&out.Total, &out.Repeat); err != nil {
		return Visitors{}, fmt.Errorf("page visitors: count: %w", err)
	}
	least := 1
	if q.Repeat {
		least, out.Total = 2, out.Repeat
	}

	// The times come from page_visits itself so the driver reads them as times.
	rows, err := s.rdb.QueryContext(ctx, with+`SELECT l.session_id, l.ip, l.country, l.device, l.browser, l.os,
			l.connection_class, l.person <> '', g.visits, g.views, g.pages, g.engaged, f.occurred_at, e.occurred_at
		FROM g
		JOIN r l ON l.id = g.last_id
		JOIN page_visits f ON f.id = g.first_id
		JOIN page_visits e ON e.id = g.last_id
		WHERE g.visits >= ?
		ORDER BY `+column+` `+direction+`, e.occurred_at DESC, l.session_id LIMIT ? OFFSET ?`,
		append(args, least, q.Limit, q.Offset)...)
	if err != nil {
		return Visitors{}, fmt.Errorf("page visitors: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var v VisitorRow
		if err := rows.Scan(&v.SessionID, &v.IP, &v.Country, &v.Device, &v.Browser, &v.OS,
			&v.Connection, &v.Identified, &v.Visits, &v.Views, &v.Pages, &v.Engaged, &v.FirstSeen, &v.LastSeen); err != nil {
			return Visitors{}, fmt.Errorf("page visitors: %w", err)
		}
		out.Visitors = append(out.Visitors, v)
	}
	if err := rows.Err(); err != nil {
		return Visitors{}, fmt.Errorf("page visitors: %w", err)
	}
	return out, nil
}
