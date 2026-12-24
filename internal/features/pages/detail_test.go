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
