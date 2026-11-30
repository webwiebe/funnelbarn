package repository_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wiebe-xyz/funnelbarn/internal/domain"
)

// --------------------------------------------------------------------------
// Sessions
// --------------------------------------------------------------------------

func TestStore_UpsertSession_Create(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-session")
	require.NoError(t, err)

	now := time.Now().UTC().Truncate(time.Second)
	sess := domain.Session{
		ID:          "session-001",
		ProjectID:   p.ID,
		FirstSeenAt: now,
		LastSeenAt:  now,
		EntryURL:    "https://example.com",
		DeviceType:  "desktop",
	}
	err = s.UpsertSession(ctx, sess)
	require.NoError(t, err)

	got, err := s.SessionByID(ctx, p.ID, "session-001")
	require.NoError(t, err)
	assert.Equal(t, "session-001", got.ID)
	assert.Equal(t, p.ID, got.ProjectID)
	assert.Equal(t, "https://example.com", got.EntryURL)
	assert.Equal(t, 1, got.EventCount)
}

func TestStore_UpsertSession_Update(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-sessionupdate")
	require.NoError(t, err)

	now := time.Now().UTC().Truncate(time.Second)
	sess := domain.Session{
		ID:          "session-update",
		ProjectID:   p.ID,
		FirstSeenAt: now,
		LastSeenAt:  now,
	}
	err = s.UpsertSession(ctx, sess)
	require.NoError(t, err)

	// Upsert again should increment event_count.
	sess.LastSeenAt = now.Add(time.Minute)
	err = s.UpsertSession(ctx, sess)
	require.NoError(t, err)

	got, err := s.SessionByID(ctx, p.ID, "session-update")
	require.NoError(t, err)
	assert.Equal(t, 2, got.EventCount)
}

// The whole point of the composite key: two projects emitting the same session
// ID get two rows, and each project's counts move independently. Keyed on id
// alone these upserts landed on one row whose project_id was decided by write
// order, and 54% of the events table was affected.
func TestStore_UpsertSession_SameIDInTwoProjects(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	pa, err := s.CreateProject(ctx, "A", "proj-collide-a")
	require.NoError(t, err)
	pc, err := s.CreateProject(ctx, "C", "proj-collide-c")
	require.NoError(t, err)

	now := time.Now().UTC().Truncate(time.Second)
	base := domain.Session{ID: "shared-id", FirstSeenAt: now, LastSeenAt: now}

	a := base
	a.ProjectID = pa.ID
	a.EntryURL = "https://a.example/landing"
	require.NoError(t, s.UpsertSession(ctx, a))

	c := base
	c.ProjectID = pc.ID
	c.EntryURL = "https://c.example/home"
	require.NoError(t, s.UpsertSession(ctx, c))

	// Two more events for A only.
	a.LastSeenAt = now.Add(time.Minute)
	require.NoError(t, s.UpsertSession(ctx, a))
	require.NoError(t, s.UpsertSession(ctx, a))

	forA, err := s.ListSessions(ctx, pa.ID, "", 10, 0)
	require.NoError(t, err)
	require.Len(t, forA, 1)
	assert.Equal(t, 3, forA[0].EventCount, "project A should count its own three events")
	assert.Equal(t, "https://a.example/landing", forA[0].EntryURL)

	forC, err := s.ListSessions(ctx, pc.ID, "", 10, 0)
	require.NoError(t, err)
	require.Len(t, forC, 1, "project C must not have been overwritten by A")
	assert.Equal(t, 1, forC[0].EventCount, "project C should count only its own event")
	assert.Equal(t, "https://c.example/home", forC[0].EntryURL,
		"project C's entry URL was overwritten by project A")
}

// --------------------------------------------------------------------------
// Users
// --------------------------------------------------------------------------

func TestStore_UserByUsername_NotFound(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	_, err := s.UserByUsername(ctx, "nonexistent")
	assert.ErrorIs(t, err, sql.ErrNoRows)
}

func TestUpsertUser(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	err := s.UpsertUser(ctx, "admin", "$2a$10$fakehash")
	require.NoError(t, err)

	u, err := s.UserByUsername(ctx, "admin")
	require.NoError(t, err)
	require.Equal(t, "admin", u.Username)

	// Upsert again with new hash.
	err = s.UpsertUser(ctx, "admin", "$2a$10$newhash")
	require.NoError(t, err)

	u2, err := s.UserByUsername(ctx, "admin")
	require.NoError(t, err)
	require.Equal(t, "$2a$10$newhash", u2.PasswordHash)
}
