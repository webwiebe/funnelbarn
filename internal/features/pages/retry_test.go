package pages_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The cursor moves in the transaction that writes the visits, so a step that
// fails reads the same events again.
func TestAFailedStepReadsTheSameEventsAgain(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	id := f.send(hit{session: "s1", url: "https://site.test/"})

	_, err := f.store.DB().Exec(`CREATE TRIGGER fail_cursor BEFORE INSERT ON page_cursor
		BEGIN SELECT RAISE(ABORT, 'forced'); END`)
	require.NoError(t, err)
	_, err = f.indexer.Step(ctx)
	require.ErrorContains(t, err, "save cursor")
	var visits int
	require.NoError(t, f.store.DB().QueryRow(`SELECT COUNT(*) FROM page_visits`).Scan(&visits))
	assert.Zero(t, visits, "the failed step left nothing behind")

	_, err = f.store.DB().Exec(`DROP TRIGGER fail_cursor`)
	require.NoError(t, err)
	f.index()
	var page string
	f.visit(id, "page", &page)
	assert.Equal(t, "site.test/", page)
}
