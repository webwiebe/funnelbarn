package agents

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wiebe-xyz/funnelbarn/internal/repository/repotest"
)

// The agent reports must read their events from the covering index alone. A
// name added to agentEventNames without a matching migration, or a table
// rebuild that drops the index, sends the read back to one table lookup per
// project event, which took 14 s on a cold cache (#630).
func TestAgentEventsQuery_ReadsOnlyTheCoveringIndex(t *testing.T) {
	s := repotest.Open(t)
	q, err := agentEventsQuery(agentEventNames)
	require.NoError(t, err)

	rows, err := s.ReadDB().QueryContext(context.Background(), "EXPLAIN QUERY PLAN "+q, "p", time.Now(), time.Now())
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

	assert.Contains(t, strings.Join(plan, "\n"), "USING COVERING INDEX idx_events_agent_report")
}

func TestAgentEventsQuery_RefusesANameThatIsNotAnEventName(t *testing.T) {
	_, err := agentEventsQuery([]string{"pr_merged", "x') OR 1=1 --"})
	assert.Error(t, err)
}
