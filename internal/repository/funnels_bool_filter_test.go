package repository_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/wiebe-xyz/funnelbarn/internal/domain"
)

// A JSON bool reads back from SQLite as 1 or 0, which matched no string filter
// value (#627).
func TestAnalyzeFunnelStepFilterOnBoolAndNumberProperties(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	p, err := s.CreateProject(ctx, "Bool", "bool-filter")
	require.NoError(t, err)
	at := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	for session, props := range map[string]map[string]any{
		"yes1":    {"pro": true, "seats": 5},
		"yes2":    {"pro": true, "seats": 1},
		"no":      {"pro": false, "seats": 0},
		"text":    {"pro": "true"},
		"missing": {},
	} {
		raw, err := json.Marshal(props)
		require.NoError(t, err)
		breakdownEvent(t, s, p.ID, session, "", "production", "signup", string(raw), at)
	}

	// What list_event_property_values shows has to be a value that matches.
	values, err := s.DistinctPropertyValues(ctx, p.ID, "signup", "pro", 10)
	require.NoError(t, err)
	require.Equal(t, []string{"0", "1", "true"}, values)

	for _, c := range []struct {
		property, value string
		want            int64
	}{
		{"pro", "1", 2},
		{"pro", "true", 3}, // both true bools and the string "true"
		{"pro", "0", 1},
		{"pro", "false", 1},
		{"pro", "yes", 0},
		{"seats", "5", 1},
		{"seats", "1", 1},
		{"seats", "true", 0},
		{"absent", "0", 0},
	} {
		f := domain.Funnel{ProjectID: p.ID, Steps: []domain.FunnelStep{{
			StepOrder: 1, EventName: "signup",
			Filters: []domain.FunnelFilter{{Property: c.property, Value: c.value}},
		}}}
		res, err := s.AnalyzeFunnel(ctx, f, at.Add(-time.Hour), at.Add(time.Hour), nil)
		require.NoError(t, err)
		require.Equal(t, c.want, res[0].Count, "%s=%q", c.property, c.value)
	}
}

// dark_mode is the one segment field stored as a boolean (#627).
func TestSegmentRuleOnDarkModeAcceptsBoolWords(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	p, err := s.CreateProject(ctx, "Dark", "dark-rule")
	require.NoError(t, err)
	at := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	for session, dark := range map[string]bool{"d1": true, "d2": true, "l1": false} {
		require.NoError(t, s.UpsertSession(ctx, domain.Session{ID: session, ProjectID: p.ID, FirstSeenAt: at, LastSeenAt: at}))
		require.NoError(t, s.UpsertSessionSignals(ctx, p.ID, session, domain.SessionSignals{DarkMode: &dark}))
		envEvent(t, s, p.ID, session, "", "production", "view", "Chrome", at)
	}
	f := domain.Funnel{ProjectID: p.ID, Steps: []domain.FunnelStep{{StepOrder: 1, EventName: "view"}}}

	for _, c := range []struct {
		operator, value string
		want            int64
	}{
		{"eq", "1", 2}, {"eq", "true", 2}, {"eq", "0", 1}, {"eq", "false", 1},
		{"neq", "true", 1}, {"neq", "false", 2},
	} {
		res, err := s.AnalyzeFunnel(ctx, f, at.Add(-time.Hour), at.Add(time.Hour), nil,
			domain.SegmentRule{Field: "dark_mode", Operator: c.operator, Value: c.value})
		require.NoError(t, err)
		require.Equal(t, c.want, res[0].Count, "%s %q", c.operator, c.value)
	}
}
