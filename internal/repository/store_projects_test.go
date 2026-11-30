package repository_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wiebe-xyz/funnelbarn/internal/domain"
)

// --------------------------------------------------------------------------
// Projects
// --------------------------------------------------------------------------

func TestStore_CreateProject(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Happy Path", "happy-path")
	require.NoError(t, err)
	assert.NotEmpty(t, p.ID)
	assert.Equal(t, "Happy Path", p.Name)
	assert.Equal(t, "happy-path", p.Slug)
	assert.Equal(t, "active", p.Status)
	assert.False(t, p.CreatedAt.IsZero())
}

func TestStore_CreateProject_DuplicateSlug(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	_, err := s.CreateProject(ctx, "First", "duplicate-slug")
	require.NoError(t, err)

	_, err = s.CreateProject(ctx, "Second", "duplicate-slug")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "UNIQUE")
}

func TestStore_ProjectByID_NotFound(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	_, err := s.ProjectByID(ctx, "nonexistent-id")
	assert.ErrorIs(t, err, sql.ErrNoRows)
}

func TestStore_ListProjects_Empty(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	projects, err := s.ListProjects(ctx)
	require.NoError(t, err)
	assert.NotNil(t, projects)
	assert.Empty(t, projects)
}

func TestStore_UpdateProject(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Original", "the-slug")
	require.NoError(t, err)

	updated, err := s.UpdateProject(ctx, p.ID, "Updated Name", "example.org")
	require.NoError(t, err)
	assert.Equal(t, "Updated Name", updated.Name)
	assert.Equal(t, "example.org", updated.Domain)
	assert.Equal(t, "the-slug", updated.Slug) // slug unchanged
}

func TestStore_DeleteProject(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Temp", "temp")
	require.NoError(t, err)

	err = s.DeleteProject(ctx, p.ID)
	require.NoError(t, err)

	_, err = s.ProjectByID(ctx, p.ID)
	assert.ErrorIs(t, err, sql.ErrNoRows)
}

func TestStore_ApproveProject(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.EnsureProjectPending(ctx, "Site", "site-approve")
	require.NoError(t, err)
	assert.Equal(t, "pending", p.Status)

	approved, err := s.ApproveProject(ctx, p.ID)
	require.NoError(t, err)
	assert.Equal(t, "active", approved.Status)
}

func TestStore_EnsureProjectPending(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.EnsureProjectPending(ctx, "New Site", "new-site")
	require.NoError(t, err)
	assert.Equal(t, "pending", p.Status)
	assert.Equal(t, "New Site", p.Name)

	// Second call should return same project unchanged.
	p2, err := s.EnsureProjectPending(ctx, "New Site", "new-site")
	require.NoError(t, err)
	assert.Equal(t, p.ID, p2.ID)
}

func TestListProjects(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	_, err := s.CreateProject(ctx, "Alpha", "alpha")
	require.NoError(t, err)
	_, err = s.CreateProject(ctx, "Beta", "beta")
	require.NoError(t, err)

	projects, err := s.ListProjects(ctx)
	require.NoError(t, err)
	require.Len(t, projects, 2)
	// Ordered by name.
	require.Equal(t, "Alpha", projects[0].Name)
	require.Equal(t, "Beta", projects[1].Name)
}

// TestDeleteProject_NoOrphans verifies DEL-1: deleting a project removes every
// child row — both the FK-cascade tables (events, recordings) and the
// recording_traces table, which has no foreign key and must be deleted
// explicitly. A regression here (e.g. FKs silently off, or the explicit delete
// dropped) leaves tenant data behind after a "delete project".
func TestDeleteProject_NoOrphans(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Tenant", "tenant-orphans")
	require.NoError(t, err)

	require.NoError(t, s.InsertEvent(ctx, domain.Event{
		ID: "e1", ProjectID: p.ID, SessionID: "sess1", Name: "pageview",
		IngestID: "ing1", OccurredAt: time.Now().UTC(),
	}))
	require.NoError(t, s.UpsertRecording(ctx, domain.Recording{
		ID: "rec1", ProjectID: p.ID, SessionID: "sess1", StartedAt: time.Now().UTC(),
	}))
	require.NoError(t, s.InsertTraceLinks(ctx, p.ID, "sess1", "rec1", []domain.TraceLink{
		{TraceID: "trace1", OccurredAt: time.Now().UTC()},
	}))

	require.NoError(t, s.DeleteProject(ctx, p.ID))

	for _, table := range []string{"events", "recordings", "recording_traces"} {
		var n int
		err := s.DB().QueryRowContext(ctx,
			"SELECT COUNT(*) FROM "+table+" WHERE project_id = ?", p.ID).Scan(&n)
		require.NoError(t, err)
		require.Zerof(t, n, "expected no orphaned rows in %s after project delete, found %d", table, n)
	}
}

// EnsureProject marks deterministically hopeless slugs with
// ErrProjectUnresolvable so the ingest worker can dead-letter the record
// immediately instead of retrying an insert that must fail the project_id
// foreign key every time.
func TestEnsureProject_UnresolvableSlugsAreMarked(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	cases := map[string]string{
		"UUID with no matching project": "bad8320c-8aef-408b-a0bf-df4b0adc3877",
		"path traversal":                "../../etc/passwd",
	}
	for name, slug := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := store.EnsureProject(ctx, slug)
			if err == nil {
				t.Fatalf("expected EnsureProject(%q) to fail", slug)
			}
			if !errors.Is(err, domain.ErrProjectUnresolvable) {
				t.Errorf("expected ErrProjectUnresolvable, got %v", err)
			}
		})
	}
}
