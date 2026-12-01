package widgets_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wiebe-xyz/funnelbarn/internal/domain"
	"github.com/wiebe-xyz/funnelbarn/internal/features/widgets"
	"github.com/wiebe-xyz/funnelbarn/internal/idgen"
	"github.com/wiebe-xyz/funnelbarn/internal/repository/repotest"
)

func TestWidget_CRUD(t *testing.T) {
	ctx := context.Background()
	s := repotest.Open(t)
	ws := widgets.NewStore(s.DB(), s.ReadDB())
	p, _ := s.CreateProject(ctx, "Widgets", "widgets-crud")

	// Create — size out of range gets clamped to 1.
	w, err := ws.CreateWidget(ctx, widgets.Widget{
		ProjectID: p.ID,
		EventName: "page_view",
		Property:  "browser",
		Title:     "Browsers",
		Position:  0,
		Size:      99,
	})
	require.NoError(t, err)
	assert.NotEmpty(t, w.ID)
	assert.Equal(t, "Browsers", w.Title)
	assert.Equal(t, 1, w.Size)
	assert.False(t, w.CreatedAt.IsZero())

	// Read by ID.
	got, err := ws.WidgetByID(ctx, w.ID)
	require.NoError(t, err)
	assert.Equal(t, w.ID, got.ID)
	assert.Equal(t, "browser", got.Property)

	// List.
	list, err := ws.ListWidgets(ctx, p.ID)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, w.ID, list[0].ID)

	// Update.
	w.Title = "Updated"
	w.Property = "os"
	w.Size = 2
	updated, err := ws.UpdateWidget(ctx, w)
	require.NoError(t, err)
	assert.Equal(t, "Updated", updated.Title)
	assert.Equal(t, "os", updated.Property)
	assert.Equal(t, 2, updated.Size)

	// Delete.
	require.NoError(t, ws.DeleteWidget(ctx, w.ID))
	_, err = ws.WidgetByID(ctx, w.ID)
	assert.ErrorIs(t, err, sql.ErrNoRows)

	empty, err := ws.ListWidgets(ctx, p.ID)
	require.NoError(t, err)
	assert.Empty(t, empty)
}

func TestWidgetBreakdown_TotalCount(t *testing.T) {
	ctx := context.Background()
	s := repotest.Open(t)
	ws := widgets.NewStore(s.DB(), s.ReadDB())
	p, _ := s.CreateProject(ctx, "WB", "wb-total")

	now := time.Now().UTC().Truncate(time.Second)
	for i := 0; i < 3; i++ {
		e := domain.Event{
			ID:         randomHex(t) + string(rune('a'+i)),
			ProjectID:  p.ID,
			SessionID:  "s1",
			Name:       "signup",
			IngestID:   "ing-" + randomHex(t) + string(rune('a'+i)),
			OccurredAt: now,
		}
		require.NoError(t, s.InsertEvent(ctx, e))
	}

	// Empty property → total count only.
	res, err := ws.WidgetBreakdown(ctx, p.ID, "", "signup", "", 100, 10)
	require.NoError(t, err)
	require.Len(t, res, 1)
	assert.Equal(t, "_total", res[0].Value)
	assert.EqualValues(t, 3, res[0].Count)
}

func TestWidgetBreakdown_MetadataColumn(t *testing.T) {
	ctx := context.Background()
	s := repotest.Open(t)
	ws := widgets.NewStore(s.DB(), s.ReadDB())
	p, _ := s.CreateProject(ctx, "WB", "wb-meta")

	now := time.Now().UTC().Truncate(time.Second)
	for _, browser := range []string{"Chrome", "Chrome", "Firefox"} {
		e := domain.Event{
			ID:         randomHex(t) + browser,
			ProjectID:  p.ID,
			SessionID:  "s1",
			Name:       "page_view",
			Browser:    browser,
			IngestID:   "ing-" + randomHex(t) + browser,
			OccurredAt: now,
		}
		require.NoError(t, s.InsertEvent(ctx, e))
	}

	res, err := ws.WidgetBreakdown(ctx, p.ID, "", "page_view", "browser", 100, 10)
	require.NoError(t, err)
	require.NotEmpty(t, res)
	// Chrome (2) should rank first.
	assert.Equal(t, "Chrome", res[0].Value)
	assert.EqualValues(t, 2, res[0].Count)
}

