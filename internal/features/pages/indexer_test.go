package pages_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wiebe-xyz/funnelbarn/internal/domain"
	"github.com/wiebe-xyz/funnelbarn/internal/features/pages"
	"github.com/wiebe-xyz/funnelbarn/internal/repository"
	"github.com/wiebe-xyz/funnelbarn/internal/repository/repotest"
)

var start = time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)

type fixture struct {
	t       *testing.T
	store   *repository.Store
	project string
	indexer *pages.Indexer
	n       int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	store := repotest.Open(t)
	p, err := store.CreateProject(context.Background(), "Site", "site")
	require.NoError(t, err)
	return &fixture{t: t, store: store, project: p.ID, indexer: pages.NewIndexer(store.DB(), 90)}
}

type hit struct {
	session, name, url, view, ip, user, referrer, utm, device, props string
	second                                                           int // when it happened; 0 follows the last one sent
}

// send stores one event the way the ingest worker does.
func (f *fixture) send(h hit) string {
	f.t.Helper()
	f.n++
	if h.name == "" {
		h.name = "page_view"
	}
	if h.device == "" {
		h.device = "desktop"
	}
	second := f.n
	if h.second != 0 {
		second = h.second
	}
	at := start.Add(time.Duration(second) * time.Second)
	id := fmt.Sprintf("ev-%03d", f.n)
	e := domain.Event{
		ID: id, IngestID: id, ProjectID: f.project, SessionID: h.session, UserIDHash: h.user,
		Name: h.name, URL: h.url, PageViewID: h.view, ReferrerDomain: h.referrer, UTMSource: h.utm,
		Browser: "Chrome", OS: "Linux", DeviceType: h.device, CountryCode: "NL", Properties: h.props,
		Environment: "production", OccurredAt: at,
	}
	sess := domain.Session{
		ID: h.session, ProjectID: f.project, FirstSeenAt: at, LastSeenAt: at, DeviceType: h.device,
		Environment: "production", IP: h.ip, ConnectionClass: "residential",
	}
	dark := true
	_, err := f.store.PersistEvent(context.Background(), e, sess, &domain.SessionSignals{DarkMode: &dark})
	require.NoError(f.t, err)
	return id
}

func (f *fixture) index() {
	f.t.Helper()
	ctx := context.Background()
	for {
		n, err := f.indexer.Step(ctx)
		require.NoError(f.t, err)
		if n == 0 {
			break
		}
	}
	_, err := f.indexer.Rollup(ctx)
	require.NoError(f.t, err)
}

type totals struct {
	views, visits, returning, entries, exits, engaged, bounces int
}

func (f *fixture) totals(page string) totals {
	f.t.Helper()
	var s totals
	const q = `SELECT COALESCE(SUM(views), 0), COALESCE(SUM(visits), 0), COALESCE(SUM(returning_visits), 0),
		COALESCE(SUM(entries), 0), COALESCE(SUM(exits), 0), COALESCE(SUM(engaged), 0), COALESCE(SUM(bounces), 0)
		FROM page_daily WHERE project_id = ? AND page = ?`
	require.NoError(f.t, f.store.DB().QueryRow(q, f.project, page).
		Scan(&s.views, &s.visits, &s.returning, &s.entries, &s.exits, &s.engaged, &s.bounces))
	return s
}

func (f *fixture) visit(eventID, columns string, dest ...any) {
	f.t.Helper()
	require.NoError(f.t, f.store.DB().
		QueryRow(`SELECT `+columns+` FROM page_visits WHERE event_id = ?`, eventID).Scan(dest...))
}

func TestIndexerFollowsASessionThroughItsPages(t *testing.T) {
	f := newFixture(t)
	home := f.send(hit{session: "s1", url: "https://www.site.test/", view: "v1", referrer: "news.test", utm: "mail"})
	f.index()
	assert.Equal(t, totals{views: 1, visits: 1, entries: 1, exits: 1, bounces: 1}, f.totals("site.test/"))

	f.send(hit{session: "s1", name: "page_engaged", url: "https://site.test/", view: "v1"})
	pricing := f.send(hit{session: "s1", url: "https://site.test/pricing?x=1", view: "v2", referrer: "site.test"})
	f.send(hit{session: "s1", name: "web_vitals", view: "v2", props: `{"lcp":1200,"fcp":800,"ttfb":90.4}`})
	f.send(hit{session: "s1", name: "web_vitals", view: "v2", props: `not json`})
	f.send(hit{session: "s1", name: "signup", url: "https://site.test/pricing"})
	f.index()

	assert.Equal(t, totals{views: 1, visits: 1, entries: 1, engaged: 1}, f.totals("site.test/"))
	assert.Equal(t, totals{views: 1, visits: 1, exits: 1}, f.totals("site.test/pricing"))

	var source, utm, next, scheme, class string
	f.visit(home, "source, utm_source, next_page, color_scheme, connection_class", &source, &utm, &next, &scheme, &class)
	assert.Equal(t, []string{"news.test", "mail", "site.test/pricing", "dark", "residential"},
		[]string{source, utm, next, scheme, class})

	var previous string
	var lcp float64
	f.visit(pricing, "source, utm_source, previous_page, lcp_ms", &source, &utm, &previous, &lcp)
	assert.Equal(t, []string{"news.test", "mail", "site.test/"}, []string{source, utm, previous},
		"a later page keeps the source the session arrived from")
	assert.InDelta(t, 1200, lcp, 0.001)
}

