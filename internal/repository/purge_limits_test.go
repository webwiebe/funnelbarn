package repository

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wiebe-xyz/funnelbarn/internal/domain"
)

// evaluationStore returns a store holding one evaluation per time, stored in
// the order given.
func evaluationStore(t *testing.T, times ...time.Time) *Store {
	t.Helper()
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "purge.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })

	p, err := s.CreateProject(ctx, "p", "p")
	require.NoError(t, err)
	f, err := s.CreateFlag(ctx, domain.FeatureFlag{
		ProjectID: p.ID, FlagKey: "k", Name: "k", FlagType: "boolean",
		Variants: `{"on":true,"off":false}`, DefaultVariant: "off",
		Split: `{"on":50,"off":50}`, Status: "active",
	})
	require.NoError(t, err)
	for i, at := range times {
		_, err := s.db.ExecContext(ctx,
			`INSERT INTO flag_evaluations (id, flag_id, project_id, variant, context_hash, created_at) VALUES (?, ?, ?, 'on', ?, ?)`,
			fmt.Sprintf("e%02d", i), f.ID, p.ID, fmt.Sprintf("h%02d", i), at)
		require.NoError(t, err)
	}
	return s
}

func captureSlog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func evaluationIDs(t *testing.T, s *Store) string {
	t.Helper()
	var ids string
	require.NoError(t, s.db.QueryRowContext(context.Background(),
		`SELECT COALESCE(group_concat(id, ' '), '') FROM (SELECT id FROM flag_evaluations ORDER BY rowid)`).Scan(&ids))
	return ids
}

var (
	cutoff = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	before = cutoff.Add(-time.Hour)
	after  = cutoff.Add(time.Hour)
	quick  = purgeLimits{batch: 2, minBatch: 1, budget: time.Minute, timeout: time.Minute}
)

func TestEvaluationPurgeReadsTheOldestRowsOnly(t *testing.T) {
	s := evaluationStore(t, before, before, before, after, after, before)

	n, err := s.purge(context.Background(), oldEvaluations, cutoff, quick)

	require.NoError(t, err)
	assert.EqualValues(t, 3, n)
	// e05 is old but stored after newer rows, which a real clock does not do.
	// The purge stops at the first batch without an old row and leaves it.
	assert.Equal(t, "e03 e04 e05", evaluationIDs(t, s))
}

func TestPurgeShrinksASlowStatement(t *testing.T) {
	s := evaluationStore(t, before, before, before, after)
	logs := captureSlog(t)

	n, err := s.purge(context.Background(), oldEvaluations, cutoff,
		purgeLimits{batch: 2, minBatch: 1, timeout: time.Minute}) // any statement is over budget

	require.NoError(t, err)
	assert.EqualValues(t, 3, n)
	assert.Contains(t, logs.String(), `msg="retention purge" table=flag_evaluations rows=3`)
}

func TestPurgeGivesUpWhenTheSmallestStatementIsCutOff(t *testing.T) {
	s := evaluationStore(t, before, before)

	n, err := s.purge(context.Background(), oldEvaluations, cutoff,
		purgeLimits{batch: 4, minBatch: 1, timeout: time.Nanosecond})

	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Contains(t, err.Error(), "purge flag_evaluations in batches of 1")
	assert.Zero(t, n)
	assert.Equal(t, "e00 e01", evaluationIDs(t, s))
}

// The plan of the evaluation purge must walk the table in rowid order. A plan
// that uses an index on the table has to read all of it to find the old rows.
func TestEvaluationPurgePlanUsesNoIndex(t *testing.T) {
	s := evaluationStore(t)
	rows, err := s.db.QueryContext(context.Background(), `EXPLAIN QUERY PLAN `+oldEvaluations.query, 500, cutoff)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		require.NoError(t, rows.Scan(&id, &parent, &unused, &detail))
		plan = append(plan, detail)
	}
	require.NoError(t, rows.Err())
	assert.NotContains(t, strings.Join(plan, "; "), "INDEX idx_flag_evals")
}

// A statement that runs past the limit is interrupted and rolled back, and the
// write connection is usable afterwards.
func TestPurgeStatementIsCutOffWhileItRuns(t *testing.T) {
	s := evaluationStore(t, before)
	const slow = `DELETE FROM flag_evaluations WHERE (
		WITH RECURSIVE c(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM c WHERE i < 3000000)
		SELECT COUNT(*) FROM c) > 0`

	_, took, err := s.purgeBatch(context.Background(), slow, nil, 20*time.Millisecond)

	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.GreaterOrEqual(t, took, 20*time.Millisecond, "the statement was running when it was cut off")
	assert.Equal(t, "e00", evaluationIDs(t, s))
}
