package repository_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wiebe-xyz/funnelbarn/internal/domain"
)

// --------------------------------------------------------------------------
// Events
// --------------------------------------------------------------------------

var eventCounter int

func newEventID() string {
	eventCounter++
	return fmt.Sprintf("event-%06d", eventCounter)
}

func newTestEvent(projectID, sessionID string) domain.Event {
	return domain.Event{
		ID:         newEventID(),
		ProjectID:  projectID,
		SessionID:  sessionID,
		Name:       "page-view",
		URL:        "https://example.com/page",
		IngestID:   newEventID(),
		OccurredAt: time.Now().UTC(),
	}
}

func TestStore_InsertAndListEvents(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-events")
	require.NoError(t, err)

	e := newTestEvent(p.ID, "session-ev-001")
	err = s.InsertEvent(ctx, e)
	require.NoError(t, err)

	events, err := s.ListEvents(ctx, p.ID, 10, 0)
	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.Equal(t, e.Name, events[0].Name)
}

func TestStore_CountEvents(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-countevents")
	require.NoError(t, err)

	now := time.Now().UTC()
	for i := 0; i < 3; i++ {
		e := newTestEvent(p.ID, "session-count")
		e.OccurredAt = now
		err = s.InsertEvent(ctx, e)
		require.NoError(t, err)
	}

	n, err := s.CountEvents(ctx, p.ID, now.Add(-time.Hour), now.Add(time.Hour), "")
	require.NoError(t, err)
	assert.Equal(t, int64(3), n)
}

func TestStore_TopPages(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-toppages")
	require.NoError(t, err)

	now := time.Now().UTC()
	for i := 0; i < 3; i++ {
		e := newTestEvent(p.ID, "session-pages")
		e.URL = "https://example.com/home"
		e.OccurredAt = now
		err = s.InsertEvent(ctx, e)
		require.NoError(t, err)
	}
	e2 := newTestEvent(p.ID, "session-pages2")
	e2.URL = "https://example.com/about"
	e2.OccurredAt = now
	err = s.InsertEvent(ctx, e2)
	require.NoError(t, err)

	pages, err := s.TopPages(ctx, p.ID, now.Add(-time.Hour), now.Add(time.Hour), 10, "")
	require.NoError(t, err)
	assert.NotEmpty(t, pages)
	// Home should be first with 3 views.
	assert.Equal(t, "https://example.com/home", pages[0].URL)
	assert.Equal(t, int64(3), pages[0].Views)
}

func TestStore_PurgeOldEvents(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-purge")
	require.NoError(t, err)

	past := time.Now().UTC().Add(-48 * time.Hour)
	e := newTestEvent(p.ID, "session-purge")
	e.OccurredAt = past
	err = s.InsertEvent(ctx, e)
	require.NoError(t, err)

	cutoff := time.Now().UTC().Add(-24 * time.Hour)
	deleted, err := s.PurgeOldEvents(ctx, cutoff)
	require.NoError(t, err)
	assert.Equal(t, int64(1), deleted)

	events, err := s.ListEvents(ctx, p.ID, 10, 0)
	require.NoError(t, err)
	assert.Empty(t, events)
}

func TestStore_DailyEventCounts(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-daily")
	require.NoError(t, err)

	now := time.Now().UTC()
	// No events inserted — query on empty range returns empty series without error.
	series, err := s.DailyEventCounts(ctx, p.ID, now.Add(-time.Hour), now.Add(time.Hour), "")
	require.NoError(t, err)
	assert.Empty(t, series)
}

func TestStore_BounceRate(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-bounce")
	require.NoError(t, err)

	now := time.Now().UTC()
	// One session with one event (bounce).
	e := newTestEvent(p.ID, "session-bounce")
	e.OccurredAt = now
	err = s.InsertEvent(ctx, e)
	require.NoError(t, err)

	rate, err := s.BounceRate(ctx, p.ID, now.Add(-time.Hour), now.Add(time.Hour), "")
	require.NoError(t, err)
	assert.Equal(t, 1.0, rate) // 100% bounce rate
}

func TestStore_TopBrowsers(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-browsers")
	require.NoError(t, err)

	now := time.Now().UTC()
	e := newTestEvent(p.ID, "session-browser")
	e.Browser = "Chrome"
	e.OccurredAt = now
	err = s.InsertEvent(ctx, e)
	require.NoError(t, err)

	browsers, err := s.TopBrowsers(ctx, p.ID, now.Add(-time.Hour), now.Add(time.Hour), 10, "")
	require.NoError(t, err)
	assert.NotEmpty(t, browsers)
}

func TestStore_TopDeviceTypes(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-devices")
	require.NoError(t, err)

	now := time.Now().UTC()
	e := newTestEvent(p.ID, "session-device")
	e.DeviceType = "desktop"
	e.OccurredAt = now
	err = s.InsertEvent(ctx, e)
	require.NoError(t, err)

	devices, err := s.TopDeviceTypes(ctx, p.ID, now.Add(-time.Hour), now.Add(time.Hour), "")
	require.NoError(t, err)
	assert.NotEmpty(t, devices)
}

