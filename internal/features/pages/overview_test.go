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

func (f *fixture) overview(query string) (int, pages.Overview) {
	f.t.Helper()
	h := pages.NewHandler(pages.NewReadStore(f.store.ReadDB()))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /projects/{id}/pages/overview", h.Overview)
	req := httptest.NewRequest(http.MethodGet, "/projects/"+f.project+"/pages/overview?from=2026-03-01T00:00:00Z&to=2026-03-03T00:00:00Z&"+query, nil)
	req = req.WithContext(environment.WithContext(context.Background(), ""))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var out pages.Overview
	if rec.Code == http.StatusOK {
		require.NoError(f.t, json.Unmarshal(rec.Body.Bytes(), &out))
	}
	return rec.Code, out
}

func rowNames(rows []pages.Row) []string {
	out := []string{}
	for _, r := range rows {
		out = append(out, r.Page)
	}
	return out
}

func TestOverviewRanksOnlyPagesWithEnoughBehindThem(t *testing.T) {
	f := newFixture(t)
	// Ten land on /leaky and leave. Ten land on /good and engage. One lands on
	// /rare and leaves, which is too few to say anything about.
	for i := range 10 {
		n := strconv.Itoa(i)
		f.send(hit{session: "l" + n, url: "https://site.test/leaky"})
		f.send(hit{session: "g" + n, url: "https://site.test/good", view: "g" + n})
		f.send(hit{session: "g" + n, name: "page_engaged", view: "g" + n})
	}
	f.send(hit{session: "r", url: "https://site.test/rare"})
	f.index()

	code, out := f.overview("")
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, []string{"site.test/good", "site.test/leaky", "site.test/rare"}, rowNames(out.Busiest))
	assert.Equal(t, []string{"site.test/leaky"}, rowNames(out.Bouncing), "nobody bounced off /good")
	assert.Equal(t, []string{"site.test/leaky", "site.test/good"}, rowNames(out.Unengaging))
	require.Len(t, out.Series, 3)
	assert.Equal(t, int64(21), out.Series[0].Views)
	assert.Zero(t, out.Series[1].Views)

	_, searched := f.overview("q=good")
	assert.Equal(t, []string{"site.test/good"}, rowNames(searched.Busiest))
	assert.Empty(t, searched.Bouncing, "every visitor there engaged")

	code, _ = f.overview("device=watch")
	assert.Equal(t, http.StatusBadRequest, code)
}
