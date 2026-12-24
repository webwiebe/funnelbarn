package pages

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// DetailQuery asks for everything about one page. From and To are whole UTC
// days, as in the list. Filters maps a dimension name to the value it must
// have; "" is a value nothing was recorded for.
type DetailQuery struct {
	ProjectID, Environment, Page string
	From, To                     time.Time
	Filters                      map[string]string
}

// dimension is one thing a page is broken down by and filtered on.
type dimension struct {
	name, column string
}

// dimensions is the allow-list of breakdowns. Only these columns reach the SQL.
var dimensions = []dimension{
	{"source", "source"},
	{"campaign", "utm_campaign"},
	{"medium", "utm_medium"},
	{"prev", "previous_page"},
	{"next", "next_page"},
	{"device", "device"},
	{"browser", "browser"},
	{"os", "os"},
	{"country", "country"},
	{"connection", "connection_class"},
	{"scheme", "color_scheme"},
}

const (
	// maxValues bounds one breakdown, largest first.
	maxValues = 500
	// maxSeriesDays bounds the days that are filled in when nothing happened.
	maxSeriesDays = 400

	totalDim = "total"
	dayDim   = "day"
)

// DayCounts is one day of a page.
type DayCounts struct {
	Day string `json:"day"`
	Counts
}

// ValueCounts is the share of a page's traffic with one value of a dimension.
type ValueCounts struct {
	Value string `json:"value"`
	Counts
}

// Timing is how fast a page loaded for three in four of the views that
// reported it. A nil field was never reported.
type Timing struct {
	TTFB    *int64 `json:"ttfb_ms"`
	FCP     *int64 `json:"fcp_ms"`
	LCP     *int64 `json:"lcp_ms"`
	Samples int64  `json:"samples"`
}

// Activity is what visitors did on the views that reported it. A nil field was
// never reported.
type Activity struct {
	Samples       int64    `json:"samples"`
	VisibleMS     *int64   `json:"visible_ms"` // median
	ClicksPerView *float64 `json:"clicks_per_view"`
	ScrollSamples int64    `json:"scroll_samples"`
	// ScrollReach counts the views that saw at least 25, 50, 75 and 100
	// percent of the page.
	ScrollReach [4]int64 `json:"scroll_reach"`
}

// ActionCount is how often one thing was done, and on how many views.
type ActionCount struct {
	Value string `json:"value"`
	Count int64  `json:"count"`
	Views int64  `json:"views"`
}

// actionKinds are the things done on a page that are listed.
var actionKinds = []string{"click_out", "form_start", "form_submit"}

// Detail is one page under the chosen filters.
type Detail struct {
	Page       string                   `json:"page"`
	Totals     Counts                   `json:"totals"`
	Timing     Timing                   `json:"timing"`
	Activity   Activity                 `json:"activity"`
	Actions    map[string][]ActionCount `json:"actions"`
	Series     []DayCounts              `json:"series"`
	Breakdowns map[string][]ValueCounts `json:"breakdowns"`
}

// matching selects the views that pass the filters, as the table v. They are
// those of one page, or of every page when Page is empty.
func (q DetailQuery) matching() (string, []any) {
	var b strings.Builder
	b.WriteString(`WITH v AS MATERIALIZED (SELECT * FROM page_visits
		WHERE project_id = ? AND day >= ? AND day <= ?`)
	args := []any{q.ProjectID, q.From.UTC().Format(time.DateOnly), q.To.UTC().Format(time.DateOnly)}
	if q.Page != "" {
		b.WriteString(` AND page = ?`)
		args = append(args, q.Page)
	}
	if q.Environment != "" {
		b.WriteString(` AND environment = ?`)
		args = append(args, q.Environment)
	}
	for _, d := range dimensions {
		if value, ok := q.Filters[d.name]; ok {
			b.WriteString(` AND ` + d.column + ` = ?`)
			args = append(args, value)
		}
	}
	b.WriteString(`) `)
	return b.String(), args
}

// Detail reads one page. A page without views in the range has zero totals.
func (s *ReadStore) Detail(ctx context.Context, q DetailQuery) (Detail, error) {
	out := Detail{Page: q.Page, Series: []DayCounts{}, Breakdowns: map[string][]ValueCounts{},
		Actions: map[string][]ActionCount{}}
	for _, kind := range actionKinds {
		out.Actions[kind] = []ActionCount{}
	}
	for _, d := range dimensions {
		out.Breakdowns[d.name] = []ValueCounts{}
	}
	with, args := q.matching()
	days, err := s.breakdowns(ctx, with, args, &out)
	if err != nil {
		return Detail{}, fmt.Errorf("page detail: %w", err)
	}
	out.Series = series(q.From, q.To, days)
	if out.Timing, err = s.timing(ctx, with, args); err != nil {
		return Detail{}, fmt.Errorf("page detail: timing: %w", err)
	}
	if out.Activity, err = s.activity(ctx, with, args); err != nil {
		return Detail{}, fmt.Errorf("page detail: activity: %w", err)
	}
	if err := s.actions(ctx, with, args, out.Actions); err != nil {
		return Detail{}, fmt.Errorf("page detail: actions: %w", err)
	}
	return out, nil
}