func TestStore_EnsureSetupAPIKey(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-setupkey")
	require.NoError(t, err)

	const hash = "hash9999999999999999999999999999999999999999999999999999999999999"
	err = s.EnsureSetupAPIKey(ctx, p.ID, hash)
	require.NoError(t, err)

	// Idempotent
	err = s.EnsureSetupAPIKey(ctx, p.ID, hash)
	require.NoError(t, err)

	keys, err := s.ListAPIKeys(ctx, p.ID)
	require.NoError(t, err)
	assert.Len(t, keys, 1)
	assert.Equal(t, "setup", keys[0].Name)
}

func TestStore_ListAllAPIKeys(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p1, err := s.CreateProject(ctx, "P1", "p1-allkeys")
	require.NoError(t, err)
	p2, err := s.CreateProject(ctx, "P2", "p2-allkeys")
	require.NoError(t, err)

	_, err = s.CreateAPIKey(ctx, "k1", p1.ID, "allhash1111111111111111111111111111111111111111111111111111111111", "ingest")
	require.NoError(t, err)
	_, err = s.CreateAPIKey(ctx, "k2", p2.ID, "allhash2222222222222222222222222222222222222222222222222222222222", "full")
	require.NoError(t, err)

	all, err := s.ListAllAPIKeys(ctx)
	require.NoError(t, err)
	assert.Len(t, all, 2)
}

func TestStore_HasProjects(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	has, err := s.HasProjects(ctx)
	require.NoError(t, err)
	assert.False(t, has)

	_, err = s.CreateProject(ctx, "First", "first-has")
	require.NoError(t, err)

	has, err = s.HasProjects(ctx)
	require.NoError(t, err)
	assert.True(t, has)
}

func TestStore_ActiveSessionCount(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-activesess")
	require.NoError(t, err)

	now := time.Now().UTC()
	sess := domain.Session{
		ID:          "active-sess-001",
		ProjectID:   p.ID,
		FirstSeenAt: now,
		LastSeenAt:  now,
	}
	err = s.UpsertSession(ctx, sess)
	require.NoError(t, err)

	count, err := s.ActiveSessionCount(ctx, p.ID, "", 5)
	require.NoError(t, err)
	assert.Equal(t, int64(1), count)
}

func TestStore_ListSessions(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-listsess")
	require.NoError(t, err)

	now := time.Now().UTC()
	for i := 0; i < 3; i++ {
		sess := domain.Session{
			ID:          fmt.Sprintf("list-sess-%d", i),
			ProjectID:   p.ID,
			FirstSeenAt: now,
			LastSeenAt:  now,
		}
		err = s.UpsertSession(ctx, sess)
		require.NoError(t, err)
	}

	sessions, err := s.ListSessions(ctx, p.ID, "", 10, 0)
	require.NoError(t, err)
	assert.Len(t, sessions, 3)
}

func TestStore_DailyUniqueSessions(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-dailyuniq")
	require.NoError(t, err)

	now := time.Now().UTC()
	// No events inserted — query on empty range returns empty series without error.
	series, err := s.DailyUniqueSessions(ctx, p.ID, now.Add(-time.Hour), now.Add(time.Hour), "")
	require.NoError(t, err)
	assert.Empty(t, series)
}

func TestStore_AvgEventsPerSession(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-avgepss")
	require.NoError(t, err)

	now := time.Now().UTC()
	// Session 1: 2 events
	for i := 0; i < 2; i++ {
		e := newTestEvent(p.ID, "session-avg-1")
		e.OccurredAt = now
		err = s.InsertEvent(ctx, e)
		require.NoError(t, err)
	}
	// Session 2: 1 event
	e := newTestEvent(p.ID, "session-avg-2")
	e.OccurredAt = now
	err = s.InsertEvent(ctx, e)
	require.NoError(t, err)

	avg, err := s.AvgEventsPerSession(ctx, p.ID, now.Add(-time.Hour), now.Add(time.Hour), "")
	require.NoError(t, err)
	assert.InDelta(t, 1.5, avg, 0.01)
}

func TestStore_TopEventNames(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-topevents")
	require.NoError(t, err)

	now := time.Now().UTC()
	for i := 0; i < 3; i++ {
		e := newTestEvent(p.ID, "session-topev")
		e.Name = "page-view"
		e.OccurredAt = now
		err = s.InsertEvent(ctx, e)
		require.NoError(t, err)
	}

	names, err := s.TopEventNames(ctx, p.ID, now.Add(-time.Hour), now.Add(time.Hour), 10, "")
	require.NoError(t, err)
	require.Len(t, names, 1)
	assert.Equal(t, "page-view", names[0].Name)
	assert.Equal(t, int64(3), names[0].Count)
}

func TestStore_ProjectBySlug(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Slug Test", "slug-test")
	require.NoError(t, err)

	got, err := s.ProjectBySlug(ctx, "slug-test")
	require.NoError(t, err)
	assert.Equal(t, p.ID, got.ID)
}

