package repository_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/wiebe-xyz/funnelbarn/internal/repository"
	"github.com/wiebe-xyz/funnelbarn/internal/repository/repotest"
)

func newTestStore(t *testing.T) *repository.Store {
	t.Helper()
	s, err := repository.Open(repotest.Path(t, "test.db"))
	require.NoError(t, err)
	t.Cleanup(func() { s.Close() })
	return s
}
