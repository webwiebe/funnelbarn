package pages

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wiebe-xyz/funnelbarn/internal/repository/repotest"
)

// The indexer shares the single write connection with ingest, so a lookup that
// reads a whole table per event would stall it.
func TestPerEventLookupsUseAnIndex(t *testing.T) {
	db := repotest.Open(t).DB()
	for name, q := range map[string]string{
		"earlier visit by user":      earlierByUser,
		"earlier session by address": earlierByAddress,
		"view by page view id":       viewByID,
		"view by session and page":   viewByPage,
		"view before in session":     visitBefore,
		"view after in session":      visitAfter,
		"follow-ups of a view":       followUpsOfView,
	} {
		args := make([]any, strings.Count(q, "?"))
		for i := range args {
			args[i] = "x"
		}
		rows, err := db.Query("EXPLAIN QUERY PLAN "+q, args...)
		require.NoError(t, err, name)
		var plan []string
		for rows.Next() {
			var id, parent, unused int
			var detail string
			require.NoError(t, rows.Scan(&id, &parent, &unused, &detail))
			plan = append(plan, detail)
		}
		require.NoError(t, rows.Err())
		require.NoError(t, rows.Close())
		joined := strings.Join(plan, "; ")
		assert.Contains(t, joined, "USING", name+": "+joined)
		for _, step := range plan {
			assert.False(t, strings.HasPrefix(step, "SCAN page_visits") || strings.HasPrefix(step, "SCAN sessions") ||
				strings.HasPrefix(step, "SCAN events"), name+": "+joined)
		}
		t.Log(name, "->", joined)
	}
}