func TestStore_EnsureProject(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	// First call should create the project.
	p, err := s.EnsureProject(ctx, "ensure-slug")
	require.NoError(t, err)
	assert.NotEmpty(t, p.ID)

	// Second call should return same project.
	p2, err := s.EnsureProject(ctx, "ensure-slug")
	require.NoError(t, err)
	assert.Equal(t, p.ID, p2.ID)
}

// TestStore_EnsureProject_RejectsInvalidSlug verifies INGEST-1: a forged
// x-funnelbarn-project header carrying a garbage/traversal slug on an
// instance-wide key must not be able to auto-create junk projects.
func TestStore_EnsureProject_RejectsInvalidSlug(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	for _, slug := range []string{"../evil", "Has Spaces", "UPPER", "bad_slug", "trailing-"} {
		_, err := s.EnsureProject(ctx, slug)
		require.Errorf(t, err, "expected EnsureProject(%q) to be rejected", slug)
	}

	projects, err := s.ListProjects(ctx)
	require.NoError(t, err)
	require.Empty(t, projects, "no junk projects should have been created")
}

func TestStore_TopCountries(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-countries")
	require.NoError(t, err)

	now := time.Now().UTC()
	e := newTestEvent(p.ID, "session-countries")
	e.CountryCode = "US"
	e.OccurredAt = now
	err = s.InsertEvent(ctx, e)
	require.NoError(t, err)

	countries, err := s.TopCountries(ctx, p.ID, now.Add(-time.Hour), now.Add(time.Hour), 10, "")
	require.NoError(t, err)
	assert.NotEmpty(t, countries)
}

func TestStore_TopOSSystems(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-os")
	require.NoError(t, err)

	now := time.Now().UTC()
	e := newTestEvent(p.ID, "session-os")
	e.OS = "macOS"
	e.OccurredAt = now
	err = s.InsertEvent(ctx, e)
	require.NoError(t, err)

	oss, err := s.TopOSSystems(ctx, p.ID, now.Add(-time.Hour), now.Add(time.Hour), 10, "")
	require.NoError(t, err)
	assert.NotEmpty(t, oss)
}

func TestStore_TopUTMCampaigns(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-utmcampaign")
	require.NoError(t, err)

	now := time.Now().UTC()
	e := newTestEvent(p.ID, "session-utmcampaign")
	e.UTMCampaign = "summer-sale"
	e.OccurredAt = now
	err = s.InsertEvent(ctx, e)
	require.NoError(t, err)

	campaigns, err := s.TopUTMCampaigns(ctx, p.ID, now.Add(-time.Hour), now.Add(time.Hour), 10, "")
	require.NoError(t, err)
	assert.NotEmpty(t, campaigns)
}

func TestStore_TopUTMMediums(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-utmmedium")
	require.NoError(t, err)

	now := time.Now().UTC()
	e := newTestEvent(p.ID, "session-utmmedium")
	e.UTMMedium = "email"
	e.OccurredAt = now
	err = s.InsertEvent(ctx, e)
	require.NoError(t, err)

	mediums, err := s.TopUTMMediums(ctx, p.ID, now.Add(-time.Hour), now.Add(time.Hour), 10, "")
	require.NoError(t, err)
	assert.NotEmpty(t, mediums)
}

func TestStore_CountNewEvents(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-countnewe")
	require.NoError(t, err)

	now := time.Now().UTC()
	e := newTestEvent(p.ID, "session-countnew")
	e.OccurredAt = now
	err = s.InsertEvent(ctx, e)
	require.NoError(t, err)

	n, err := s.CountNewEvents(ctx, p.ID, now.Add(-time.Hour), "")
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)
}

// A key can be mapped to an environment (#545): the lookup returns it, the
// listings carry it, an unmapped key reads as empty, and an unknown id errors.
func TestStore_APIKeyEnvironment(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-keyenv")
	require.NoError(t, err)
	const hash = "hash5555555555555555555555555555555555555555555555555555555555555"
	key, err := s.CreateAPIKey(ctx, "mapped", p.ID, hash, "ingest")
	require.NoError(t, err)
	assert.Empty(t, key.Environment)

	env, err := s.APIKeyEnvironmentSHA256(ctx, hash)
	require.NoError(t, err)
	assert.Empty(t, env)

	require.NoError(t, s.SetAPIKeyEnvironment(ctx, key.ID, "staging"))
	env, err = s.APIKeyEnvironmentSHA256(ctx, hash)
	require.NoError(t, err)
	assert.Equal(t, "staging", env)

	keys, err := s.ListAPIKeys(ctx, p.ID)
	require.NoError(t, err)
	require.Len(t, keys, 1)
	assert.Equal(t, "staging", keys[0].Environment)

	env, err = s.APIKeyEnvironmentSHA256(ctx, "unknown-hash")
	require.NoError(t, err)
	assert.Empty(t, env)

	err = s.SetAPIKeyEnvironment(ctx, "no-such-key", "staging")
	assert.True(t, domain.IsNotFound(err))
}