func TestIndexerMatchesEngagementWithoutAPageViewID(t *testing.T) {
	f := newFixture(t)
	f.send(hit{session: "s1", url: "https://site.test/a"})
	f.send(hit{session: "s1", name: "page_engaged", url: "https://site.test/a"})
	f.send(hit{session: "s1", name: "page_engaged", url: "https://site.test/never-viewed"})
	f.send(hit{session: "s2", name: "page_engaged", view: "unknown"})
	f.send(hit{session: "s3", name: "page_engaged"})
	f.index()
	assert.Equal(t, totals{views: 1, visits: 1, entries: 1, exits: 1, engaged: 1}, f.totals("site.test/a"))
}

func TestIndexerSkipsBotsAndAddressesThatAreNotPages(t *testing.T) {
	f := newFixture(t)
	f.send(hit{session: "bot", url: "https://site.test/", device: "bot"})
	f.send(hit{session: "app", url: "app://home"})
	f.index()
	var n int
	require.NoError(t, f.store.DB().QueryRow(`SELECT COUNT(*) FROM page_visits`).Scan(&n))
	assert.Zero(t, n)
}

func TestIndexerRecognisesAReturningVisitor(t *testing.T) {
	f := newFixture(t)
	url := "https://site.test/"
	f.send(hit{session: "first", url: url, ip: "192.0.2.1"})
	f.send(hit{session: "same-address", url: url, ip: "192.0.2.1"})
	f.send(hit{session: "other-device", url: url, ip: "192.0.2.1", device: "mobile"})
	f.send(hit{session: "other-address", url: url, ip: "192.0.2.2"})
	f.send(hit{session: "u1", url: url, user: "person"})
	again := f.send(hit{session: "u2", url: url, user: "person"})
	f.send(hit{session: "u2", url: url + "next", user: "person"})
	f.index()

	assert.Equal(t, 2, f.totals("site.test/").returning)
	assert.Equal(t, 1, f.totals("site.test/next").returning, "the whole visit is a returning one")
	var returning bool
	f.visit(again, "returning_visit", &returning)
	assert.True(t, returning)
}

func TestIndexingTheSameEventsAgainChangesNothing(t *testing.T) {
	f := newFixture(t)
	f.send(hit{session: "s1", url: "https://site.test/", view: "v1"})
	f.send(hit{session: "s1", url: "https://site.test/b", view: "v2"})
	f.send(hit{session: "s1", name: "page_engaged", view: "v2"})
	f.index()
	want := f.totals("site.test/b")

	_, err := f.store.DB().Exec(`DELETE FROM page_cursor`)
	require.NoError(t, err)
	f.index()
	assert.Equal(t, want, f.totals("site.test/b"))
	assert.Equal(t, totals{views: 1, visits: 1, entries: 1}, f.totals("site.test/"))
}

// Deleting the newest events lets SQLite hand out their rowids again, so a
// cursor that only remembered a number would skip the events that reuse them.
func TestIndexerReadsReusedRowsAfterDeletion(t *testing.T) {
	f := newFixture(t)
	f.send(hit{session: "s1", url: "https://site.test/a"})
	last := f.send(hit{session: "s2", url: "https://site.test/b"})
	f.index()

	_, err := f.store.DB().Exec(`DELETE FROM events WHERE id = ?`, last)
	require.NoError(t, err)
	f.send(hit{session: "s3", url: "https://site.test/c"})
	f.index()
	assert.Equal(t, 1, f.totals("site.test/c").views)
}

func TestPurgeDropsRowsPastTheRetention(t *testing.T) {
	f := newFixture(t)
	f.send(hit{session: "s1", url: "https://site.test/"})
	f.index()

	ctx := context.Background()
	require.NoError(t, f.indexer.Purge(ctx, start.AddDate(0, 0, 30)))
	assert.Equal(t, 1, f.totals("site.test/").views)

	require.NoError(t, pages.NewIndexer(f.store.DB(), 0).Purge(ctx, start.AddDate(10, 0, 0)))
	assert.Equal(t, 1, f.totals("site.test/").views, "no retention keeps everything")

	require.NoError(t, f.indexer.Purge(ctx, start.AddDate(0, 0, 91)))
	assert.Zero(t, f.totals("site.test/").views)
	var n int
	require.NoError(t, f.store.DB().QueryRow(`SELECT COUNT(*) FROM page_visits`).Scan(&n))
	assert.Zero(t, n)
}

func TestRunIndexesUntilItsContextEnds(t *testing.T) {
	f := newFixture(t)
	f.send(hit{session: "s1", url: "https://site.test/"})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	// Retention off: the fixture's fixed dates would otherwise be purged.
	go func() { defer close(done); pages.NewIndexer(f.store.DB(), 0).Run(ctx) }()

	require.Eventually(t, func() bool { return f.totals("site.test/").views == 1 }, 10*time.Second, 10*time.Millisecond)
	cancel()
	<-done
}

func TestIndexerReportsAClosedDatabase(t *testing.T) {
	f := newFixture(t)
	require.NoError(t, f.store.Close())
	ctx := context.Background()

	_, err := f.indexer.Step(ctx)
	assert.Error(t, err)
	_, err = f.indexer.Rollup(ctx)
	assert.Error(t, err)
	assert.Error(t, f.indexer.Purge(ctx, start))
}
