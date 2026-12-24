package pages_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wiebe-xyz/funnelbarn/internal/environment"
	"github.com/wiebe-xyz/funnelbarn/internal/features/pages"
)

func (f *fixture) record(id, session string, hour int, playable, bot bool) {
	f.t.Helper()
	chunks := 0
	if playable {
		chunks = 1
	}
	_, err := f.store.DB().Exec(`INSERT INTO recordings
		(id, project_id, session_id, environment, chunk_count, has_snapshot, is_bot, started_at)
		VALUES (?, ?, ?, 'production', ?, ?, ?, ?)`,
		id, f.project, session, chunks, playable, bot, start.Add(time.Duration(hour)*time.Hour))
	require.NoError(f.t, err)
}

func (f *fixture) recordings(query string) (int, pages.Recordings) {
	f.t.Helper()
	h := pages.NewHandler(pages.NewReadStore(f.store.ReadDB()))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /projects/{id}/pages/recordings", h.Recordings)
	req := httptest.NewRequest(http.MethodGet, "/projects/"+f.project+"/pages/recordings?from=2026-03-01T00:00:00Z&to=2026-03-02T00:00:00Z&"+query, nil)
	req = req.WithContext(environment.WithContext(context.Background(), ""))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var out pages.Recordings
	if rec.Code == http.StatusOK {
		require.NoError(f.t, json.Unmarshal(rec.Body.Bytes(), &out))
	}
	return rec.Code, out
}

func ids(r pages.Recordings) []string {
	out := []string{}
	for _, rec := range r.Recordings {
		out = append(out, rec.ID)
	}
	return out
}

func TestRecordingsAreThoseOfSessionsThatSawThePage(t *testing.T) {
	f := listFixture(t)
	f.record("first", "s1", 1, true, false)
	f.record("phone", "s2", 2, true, false)
	f.record("elsewhere", "s4", 3, true, false)
	f.record("broken", "s3", 4, false, false)
	f.record("robot", "s3", 5, true, true)

	code, out := f.recordings(home)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, []string{"phone", "first"}, ids(out), "newest first, playable, of people")
	assert.Equal(t, int64(2), out.Total)

	_, mobile := f.recordings(home + "&device=mobile")
	assert.Equal(t, []string{"phone"}, ids(mobile))

	_, none := f.recordings(home + "&browser=Netscape")
	assert.Empty(t, none.Recordings)
	assert.Zero(t, none.Total)

	_, second := f.recordings(home + "&limit=1&offset=1")
	assert.Equal(t, []string{"first"}, ids(second))
	assert.Equal(t, int64(2), second.Total)

	for _, bad := range []string{"", home + "&limit=0", home + "&offset=-1"} {
		code, _ := f.recordings(bad)
		assert.Equal(t, http.StatusBadRequest, code, bad)
	}
}
