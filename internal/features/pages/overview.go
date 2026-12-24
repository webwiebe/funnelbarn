package pages

import (
	"context"
	"fmt"
)

const (
	// overviewRows is how many pages each ranking shows.
	overviewRows = 8
	// enough is how many views or entries a page needs before its rate is worth
	// ranking.
	enough = 10
)

// Overview is the pages of a project at a glance.
type Overview struct {
	Series []DayCounts `json:"series"`
	// Busiest are the pages with the most views.
	Busiest []Row `json:"busiest"`
	// Bouncing are the pages where most visitors who landed left at once.
	Bouncing []Row `json:"bouncing"`
	// Unengaging are the pages whose views least often led to engagement.
	Unengaging []Row `json:"unengaging"`
}

// ranking is one list of the overview. having and order are fixed SQL.
type ranking struct {
	having, order string
}

var (
	busiest    = ranking{`SUM(views) > 0`, `SUM(views) DESC`}
	bouncing   = ranking{`SUM(entries) >= ? AND SUM(bounces) > 0`, bounceRate + ` DESC, SUM(entries) DESC`}
	unengaging = ranking{`SUM(views) >= ?`, engagementRate + ` ASC, SUM(views) DESC`}
)

// Overview reads the daily totals under the list's filters. The sort and screen
// of q are not used.
func (s *ReadStore) Overview(ctx context.Context, q ListQuery) (Overview, error) {
	where, args := q.filter()
	var out Overview
	days, err := s.days(ctx, where, args)
	if err != nil {
		return Overview{}, fmt.Errorf("pages overview: days: %w", err)
	}
	out.Series = series(q.From, q.To, days)

	withEnough := append(append([]any{}, args...), enough)
	for _, r := range []struct {
		into *[]Row
		ranking
		args []any
	}{
		{&out.Busiest, busiest, args},
		{&out.Bouncing, bouncing, withEnough},
		{&out.Unengaging, unengaging, withEnough},
	} {
		if *r.into, err = s.rank(ctx, where, r.ranking, r.args); err != nil {
			return Overview{}, fmt.Errorf("pages overview: %w", err)
		}
	}
	return out, nil
}

func (s *ReadStore) rank(ctx context.Context, where string, r ranking, args []any) ([]Row, error) {
	return s.rows(ctx,
		`SELECT page, `+countColumns+` FROM page_daily`+where+
			` GROUP BY page HAVING `+r.having+` ORDER BY `+r.order+`, page LIMIT ?`,
		append(append([]any{}, args...), overviewRows)...)
}

func (s *ReadStore) days(ctx context.Context, where string, args []any) (map[string]Counts, error) {
	rows, err := s.rows(ctx, `SELECT day, `+countColumns+` FROM page_daily`+where+` GROUP BY day`, args...)
	out := make(map[string]Counts, len(rows))
	for _, r := range rows {
		out[r.Page] = r.Counts
	}
	return out, err
}

// rows scans a name followed by countColumns.
func (s *ReadStore) rows(ctx context.Context, query string, args ...any) ([]Row, error) {
	rows, err := s.rdb.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Row{}
	for rows.Next() {
		var r Row
		if err := rows.Scan(append([]any{&r.Page}, r.dest()...)...); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
