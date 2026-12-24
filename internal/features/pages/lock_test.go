package pages_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wiebe-xyz/funnelbarn/internal/features/pages"
	"github.com/wiebe-xyz/funnelbarn/internal/repository"
	"github.com/wiebe-xyz/funnelbarn/internal/repository/repotest"
)

// Litestream writes to the same file from its own connection. A step that
// meets such a write waits for it and then indexes.
func TestStepWaitsForAnotherWriter(t *testing.T) {
	ctx := context.Background()
	path := repotest.Path(t, "pages.db")
	store, err := repository.Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	p, err := store.CreateProject(ctx, "Site", "site")
	require.NoError(t, err)
	f := &fixture{t: t, store: store, project: p.ID, indexer: pages.NewIndexer(store.DB(), 90)}
	f.send(hit{session: "s1", url: "https://site.test/"})

	other, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(10000)")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, other.Close()) })
	conn, err := other.Conn(ctx)
	require.NoError(t, err)
	defer func() { require.NoError(t, conn.Close()) }()
	for _, q := range []string{"BEGIN IMMEDIATE", "UPDATE projects SET name = 'Renamed'"} {
		_, err = conn.ExecContext(ctx, q)
		require.NoError(t, err, q)
	}

	done := make(chan error, 1)
	var read int
	go func() {
		var err error
		read, err = f.indexer.Step(ctx)
		done <- err
	}()
	// The pause gives a step that reads before it locks the time to take its
	// snapshot and fail. A step that locks first passes however long it takes.
	time.Sleep(200 * time.Millisecond)
	_, err = conn.ExecContext(ctx, "COMMIT")
	require.NoError(t, err)

	require.NoError(t, <-done)
	assert.Equal(t, 1, read)
}
