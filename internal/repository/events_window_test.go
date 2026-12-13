package repository_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wiebe-xyz/funnelbarn/internal/repository"
)

// windowFixture holds six events in a fixed hour: four in "prod" (two sessions,
// one of them with a single event) and two in "staging".
func windowFixture(t *testing.T) (*repository.Store, string, time.Time) {
	t.Helper()
	ctx := context.Background()
	s := newTestStore(t)
	p, err := s.CreateProject(ctx, "Proj", "proj-window")
	require.NoError(t, err)
	at := time.Date(2026, 12, 1, 10, 30, 0, 0, time.UTC)
	rows := []struct{ session, env, url, referrer, utm string }{
		{"s1", "prod", "/a", "news.test", "mail"},
		{"s1", "prod", "/a", "news.test", "mail"},
		{"s1", "prod", "/b", "", ""},
		{"s2", "prod", "/a", "", "mail"},
		{"s3", "staging", "/a", "", "ads"},
		{"s3", "staging", "/c", "", ""},
	}
	for _, r := range rows {
		e := newTestEvent(p.ID, r.session)
		e.OccurredAt, e.Environment, e.URL, e.ReferrerDomain, e.UTMSource = at, r.env, r.url, r.referrer, r.utm
		require.NoError(t, s.InsertEvent(ctx, e))
	}
	return s, p.ID, at
}

func TestEventReadsShareOneWindowAndEnvironmentFilter(t *testing.T) {
	ctx := context.Background()
	s, pid, at := windowFixture(t)
	from, to := at.Add(-time.Hour), at.Add(time.Hour)

	n, err := s.CountEvents(ctx, pid, from, to, "")
	require.NoError(t, err)
	assert.Equal(t, int64(6), n)
	n, err = s.CountEvents(ctx, pid, from, to, "prod")
	require.NoError(t, err)
	assert.Equal(t, int64(4), n)
	n, err = s.CountEvents(ctx, pid, to, to.Add(time.Hour), "")
	require.NoError(t, err)
	assert.Equal(t, int64(0), n, "outside the window")

	sessions, err := s.UniqueSessionCount(ctx, pid, from, to, "prod")
	require.NoError(t, err)
	assert.Equal(t, int64(2), sessions)

	pages, err := s.TopPages(ctx, pid, from, to, 0, "prod")
	require.NoError(t, err)
	require.Len(t, pages, 2)
	assert.Equal(t, "/a", pages[0].URL)
	assert.Equal(t, int64(3), pages[0].Views)

	refs, err := s.TopReferrers(ctx, pid, from, to, 10, "prod")
	require.NoError(t, err)
	require.Len(t, refs, 2)
	assert.Equal(t, "(direct)", refs[1].Domain, "events without a referrer group under (direct)")

	utms, err := s.TopUTMSources(ctx, pid, from, to, 10, "")
	require.NoError(t, err)
	require.Len(t, utms, 2, "events without a source are left out")
	assert.Equal(t, "mail", utms[0].Value)
	assert.Equal(t, int64(3), utms[0].Count)
}

func TestEventTimeSeriesAndSessionRatesUseTheSameWindow(t *testing.T) {
	ctx := context.Background()
	s, pid, at := windowFixture(t)
	from, to := at.Add(-time.Hour), at.Add(time.Hour)

	daily, err := s.DailyEventCounts(ctx, pid, from, to, "prod")
	require.NoError(t, err)
	require.Len(t, daily, 1)
	assert.Equal(t, int64(4), daily[0].Count)
	assert.Equal(t, "2026-12-01", daily[0].Time)

	hourly, err := s.HourlyEventCounts(ctx, pid, from, to, "staging")
	require.NoError(t, err)
	require.Len(t, hourly, 1)
	assert.Equal(t, int64(2), hourly[0].Count)
	assert.Equal(t, "2026-12-01 10:00:00", hourly[0].Time)

	uniq, err := s.DailyUniqueSessions(ctx, pid, from, to, "prod")
	require.NoError(t, err)
	require.Len(t, uniq, 1)
	assert.Equal(t, int64(2), uniq[0].Count)

	bounce, err := s.BounceRate(ctx, pid, from, to, "prod")
	require.NoError(t, err)
	assert.Equal(t, 0.5, bounce, "s2 has one event, s1 has three")
	avg, err := s.AvgEventsPerSession(ctx, pid, from, to, "prod")
	require.NoError(t, err)
	assert.Equal(t, 2.0, avg)

	empty, err := s.BounceRate(ctx, pid, from, to, "nowhere")
	require.NoError(t, err)
	assert.Equal(t, 0.0, empty, "no sessions is a rate of 0")
}

func TestTopReadsDefaultTheLimitToTen(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	p, err := s.CreateProject(ctx, "Proj", "proj-limit")
	require.NoError(t, err)
	at := time.Now().UTC()
	for i := 0; i < 12; i++ {
		e := newTestEvent(p.ID, "s")
		e.OccurredAt, e.URL = at, fmt.Sprintf("/p%d", i)
		require.NoError(t, s.InsertEvent(ctx, e))
	}
	pages, err := s.TopPages(ctx, p.ID, at.Add(-time.Hour), at.Add(time.Hour), 0, "")
	require.NoError(t, err)
	assert.Len(t, pages, 10)
	pages, err = s.TopPages(ctx, p.ID, at.Add(-time.Hour), at.Add(time.Hour), 3, "")
	require.NoError(t, err)
	assert.Len(t, pages, 3)
}