func TestWidgetBreakdown_JSONProperty(t *testing.T) {
	ctx := context.Background()
	s := repotest.Open(t)
	ws := widgets.NewStore(s.DB(), s.ReadDB())
	p, _ := s.CreateProject(ctx, "WB", "wb-json")

	now := time.Now().UTC().Truncate(time.Second)
	for _, plan := range []string{"pro", "pro", "free"} {
		e := domain.Event{
			ID:         randomHex(t) + plan,
			ProjectID:  p.ID,
			SessionID:  "s1",
			Name:       "signup",
			Properties: `{"plan":"` + plan + `"}`,
			IngestID:   "ing-" + randomHex(t) + plan,
			OccurredAt: now,
		}
		require.NoError(t, s.InsertEvent(ctx, e))
	}

	res, err := ws.WidgetBreakdown(ctx, p.ID, "", "signup", "plan", 100, 10)
	require.NoError(t, err)
	require.NotEmpty(t, res)
	assert.Equal(t, "pro", res[0].Value)
	assert.EqualValues(t, 2, res[0].Count)
}

func TestWidgetBreakdown_InvalidPropertyName(t *testing.T) {
	ctx := context.Background()
	s := repotest.Open(t)
	ws := widgets.NewStore(s.DB(), s.ReadDB())
	p, _ := s.CreateProject(ctx, "WB", "wb-invalid")

	_, err := ws.WidgetBreakdown(ctx, p.ID, "", "signup", "bad name!", 100, 10)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid property name")
}

// randomHex returns a short random hex string for unique test ids.
func randomHex(t *testing.T) string {
	t.Helper()
	id, err := idgen.UUID()
	require.NoError(t, err)
	return id[:8]
}

func TestWidgetBreakdown_FiltersByEnvironment(t *testing.T) {
	ctx := context.Background()
	s := repotest.Open(t)
	ws := widgets.NewStore(s.DB(), s.ReadDB())
	p, _ := s.CreateProject(ctx, "WEnv", "wenv")

	now := time.Now().UTC().Truncate(time.Second)
	for i, c := range []struct{ env, browser string }{
		{"production", "Chrome"}, {"production", "Chrome"}, {"staging", "Firefox"},
	} {
		require.NoError(t, s.InsertEvent(ctx, domain.Event{
			ID: randomHex(t) + string(rune('a'+i)), ProjectID: p.ID, SessionID: "s1", Name: "view",
			Environment: c.env, Browser: c.browser,
			IngestID: "ing-" + randomHex(t) + string(rune('a'+i)), OccurredAt: now,
		}))
	}

	for _, c := range []struct {
		env  string
		want int64
	}{{"", 3}, {"production", 2}, {"staging", 1}, {"test", 0}} {
		total, err := ws.WidgetBreakdown(ctx, p.ID, c.env, "view", "", 100, 10)
		require.NoError(t, err)
		require.Len(t, total, 1)
		assert.Equal(t, c.want, total[0].Count, "total env=%q", c.env)
	}

	byBrowser, err := ws.WidgetBreakdown(ctx, p.ID, "staging", "view", "browser", 100, 10)
	require.NoError(t, err)
	require.Len(t, byBrowser, 1)
	assert.Equal(t, "Firefox", byBrowser[0].Value)

	byProp, err := ws.WidgetBreakdown(ctx, p.ID, "production", "view", "plan", 100, 10)
	require.NoError(t, err)
	assert.Empty(t, byProp)
}
