package pages_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wiebe-xyz/funnelbarn/internal/environment"
	"github.com/wiebe-xyz/funnelbarn/internal/features/pages"
)

// listFixture has three pages: "/" with three visits, "/docs_a" entered once and
// bounced, and "/pricing" seen on a phone from "/".
func listFixture(t *testing.T) *fixture {
	f := newFixture(t)
	f.send(hit{session: "s1", url: "https://site.test/", view: "v1"})
	f.send(hit{session: "s1", name: "page_engaged", view: "v1"})
	f.send(hit{session: "s2", url: "https://site.test/", device: "mobile"})
	f.send(hit{session: "s2", url: "https://site.test/pricing", device: "mobile"})
	f.send(hit{session: "s3", url: "https://site.test/"})
	f.send(hit{session: "s4", url: "https://site.test/docs_a"})
	f.index()
	return f
}

func (f *fixture) get(env, query string) (int, pages.Listing) {
	f.t.Helper()
	h := pages.NewHandler(pages.NewReadStore(f.store.ReadDB()))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /projects/{id}/pages", h.List)
	req := httptest.NewRequest(http.MethodGet, "/projects/"+f.project+"/pages?from=2026-03-01T00:00:00Z&to=2026-03-02T00:00:00Z&"+query, nil)
	req = req.WithContext(environment.WithContext(context.Background(), env))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var out pages.Listing
	if rec.Code == http.StatusOK {
		require.NoError(f.t, json.Unmarshal(rec.Body.Bytes(), &out))
	}
	return rec.Code, out
}

func names(l pages.Listing) []string {
	out := []string{}
	for _, r := range l.Pages {
		out = append(out, r.Page)
	}
	return out
}

func TestListSortsOnEveryColumn(t *testing.T) {
	f := listFixture(t)
	for _, sort := range []string{"page", "views", "visits", "returning_visits", "entries", "exits",
		"engagement_rate", "exit_rate", "bounce_rate"} {
		for _, order := range []string{"asc", "desc"} {
			code, out := f.get("", "sort="+sort+"&order="+order)
			require.Equal(t, http.StatusOK, code, sort)
			assert.Len(t, out.Pages, 3, sort)
		}
	}
	_, byViews := f.get("", "")
	assert.Equal(t, []string{"site.test/", "site.test/docs_a", "site.test/pricing"}, names(byViews))
	_, byPage := f.get("", "sort=page")
	assert.Equal(t, []string{"site.test/", "site.test/docs_a", "site.test/pricing"}, names(byPage))
	// /pricing was never landed on, so it has no bounce rate and sorts last.
	_, asc := f.get("", "sort=bounce_rate&order=asc")
	assert.Equal(t, []string{"site.test/", "site.test/docs_a", "site.test/pricing"}, names(asc))
	_, desc := f.get("", "sort=bounce_rate&order=desc")
	assert.Equal(t, []string{"site.test/docs_a", "site.test/", "site.test/pricing"}, names(desc))
}

func TestListReportsCountsAndRates(t *testing.T) {
	_, out := listFixture(t).get("", "")
	require.Len(t, out.Pages, 3)
	home := out.Pages[0]
	assert.Equal(t, int64(3), home.Views)
	assert.Equal(t, int64(3), home.Entries)
	assert.Equal(t, int64(2), home.Exits)
	assert.Equal(t, int64(1), home.Bounces, "s1 engaged, s2 went on, s3 left")
	assert.InDelta(t, 1.0/3, *home.EngagementRate, 1e-9)
	assert.InDelta(t, 2.0/3, *home.ExitRate, 1e-9)
	assert.InDelta(t, 1.0/3, *home.BounceRate, 1e-9)
	assert.Equal(t, int64(3), out.Total)
	assert.Equal(t, int64(5), out.Totals.Views)
}

func TestListFiltersAndPages(t *testing.T) {
	f := listFixture(t)

	_, mobile := f.get("", "device=mobile&sort=page")
	assert.Equal(t, []string{"site.test/", "site.test/pricing"}, names(mobile))
	assert.Equal(t, int64(2), mobile.Totals.Views)

	_, search := f.get("", "q=docs_")
	assert.Equal(t, []string{"site.test/docs_a"}, names(search))
	_, wildcard := f.get("", "q=%25")
	assert.Empty(t, wildcard.Pages, "a percent sign is searched for literally")

	_, second := f.get("", "sort=page&limit=2&offset=2")
	assert.Equal(t, []string{"site.test/pricing"}, names(second))
	assert.Equal(t, int64(3), second.Total)

	_, production := f.get("production", "")
	assert.Len(t, production.Pages, 3)
	_, staging := f.get("staging", "")
	assert.Empty(t, staging.Pages)
	assert.Nil(t, staging.Totals.ExitRate)
}

func TestListRefusesWhatItDoesNotUnderstand(t *testing.T) {
	f := newFixture(t)
	long := make([]byte, 201)
	for i := range long {
		long[i] = 'a'
	}
	for _, query := range []string{
		"sort=drop", "order=sideways", "device=watch", "limit=0", "limit=251", "limit=ten", "offset=-1",
		"range=fortnight", "q=" + string(long),
	} {
		code, _ := f.get("", query)
		assert.Equal(t, http.StatusBadRequest, code, query[:min(len(query), 40)])
	}
	code, _ := f.get("", "limit="+strconv.Itoa(250))
	assert.Equal(t, http.StatusOK, code)
}

func TestListReportsAClosedDatabase(t *testing.T) {
	f := newFixture(t)
	require.NoError(t, f.store.Close())
	code, _ := f.get("", "")
	assert.Equal(t, http.StatusInternalServerError, code)

	_, err := pages.NewReadStore(f.store.ReadDB()).List(context.Background(), pages.ListQuery{Sort: "nope"})
	assert.ErrorContains(t, err, "unknown sort")
}