// breakdowns counts the matching views once per dimension, in one statement, and
// returns the days that had any.
func (s *ReadStore) breakdowns(ctx context.Context, with string, args []any, out *Detail) (map[string]Counts, error) {
	parts := []string{
		`SELECT '` + totalDim + `' AS dim, '' AS value, * FROM v`,
		`SELECT '` + dayDim + `', day, * FROM v`,
	}
	for _, d := range dimensions {
		parts = append(parts, `SELECT '`+d.name+`', `+d.column+`, * FROM v`)
	}
	query := with + `SELECT dim, value,
			COUNT(*),
			COUNT(DISTINCT session_id || '|' || day),
			COUNT(DISTINCT CASE WHEN returning_visit THEN session_id || '|' || day END),
			SUM(is_entry), SUM(is_exit), SUM(engaged), SUM(is_entry AND is_exit AND NOT engaged)
		FROM (` + strings.Join(parts, ` UNION ALL `) + `)
		GROUP BY dim, value ORDER BY dim, COUNT(*) DESC, value`
	rows, err := s.rdb.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	days := map[string]Counts{}
	for rows.Next() {
		var dim, value string
		var c Counts
		if err := rows.Scan(&dim, &value, &c.Views, &c.Visits, &c.ReturningVisits,
			&c.Entries, &c.Exits, &c.Engaged, &c.Bounces); err != nil {
			return nil, err
		}
		c.fillRates()
		switch {
		case dim == totalDim:
			out.Totals = c
		case dim == dayDim:
			days[value] = c
		case len(out.Breakdowns[dim]) < maxValues:
			out.Breakdowns[dim] = append(out.Breakdowns[dim], ValueCounts{Value: value, Counts: c})
		}
	}
	return days, rows.Err()
}

func (s *ReadStore) timing(ctx context.Context, with string, args []any) (Timing, error) {
	// The value three quarters of the way up the reported ones.
	p75 := func(column string) string {
		return `(SELECT ` + column + ` FROM v WHERE ` + column + ` IS NOT NULL ORDER BY ` + column +
			` LIMIT 1 OFFSET (SELECT MAX(COUNT(` + column + `) - 1, 0) * 3 / 4 FROM v))`
	}
	query := with + `SELECT ` + p75("ttfb_ms") + `, ` + p75("fcp_ms") + `, ` + p75("lcp_ms") + `,
		(SELECT COUNT(*) FROM v WHERE COALESCE(ttfb_ms, fcp_ms, lcp_ms) IS NOT NULL)`
	var t Timing
	err := s.rdb.QueryRowContext(ctx, query, args...).Scan(&t.TTFB, &t.FCP, &t.LCP, &t.Samples)
	return t, err
}

func (s *ReadStore) activity(ctx context.Context, with string, args []any) (Activity, error) {
	query := with + `SELECT COUNT(visible_ms),
		(SELECT visible_ms FROM v WHERE visible_ms IS NOT NULL ORDER BY visible_ms
			LIMIT 1 OFFSET (SELECT MAX(COUNT(visible_ms) - 1, 0) / 2 FROM v)),
		AVG(clicks), COUNT(scroll_depth),
		COALESCE(SUM(scroll_depth >= 25), 0), COALESCE(SUM(scroll_depth >= 50), 0),
		COALESCE(SUM(scroll_depth >= 75), 0), COALESCE(SUM(scroll_depth >= 100), 0)
		FROM v`
	var a Activity
	r := &a.ScrollReach
	err := s.rdb.QueryRowContext(ctx, query, args...).Scan(&a.Samples, &a.VisibleMS, &a.ClicksPerView,
		&a.ScrollSamples, &r[0], &r[1], &r[2], &r[3])
	return a, err
}

// actions lists what was done on the matching views, the most frequent first.
func (s *ReadStore) actions(ctx context.Context, with string, args []any, out map[string][]ActionCount) error {
	query := with + `SELECT a.kind, a.value, COUNT(*), COUNT(DISTINCT a.visit_id)
		FROM v JOIN page_actions a ON a.visit_id = v.id
		GROUP BY a.kind, a.value ORDER BY a.kind, COUNT(*) DESC, a.value`
	rows, err := s.rdb.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var kind string
		var c ActionCount
		if err := rows.Scan(&kind, &c.Value, &c.Count, &c.Views); err != nil {
			return err
		}
		if list, ok := out[kind]; ok && len(list) < maxValues {
			out[kind] = append(list, c)
		}
	}
	return rows.Err()
}

// series lists every day of the range, so a quiet day shows as zero.
func series(from, to time.Time, days map[string]Counts) []DayCounts {
	out := []DayCounts{}
	day := from.UTC().Truncate(24 * time.Hour)
	if to.Sub(day) > maxSeriesDays*24*time.Hour {
		day = to.UTC().Truncate(24*time.Hour).AddDate(0, 0, -maxSeriesDays)
	}
	for ; !day.After(to.UTC()); day = day.AddDate(0, 0, 1) {
		key := day.Format(time.DateOnly)
		out = append(out, DayCounts{Day: key, Counts: days[key]})
	}
	return out
}

// fillRates sets the rates the list reads from SQL.
func (c *Counts) fillRates() {
	c.EngagementRate = ratio(c.Engaged, c.Views)
	c.ExitRate = ratio(c.Exits, c.Views)
	c.BounceRate = ratio(c.Bounces, c.Entries)
}

func ratio(part, whole int64) *float64 {
	if whole == 0 {
		return nil
	}
	r := float64(part) / float64(whole)
	return &r
}
