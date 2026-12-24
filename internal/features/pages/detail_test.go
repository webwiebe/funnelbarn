package pages_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wiebe-xyz/funnelbarn/internal/environment"
	"github.com/wiebe-xyz/funnelbarn/internal/features/pages"
)

func (f *fixture) detail(env, query string) (int, pages.Detail) {
	f.t.Helper()
	h := pages.NewHandler(pages.NewReadStore(f.store.ReadDB()))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /projects/{id}/pages/detail", h.Detail)
	req := httptest.NewRequest(http.MethodGet, "/projects/"+f.project+"/pages/detail?from=2026-03-01T00:00:00Z&to=2026-03-03T00:00:00Z&"+query, nil)
	req = req.WithContext(environment.WithContext(context.Background(), env))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var out pages.Detail
	if rec.Code == http.StatusOK {
		require.NoError(f.t, json.Unmarshal(rec.Body.Bytes(), &out))
	}
	return rec.Code, out
}

func values(rows []pages.ValueCounts) map[string]int64 {
	out := map[string]int64{}
	for _, r := range rows {
		out[r.Value] = r.Views
	}
	return out
}

const home = "page=" + "site.test%2F"

func TestDetailBreaksAPageDown(t *testing.T) {
	code, out := listFixture(t).detail("", home)
	require.Equal(t, http.StatusOK, code)

	assert.Equal(t, int64(3), out.Totals.Views)
	assert.Equal(t, int64(3), out.Totals.Visits)
	assert.Equal(t, int64(1), out.Totals.Bounces)
	assert.InDelta(t, 2.0/3, *out.Totals.ExitRate, 1e-9)
	assert.Equal(t, map[string]int64{"desktop": 2, "mobile": 1}, values(out.Breakdowns["device"]))
	assert.Equal(t, "desktop", out.Breakdowns["device"][0].Value, "largest first")
	assert.Equal(t, map[string]int64{"": 2, "site.test/pricing": 1}, values(out.Breakdowns["next"]))
	assert.Equal(t, map[string]int64{"": 3}, values(out.Breakdowns["prev"]))

	require.Len(t, out.Series, 3, "every day of the range")
	assert.Equal(t, "2026-03-01", out.Series[0].Day)
	var total int64
	for _, d := range out.Series {
		total += d.Views
	}
	assert.Equal(t, int64(3), total)
}

func TestDetailFiltersOnAnyBreakdown(t *testing.T) {
	f := listFixture(t)
	_, mobile := f.detail("", home+"&device=mobile")
	assert.Equal(t, int64(1), mobile.Totals.Views)
	assert.Equal(t, map[string]int64{"site.test/pricing": 1}, values(mobile.Breakdowns["next"]))

	_, left := f.detail("", home+"&next="+url.QueryEscape("(none)"))
	assert.Equal(t, int64(2), left.Totals.Views)

	_, none := f.detail("", home+"&browser=Netscape")
	assert.Zero(t, none.Totals.Views)
	assert.Nil(t, none.Totals.ExitRate)
	assert.Empty(t, none.Breakdowns["device"])

	_, elsewhere := f.detail("staging", home)
	assert.Zero(t, elsewhere.Totals.Views)
}

func TestDetailReportsLoadTimes(t *testing.T) {
	f := newFixture(t)
	for i, lcp := range []string{"100", "200", "300", "400", "500"} {
		view := "v" + lcp
		f.send(hit{session: "s" + lcp, url: "https://site.test/", view: view})
		if i < 4 {
			f.send(hit{session: "s" + lcp, name: "web_vitals", view: view, props: `{"lcp":` + lcp + `}`})
		}
	}
	f.index()

	_, out := f.detail("", home)
	require.NotNil(t, out.Timing.LCP)
	assert.Equal(t, int64(300), *out.Timing.LCP)
	assert.Nil(t, out.Timing.TTFB)
	assert.Equal(t, int64(4), out.Timing.Samples)
}

func TestDetailRejectsBadRequests(t *testing.T) {
	f := newFixture(t)
	for _, query := range []string{
		"", "page=" + strings.Repeat("a", 2001), home + "&device=" + strings.Repeat("a", 2001), home + "&range=never",
	} {
		code, _ := f.detail("", query)
		assert.Equal(t, http.StatusBadRequest, code, query[:min(len(query), 40)])
	}
}

func TestDetailReportsWhatVisitorsDid(t *testing.T) {
	f := newFixture(t)
	for _, v := range []struct{ id, props string }{
		{"a", `{"scroll_depth":100,"visible_ms":9000,"clicks":3}`},
		{"b", `{"scroll_depth":40,"visible_ms":2000,"clicks":0}`},
		{"c", `{"visible_ms":4000,"clicks":-1}`},
		{"d", `{"lcp":100}`},
	} {
		f.send(hit{session: v.id, url: "https://site.test/", view: v.id})
		f.send(hit{session: v.id, name: "web_vitals", view: v.id, props: v.props})
	}
	// A later report of the same view adds to it and never takes away.
	f.send(hit{session: "b", name: "web_vitals", view: "b", props: `{"scroll_depth":60,"visible_ms":1000}`})
	f.send(hit{session: "a", name: "click_out", view: "a", props: `{"destination":"jobs.test/apply"}`})
	f.send(hit{session: "a", name: "click_out", view: "a", props: `{"destination":"jobs.test/apply"}`})
	f.send(hit{session: "b", name: "click_out", view: "b", props: `{"destination":"jobs.test/apply"}`})
	f.send(hit{session: "b", name: "click_out", view: "b", props: `{"destination":""}`})
	f.send(hit{session: "b", name: "click_out", view: "b", props: `not json`})
	f.send(hit{session: "c", name: "form_start", view: "c", props: `{"form":"signup"}`})
	f.send(hit{session: "c", name: "form_submit", view: "gone", url: "https://other.test/", props: `{"form":"signup"}`})
	f.index()

	_, out := f.detail("", home)
	a := out.Activity
	assert.Equal(t, int64(3), a.Samples)
	require.NotNil(t, a.VisibleMS)
	assert.Equal(t, int64(4000), *a.VisibleMS, "the middle one")
	require.NotNil(t, a.ClicksPerView)
	assert.InDelta(t, 1.5, *a.ClicksPerView, 1e-9, "a negative count is not a count")
	assert.Equal(t, int64(2), a.ScrollSamples)
	assert.Equal(t, [4]int64{2, 2, 1, 1}, a.ScrollReach)
	assert.Equal(t, []pages.ActionCount{{Value: "jobs.test/apply", Count: 3, Views: 2}}, out.Actions["click_out"])
	assert.Equal(t, []pages.ActionCount{{Value: "signup", Count: 1, Views: 1}}, out.Actions["form_start"])
	assert.Empty(t, out.Actions["form_submit"])

	// Reading the events again counts nothing twice.
	_, err := f.store.DB().Exec(`DELETE FROM page_cursor`)
	require.NoError(t, err)
	f.index()
	_, again := f.detail("", home)
	assert.Equal(t, out, again)

	_, filtered := f.detail("", home+"&device=mobile")
	assert.Zero(t, filtered.Activity.Samples)
	assert.Nil(t, filtered.Activity.VisibleMS)
	assert.Empty(t, filtered.Actions["click_out"])
}
