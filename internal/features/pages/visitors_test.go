package pages_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wiebe-xyz/funnelbarn/internal/environment"
	"github.com/wiebe-xyz/funnelbarn/internal/features/pages"
)

const (
	ada       = "203.0.113.5"
	ben       = "203.0.113.9"
	marchDays = "from=2026-03-01T00:00:00Z&to=2026-03-03T00:00:00Z&"
)

// visitorFixture has one address that came twice, one that came once, one user
// the site identified from two addresses, and one visit with no address.
func visitorFixture(t *testing.T) *fixture {
	f := newFixture(t)
	f.send(hit{session: "s1", url: "https://site.test/", ip: ada, referrer: "news.example"})
	f.send(hit{session: "s1", name: "signup_click", url: "https://site.test/", ip: ada, props: `{"plan":"pro"}`})
	f.send(hit{session: "s2", url: "https://site.test/", ip: ada})
	f.send(hit{session: "s2", url: "https://site.test/pricing", ip: ada})
	f.send(hit{session: "s3", url: "https://site.test/", ip: ben, device: "mobile"})
	f.send(hit{session: "s4", url: "https://site.test/", ip: "203.0.113.20", user: "u1"})
	f.send(hit{session: "s5", url: "https://site.test/docs", ip: "203.0.113.21", user: "u1"})
	f.send(hit{session: "s6", url: "https://site.test/"})
	f.index()
	return f
}

func (f *fixture) call(env, path, query string, out any) int {
	f.t.Helper()
	h := pages.NewHandler(pages.NewReadStore(f.store.ReadDB()))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /projects/{id}/pages/visitors", h.Visitors)
	mux.HandleFunc("GET /projects/{id}/pages/visitor", h.Visitor)
	req := httptest.NewRequest(http.MethodGet, "/projects/"+f.project+"/pages/"+path+"?"+query, nil)
	req = req.WithContext(environment.WithContext(context.Background(), env))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code == http.StatusOK {
		require.NoError(f.t, json.Unmarshal(rec.Body.Bytes(), out))
	}
	return rec.Code
}

func (f *fixture) visitors(query string) (int, pages.Visitors) {
	f.t.Helper()
	var out pages.Visitors
	return f.call("", "visitors", marchDays+query, &out), out
}

func (f *fixture) visitor(env, query string) (int, pages.Visitor) {
	f.t.Helper()
	var out pages.Visitor
	return f.call(env, "visitor", query, &out), out
}

func handles(v pages.Visitors) []string {
	out := []string{}
	for _, row := range v.Visitors {
		out = append(out, row.SessionID)
	}
	return out
}

func TestVisitorsAreGroupedByUserAndOtherwiseByAddress(t *testing.T) {
	f := visitorFixture(t)

	code, out := f.visitors("sort=first_seen&order=asc")
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, int64(4), out.Total)
	assert.Equal(t, int64(2), out.Repeat)
	require.Equal(t, []string{"s2", "s3", "s5", "s6"}, handles(out), "each named by their latest visit")

	first := out.Visitors[0]
	assert.Equal(t, ada, first.IP)
	assert.Equal(t, int64(2), first.Visits)
	assert.Equal(t, int64(3), first.Views)
	assert.Equal(t, int64(2), first.Pages)
	assert.Equal(t, "residential", first.Connection)
	assert.False(t, first.Identified)
	assert.True(t, first.FirstSeen.Before(first.LastSeen))
	assert.True(t, out.Visitors[2].Identified)
	assert.Equal(t, int64(2), out.Visitors[2].Visits, "two addresses, one user")
}

