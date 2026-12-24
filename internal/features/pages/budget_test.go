package pages

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wiebe-xyz/funnelbarn/internal/domain"
	"github.com/wiebe-xyz/funnelbarn/internal/repository/repotest"
)

// A batch that has spent its time gives the write connection back and goes on
// from the same place, so a long catch-up never holds it for long.
func TestStepEndsAtItsBudgetAndGoesOnFromThere(t *testing.T) {
	store := repotest.Open(t)
	ctx := context.Background()
	p, err := store.CreateProject(ctx, "Site", "site")
	require.NoError(t, err)
	for i := range 3 {
		id := fmt.Sprintf("ev-%d", i)
		_, err := store.PersistEvent(ctx, domain.Event{
			ID: id, IngestID: id, ProjectID: p.ID, SessionID: "s1", Name: "page_view",
			URL: fmt.Sprintf("https://site.test/%d", i), OccurredAt: time.Date(2026, 3, 1, 10, 0, i, 0, time.UTC),
		}, domain.Session{ID: "s1", ProjectID: p.ID}, nil)
		require.NoError(t, err)
	}
	x := NewIndexer(store.DB(), 90)
	x.budget = 0 // spent at once: one event a batch

	for i, more := range []bool{true, true, false} {
		read, err := x.Step(ctx)
		require.NoError(t, err)
		assert.Equal(t, 1, read, "step %d", i)
		assert.Equal(t, more, x.behind, "step %d", i)
		var visits int
		require.NoError(t, store.DB().QueryRow(`SELECT COUNT(*) FROM page_visits`).Scan(&visits))
		assert.Equal(t, i+1, visits, "step %d", i)
	}
}
