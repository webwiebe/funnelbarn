package repository

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wiebe-xyz/funnelbarn/internal/domain"
)

// FlagEvaluationsForSession takes the project first and the session second,
// like every other method of the port. Both are strings, so a swapped call
// compiles and returns nothing; this pins the order against the data.
func TestFlagEvaluationsForSessionTakesProjectThenSession(t *testing.T) {
	ctx := context.Background()
	s := openFlagUsageStore(t)
	p, err := s.CreateProject(ctx, "Evals", "evals")
	require.NoError(t, err)
	other, err := s.CreateProject(ctx, "Evals other", "evals-other")
	require.NoError(t, err)
	mk := func(proj, key string) string {
		f, err := s.CreateFlag(ctx, domain.FeatureFlag{ProjectID: proj, FlagKey: key, Name: key, FlagType: "boolean",
			Variants: `{"on":true,"off":false}`, DefaultVariant: "off", Split: `{"on":50,"off":50}`, Status: "active"})
		require.NoError(t, err)
		return f.ID
	}
	ins := func(proj, flag, session, variant, at string) {
		_, err := s.DB().ExecContext(ctx,
			`INSERT INTO flag_evaluations (id, flag_id, project_id, variant, context_hash, session_id, created_at) VALUES (lower(hex(randomblob(8))), ?, ?, ?, 'h', ?, ?)`,
			flag, proj, variant, session, at)
		require.NoError(t, err)
	}
	ins(p.ID, mk(p.ID, "a"), "sess-1", "on", "2026-10-14 08:00:00")
	ins(p.ID, mk(p.ID, "b"), "sess-1", "off", "2026-10-14 09:00:00")
	ins(other.ID, mk(other.ID, "a"), "sess-1", "on", "2026-10-14 10:00:00") // same session id, other project

	got, err := s.FlagEvaluationsForSession(ctx, p.ID, "sess-1")
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "on", got[0].Variant)
	assert.Equal(t, "off", got[1].Variant)

	swapped, err := s.FlagEvaluationsForSession(ctx, "sess-1", p.ID)
	require.NoError(t, err)
	assert.Empty(t, swapped)
}
