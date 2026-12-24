package writewatch_test

import (
	"bytes"
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wiebe-xyz/funnelbarn/internal/repository/repotest"
	"github.com/wiebe-xyz/funnelbarn/internal/writewatch"
)

func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func TestCheckSaysNothingWhenTheConnectionIsFree(t *testing.T) {
	db := repotest.Open(t).DB()
	logs := captureLogs(t)

	writewatch.Check(context.Background(), db, nil) // never overdue

	assert.Empty(t, logs.String())
}

func TestCheckWarnsWhenTheProbeFails(t *testing.T) {
	db := repotest.Open(t).DB()
	require.NoError(t, db.Close())
	logs := captureLogs(t)

	writewatch.Check(context.Background(), db, nil)

	assert.Contains(t, logs.String(), "level=WARN")
	assert.Contains(t, logs.String(), "write connection probe failed")
}

func TestCheckReportsAHeldConnectionAndTheJobsThatRan(t *testing.T) {
	db := repotest.Open(t).DB()
	logs := captureLogs(t)
	tx, err := db.Begin() // the pool has one connection, and this keeps it
	require.NoError(t, err)
	done := writewatch.Job("page indexer")
	defer done()

	overdue := make(chan time.Time)
	checked := make(chan struct{})
	go func() {
		defer close(checked)
		writewatch.Check(context.Background(), db, overdue)
	}()
	overdue <- time.Now() // taken only while the probe still waits
	require.NoError(t, tx.Rollback())
	<-checked

	assert.Contains(t, logs.String(), "level=ERROR")
	assert.Contains(t, logs.String(), "the database write connection was not free")
	assert.Contains(t, logs.String(), `jobs="page indexer"`)
}
