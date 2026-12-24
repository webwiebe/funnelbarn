package repotest_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/wiebe-xyz/funnelbarn/internal/repository"
	"github.com/wiebe-xyz/funnelbarn/internal/repository/repotest"
)

// A copy carries every migration, the same as a freshly migrated database.
func TestOpenIsFullyMigrated(t *testing.T) {
	want, err := repository.EmbeddedSchemaVersion()
	require.NoError(t, err)
	got, err := repotest.Open(t).SchemaVersion(context.Background())
	require.NoError(t, err)
	require.Equal(t, want, got)
}

// Each test gets its own copy: a write in one store is absent from the next.
func TestCopiesAreIndependent(t *testing.T) {
	ctx := context.Background()
	first := repotest.Open(t)
	_, err := first.CreateProject(ctx, "One", "one")
	require.NoError(t, err)

	second := repotest.Open(t)
	projects, err := second.ListProjects(ctx)
	require.NoError(t, err)
	require.Empty(t, projects)
}

// A query that is still running when the test ends keeps its connection, and so
// its files, until it returns. Close waits for that.
func TestCloseWaitsForAConnectionInUse(t *testing.T) {
	s, err := repository.Open(repotest.Path(t, "test.db"))
	require.NoError(t, err)
	conn, err := s.ReadDB().Conn(context.Background())
	require.NoError(t, err)

	closed := make(chan struct{})
	go func() {
		defer close(closed)
		repotest.Close(t, s)
	}()
	select {
	case <-closed:
		t.Fatal("Close returned while a connection was in use")
	case <-time.After(100 * time.Millisecond):
	}
	require.NoError(t, conn.Close())
	<-closed
	require.Zero(t, s.ReadDB().Stats().OpenConnections)
}

type errorRecorder struct {
	testing.TB
	messages []string
}

func (r *errorRecorder) Errorf(format string, args ...any) {
	r.messages = append(r.messages, fmt.Sprintf(format, args...))
}

func TestCloseFailsTheTestWhenAConnectionStaysInUse(t *testing.T) {
	s, err := repository.Open(repotest.Path(t, "test.db"))
	require.NoError(t, err)
	conn, err := s.ReadDB().Conn(context.Background())
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })

	rec := &errorRecorder{TB: t}
	repotest.CloseWithin(rec, s, 10*time.Millisecond)

	require.Equal(t, []string{"repotest: a connection is still open 10ms after Close"}, rec.messages)
}
