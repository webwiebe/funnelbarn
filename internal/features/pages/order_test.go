package pages_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Two pods hand events over in turn, so a session's events can be stored in
// another order than they happened in.
func TestEventsStoredOutOfOrder(t *testing.T) {
	f := newFixture(t)
	f.send(hit{session: "s1", name: "page_engaged", url: "https://site.test/", view: "v1", second: 11})
	f.index()
	later := f.send(hit{session: "s1", url: "https://site.test/pricing", view: "v2", referrer: "site.test", second: 20})
	f.index()
	first := f.send(hit{
		session: "s1", url: "https://site.test/", view: "v1", referrer: "news.example", utm: "mail", second: 10,
	})
	f.index()

	assert.Equal(t, totals{views: 1, visits: 1, entries: 1, engaged: 1}, f.totals("site.test/"))
	assert.Equal(t, totals{views: 1, visits: 1, exits: 1}, f.totals("site.test/pricing"))

	var previous, next, source, utm string
	f.visit(first, "previous_page, next_page", &previous, &next)
	assert.Equal(t, []string{"", "site.test/pricing"}, []string{previous, next})
	f.visit(later, "previous_page, next_page, source, utm_source", &previous, &next, &source, &utm)
	assert.Equal(t, []string{"site.test/", "", "news.example", "mail"}, []string{previous, next, source, utm})
}

func TestAViewStoredBetweenTwoOthers(t *testing.T) {
	f := newFixture(t)
	f.send(hit{session: "s1", url: "https://site.test/", second: 1})
	f.send(hit{session: "s1", url: "https://site.test/c", second: 3})
	middle := f.send(hit{session: "s1", url: "https://site.test/b", second: 2})
	f.index()

	var previous, next string
	var entry, exit bool
	f.visit(middle, "previous_page, next_page, is_entry, is_exit", &previous, &next, &entry, &exit)
	assert.Equal(t, []string{"site.test/", "site.test/c"}, []string{previous, next})
	assert.False(t, entry || exit)
	assert.Equal(t, totals{views: 1, visits: 1, entries: 1}, f.totals("site.test/"))
	assert.Equal(t, totals{views: 1, visits: 1, exits: 1}, f.totals("site.test/c"))
}

func TestActivityStoredBeforeItsView(t *testing.T) {
	f := newFixture(t)
	f.send(hit{
		session: "s1", name: "web_vitals", url: "https://site.test/", view: "v1", second: 11,
		props: `{"scroll_depth":80,"visible_ms":4000}`,
	})
	f.send(hit{
		session: "s1", name: "click_out", url: "https://site.test/", view: "v1", second: 12,
		props: `{"destination":"https://other.test/x"}`,
	})
	f.index()
	view := f.send(hit{session: "s1", url: "https://site.test/", view: "v1", second: 10})
	f.index()

	var depth, visible, actions int
	f.visit(view, "scroll_depth, visible_ms", &depth, &visible)
	require.NoError(t, f.store.DB().QueryRow(`SELECT COUNT(*) FROM page_actions`).Scan(&actions))
	assert.Equal(t, []int{80, 4000, 1}, []int{depth, visible, actions})
}
