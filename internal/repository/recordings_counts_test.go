package repository_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wiebe-xyz/funnelbarn/internal/domain"
)

func TestRecordingCounts_GroupsByEnvironmentAndHostWithinWindow(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	p, err := s.CreateProject(ctx, "Counts", "counts")
	require.NoError(t, err)
	other, err := s.CreateProject(ctx, "Other", "other")
	require.NoError(t, err)

	now := time.Now().UTC().Truncate(time.Second)
	add := func(id, projectID, env, url string, snapshot bool, at time.Time) {
		r := makeRecording(projectID, "s-"+id, at)
		r.ID, r.Environment, r.PageURL, r.HasSnapshot = id, env, url, snapshot
		require.NoError(t, s.UpsertRecording(ctx, r))
	}
	add("a", p.ID, "production", "https://one.example.com/x", true, now.Add(-3*time.Hour))
	add("b", p.ID, "production", "https://one.example.com/", false, now.Add(-time.Hour))
	add("c", p.ID, "production", "https://two.example.com", true, now.Add(-2*time.Hour))
	add("d", p.ID, "production", "no-scheme-url", true, now.Add(-4*time.Hour))
	add("e", p.ID, "staging", "https://one.example.com/s", true, now.Add(-30*time.Minute))
	add("f", p.ID, "production", "https://one.example.com/old", true, now.AddDate(0, 0, -30))
	add("g", other.ID, "production", "https://one.example.com/", true, now)

	window := domain.RecordingCountOpts{From: now.Add(-24 * time.Hour), To: now}

	byEnv, err := s.RecordingCounts(ctx, p.ID, window)
	require.NoError(t, err)
	require.Len(t, byEnv, 2)
	assert.Equal(t, "production", byEnv[0].Environment)
	assert.EqualValues(t, 4, byEnv[0].Recordings)
	assert.EqualValues(t, 3, byEnv[0].Playable)
	assert.True(t, byEnv[0].NewestStartedAt.Equal(now.Add(-time.Hour)), "newest = %v", byEnv[0].NewestStartedAt)
	assert.Empty(t, byEnv[0].Host)
	assert.Equal(t, "staging", byEnv[1].Environment)

	window.Environment, window.ByHost = "production", true
	byHost, err := s.RecordingCounts(ctx, p.ID, window)
	require.NoError(t, err)
	require.Len(t, byHost, 3)
	assert.Equal(t, "", byHost[0].Host, "a page URL without a scheme groups under the empty host")
	assert.Equal(t, "one.example.com", byHost[1].Host)
	assert.EqualValues(t, 2, byHost[1].Recordings)
	assert.Equal(t, "two.example.com", byHost[2].Host)

	none, err := s.RecordingCounts(ctx, "missing", window)
	require.NoError(t, err)
	assert.Empty(t, none)
}

func TestRecordingCounts_RejectsUnreadableStartTime(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	p, err := s.CreateProject(ctx, "Bad", "bad")
	require.NoError(t, err)
	r := makeRecording(p.ID, "s", time.Now().UTC())
	r.ID = "r"
	require.NoError(t, s.UpsertRecording(ctx, r))
	_, err = s.DB().ExecContext(ctx, `UPDATE recordings SET started_at = '2026-01-01 garbage' WHERE id = 'r'`)
	require.NoError(t, err)
	_, err = s.RecordingCounts(ctx, p.ID, domain.RecordingCountOpts{From: time.Time{}, To: time.Now().Add(time.Hour)})
	assert.Error(t, err)
}
