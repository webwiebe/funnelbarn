package pages

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// ListQuery asks for one screen of the page list. From and To are read as whole
// UTC days, because the list reads daily totals. Empty strings do not filter.
type ListQuery struct {
	ProjectID, Environment, Device, Search string
	From, To                               time.Time
	Sort                                   string
	Ascending                              bool
	Limit, Offset                          int
}

// Counts are the totals of one page, or of all pages that match.
type Counts struct {
	Views           int64 `json:"views"`
	Visits          int64 `json:"visits"`
	ReturningVisits int64 `json:"returning_visits"`
	Entries         int64 `json:"entries"`
	Exits           int64 `json:"exits"`
	Engaged         int64 `json:"engaged"`
	// Bounces are sessions that saw only this page and did not engage with it.
	Bounces int64 `json:"bounces"`
	// The rates are fractions, and null when there is nothing to divide by.
	EngagementRate *float64 `json:"engagement_rate"`
	ExitRate       *float64 `json:"exit_rate"`
	BounceRate     *float64 `json:"bounce_rate"`
}

// Row is one page in the list.
type Row struct {
	Page string `json:"page"`
	Counts
}

// Listing is one screen of the page list.
type Listing struct {
	Pages []Row `json:"pages"`
	// Total is how many pages match, across all screens.
	Total  int64  `json:"total"`
	Totals Counts `json:"totals"`
	Limit  int    `json:"limit"`
	Offset int    `json:"offset"`
}

const (
	engagementRate = `CAST(SUM(engaged) AS REAL) / NULLIF(SUM(views), 0)`
	exitRate       = `CAST(SUM(exits) AS REAL) / NULLIF(SUM(views), 0)`
	bounceRate     = `CAST(SUM(bounces) AS REAL) / NULLIF(SUM(entries), 0)`

	countColumns = `COALESCE(SUM(views), 0), COALESCE(SUM(visits), 0), COALESCE(SUM(returning_visits), 0),
		COALESCE(SUM(entries), 0), COALESCE(SUM(exits), 0), COALESCE(SUM(engaged), 0), COALESCE(SUM(bounces), 0),
		` + engagementRate + `, ` + exitRate + `, ` + bounceRate
)

// sortColumns is the allow-list of what the list sorts on. Only these strings
// reach the ORDER BY.
var sortColumns = map[string]string{
	"page":             "page",
	"views":            "SUM(views)",
	"visits":           "SUM(visits)",
	"returning_visits": "SUM(returning_visits)",
	"entries":          "SUM(entries)",
	"exits":            "SUM(exits)",
	"engagement_rate":  engagementRate,
	"exit_rate":        exitRate,
	"bounce_rate":      bounceRate,
}

// ReadStore answers the page screens. It holds only the read pool.
type ReadStore struct {
	rdb *sql.DB
}

// NewReadStore returns the page queries over the read pool.
func NewReadStore(rdb *sql.DB) *ReadStore {
	return &ReadStore{rdb: rdb}
}

// List returns one screen of pages that had a view in the range.
func (s *ReadStore) List(ctx context.Context, q ListQuery) (Listing, error) {
	column, ok := sortColumns[q.Sort]
	if !ok {
		return Listing{}, fmt.Errorf("list pages: unknown sort %q", q.Sort)
	}
	direction := "DESC"
	if q.Ascending {
		direction = "ASC"
	}
	where, args := q.filter()
	out := Listing{Pages: []Row{}, Limit: q.Limit, Offset: q.Offset}

	summary := `SELECT COUNT(DISTINCT page), ` + countColumns + ` FROM page_daily` + where
	if err := s.rdb.QueryRowContext(ctx, summary, args...).Scan(append([]any{&out.Total}, out.Totals.dest()...)...); err != nil {
		return Listing{}, fmt.Errorf("list pages: totals: %w", err)
	}

	// A rate with nothing to divide by sorts last in both directions.
	rows, err := s.rdb.QueryContext(ctx,
		`SELECT page, `+countColumns+` FROM page_daily`+where+
			` GROUP BY page ORDER BY (`+column+`) IS NULL, `+column+` `+direction+`, page LIMIT ? OFFSET ?`,
		append(args, q.Limit, q.Offset)...)
	if err != nil {
		return Listing{}, fmt.Errorf("list pages: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var r Row
		if err := rows.Scan(append([]any{&r.Page}, r.dest()...)...); err != nil {
			return Listing{}, fmt.Errorf("list pages: %w", err)
		}
		out.Pages = append(out.Pages, r)
	}
	if err := rows.Err(); err != nil {
		return Listing{}, fmt.Errorf("list pages: %w", err)
	}
	return out, nil
}

// dest matches countColumns.
func (c *Counts) dest() []any {
	return []any{&c.Views, &c.Visits, &c.ReturningVisits, &c.Entries, &c.Exits, &c.Engaged, &c.Bounces,
		&c.EngagementRate, &c.ExitRate, &c.BounceRate}
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func (q ListQuery) filter() (string, []any) {
	where := ` WHERE project_id = ? AND day >= ? AND day <= ?`
	args := []any{q.ProjectID, q.From.UTC().Format(time.DateOnly), q.To.UTC().Format(time.DateOnly)}
	if q.Environment != "" {
		where += ` AND environment = ?`
		args = append(args, q.Environment)
	}
	if q.Device != "" {
		where += ` AND device = ?`
		args = append(args, q.Device)
	}
	if q.Search != "" {
		where += ` AND page LIKE ? ESCAPE '\'`
		args = append(args, "%"+likeEscaper.Replace(q.Search)+"%")
	}
	return where, args
}