func TestVisitorsFilterSortAndPage(t *testing.T) {
	f := visitorFixture(t)

	_, repeat := f.visitors("repeat=1&sort=views")
	assert.Equal(t, []string{"s2", "s5"}, handles(repeat))
	assert.Equal(t, int64(2), repeat.Total)

	_, pricing := f.visitors("page=site.test%2Fpricing")
	assert.Equal(t, []string{"s2"}, handles(pricing))

	_, phones := f.visitors("device=mobile")
	assert.Equal(t, []string{"s3"}, handles(phones))

	_, second := f.visitors("sort=ip&order=asc&limit=1&offset=1")
	assert.Equal(t, int64(4), second.Total)
	assert.Len(t, second.Visitors, 1)

	for column := range map[string]bool{"ip": true, "country": true, "device": true, "browser": true, "os": true,
		"visits": true, "views": true, "pages": true, "engaged": true, "first_seen": true, "last_seen": true} {
		code, out := f.visitors("sort=" + column)
		assert.Equal(t, http.StatusOK, code, column)
		assert.Len(t, out.Visitors, 4, column)
	}

	for _, bad := range []string{"sort=name", "order=up", "repeat=yes", "limit=0", "offset=-1"} {
		code, _ := f.visitors(bad)
		assert.Equal(t, http.StatusBadRequest, code, bad)
	}
}

func TestAVisitorShowsEveryVisitAndEvent(t *testing.T) {
	f := visitorFixture(t)
	f.record("watch", "s1", 1, true, false)
	f.record("broken", "s2", 2, false, false)

	code, out := f.visitor("", "session=s1")
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, ada, out.IP)
	assert.Equal(t, "s2", out.SessionID, "the latest visit")
	assert.Equal(t, int64(2), out.Visits)
	assert.Equal(t, int64(3), out.Views)
	assert.False(t, out.Truncated)

	require.Len(t, out.Sessions, 2)
	newest, oldest := out.Sessions[0], out.Sessions[1]
	assert.Equal(t, "s2", newest.SessionID)
	assert.Equal(t, int64(2), newest.Views)
	assert.Empty(t, newest.Recordings, "nothing that can be played")
	assert.Equal(t, "news.example", oldest.Source)
	require.Len(t, oldest.Recordings, 1)
	assert.Equal(t, "watch", oldest.Recordings[0].ID)
	require.Len(t, oldest.Steps, 2)
	assert.Equal(t, "page_view", oldest.Steps[0].Name)
	assert.Equal(t, "signup_click", oldest.Steps[1].Name)
	assert.Equal(t, "site.test/", oldest.Steps[1].Page)
	assert.JSONEq(t, `{"plan":"pro"}`, string(oldest.Steps[1].Properties))

	_, second := f.visitor("", "session=s1&limit=1&offset=1")
	require.Len(t, second.Sessions, 1)
	assert.Equal(t, "s1", second.Sessions[0].SessionID)
	assert.Equal(t, int64(2), second.Visits)

	_, past := f.visitor("", "session=s1&offset=5")
	assert.Empty(t, past.Sessions)

	_, user := f.visitor("", "session=s4")
	assert.True(t, user.Identified)
	assert.Equal(t, int64(2), user.Visits)

	_, alone := f.visitor("", "session=s6")
	assert.Equal(t, int64(1), alone.Visits)
	assert.Empty(t, alone.IP)
}

func TestVisitorRefusesWhatItCannotAnswer(t *testing.T) {
	f := visitorFixture(t)
	for query, want := range map[string]int{
		"":                       http.StatusBadRequest,
		"session=s1&limit=101":   http.StatusBadRequest,
		"session=s1&offset=back": http.StatusBadRequest,
		"session=nobody":         http.StatusNotFound,
	} {
		code, _ := f.visitor("", query)
		assert.Equal(t, want, code, query)
	}
	code, _ := f.visitor("staging", "session=s1")
	assert.Equal(t, http.StatusNotFound, code, "nothing in that environment")

	require.NoError(t, f.store.ReadDB().Close())
	code, _ = f.visitor("", "session=s1")
	assert.Equal(t, http.StatusInternalServerError, code)
	code, _ = f.visitors("")
	assert.Equal(t, http.StatusInternalServerError, code)
}
