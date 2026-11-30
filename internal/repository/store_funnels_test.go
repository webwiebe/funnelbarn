package repository_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wiebe-xyz/funnelbarn/internal/domain"
)

// --------------------------------------------------------------------------
// Funnels
// --------------------------------------------------------------------------

func TestStore_CreateFunnel_WithSteps(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-funnel")
	require.NoError(t, err)

	f, err := s.CreateFunnel(ctx, domain.Funnel{
		ProjectID:   p.ID,
		Name:        "Sign Up Funnel",
		Description: "Tracks sign-up flow",
		Steps: []domain.FunnelStep{
			{EventName: "page-view"},
			{EventName: "signup-started"},
			{EventName: "signup-completed"},
		},
	})
	require.NoError(t, err)
	assert.NotEmpty(t, f.ID)
	assert.Equal(t, "Sign Up Funnel", f.Name)
	assert.Equal(t, "Tracks sign-up flow", f.Description)
	require.Len(t, f.Steps, 3)
	assert.Equal(t, 1, f.Steps[0].StepOrder)
	assert.Equal(t, "page-view", f.Steps[0].EventName)
	assert.Equal(t, 2, f.Steps[1].StepOrder)
	assert.Equal(t, 3, f.Steps[2].StepOrder)
	assert.Equal(t, "signup-completed", f.Steps[2].EventName)
}

func TestStore_FunnelByID_NotFound(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	_, err := s.FunnelByID(ctx, "nonexistent-funnel-id")
	assert.ErrorIs(t, err, sql.ErrNoRows)
}

func TestStore_ListFunnels_IncludesSteps(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-listfunnel")
	require.NoError(t, err)

	_, err = s.CreateFunnel(ctx, domain.Funnel{
		ProjectID: p.ID,
		Name:      "Funnel With Steps",
		Steps: []domain.FunnelStep{
			{EventName: "step-a"},
			{EventName: "step-b"},
		},
	})
	require.NoError(t, err)

	funnels, err := s.ListFunnels(ctx, p.ID)
	require.NoError(t, err)
	require.Len(t, funnels, 1)
	assert.Len(t, funnels[0].Steps, 2)
	assert.Equal(t, "step-a", funnels[0].Steps[0].EventName)
}

func TestStore_UpdateFunnel(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-updatefunnel")
	require.NoError(t, err)

	f, err := s.CreateFunnel(ctx, domain.Funnel{
		ProjectID: p.ID,
		Name:      "Original",
		Steps:     []domain.FunnelStep{{EventName: "step-1"}},
	})
	require.NoError(t, err)

	updated, err := s.UpdateFunnel(ctx, domain.Funnel{
		ID:          f.ID,
		ProjectID:   p.ID,
		Name:        "Updated Name",
		Description: "New description",
		Steps: []domain.FunnelStep{
			{EventName: "new-step-1"},
			{EventName: "new-step-2"},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, "Updated Name", updated.Name)
	assert.Equal(t, "New description", updated.Description)
	require.Len(t, updated.Steps, 2)
	assert.Equal(t, "new-step-1", updated.Steps[0].EventName)
	assert.Equal(t, 1, updated.Steps[0].StepOrder)
	assert.Equal(t, 2, updated.Steps[1].StepOrder)
}

func TestStore_DeleteFunnel(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-delfunnel")
	require.NoError(t, err)

	f, err := s.CreateFunnel(ctx, domain.Funnel{
		ProjectID: p.ID,
		Name:      "To Delete",
		Steps:     []domain.FunnelStep{{EventName: "step-1"}},
	})
	require.NoError(t, err)

	err = s.DeleteFunnel(ctx, f.ID)
	require.NoError(t, err)

	_, err = s.FunnelByID(ctx, f.ID)
	assert.ErrorIs(t, err, sql.ErrNoRows)

	// The project's list is empty again, which is the empty-list path of
	// ListFunnels.
	funnels, err := s.ListFunnels(ctx, p.ID)
	require.NoError(t, err)
	assert.Empty(t, funnels)
}

func TestListFunnels(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-lf")
	require.NoError(t, err)

	_, err = s.CreateFunnel(ctx, domain.Funnel{
		ProjectID: p.ID,
		Name:      "Funnel A",
		Steps:     []domain.FunnelStep{{EventName: "step-1"}},
	})
	require.NoError(t, err)

	_, err = s.CreateFunnel(ctx, domain.Funnel{
		ProjectID: p.ID,
		Name:      "Funnel B",
		Steps:     []domain.FunnelStep{{EventName: "step-1"}},
	})
	require.NoError(t, err)

	funnels, err := s.ListFunnels(ctx, p.ID)
	require.NoError(t, err)
	require.Len(t, funnels, 2)
}

// 20 of 37 funnels in production reference event names their project has never
// sent. They can never report a conversion and present as legitimate
// zero-conversion funnels rather than as misconfiguration, so the read path
// names the steps that will never match.
func TestListFunnels_FlagsUnmatchedSteps(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Unmatched", "unmatched")
	require.NoError(t, err)

	now := time.Now().UTC().Truncate(time.Second)
	for _, name := range []string{"page_view", "purchase"} {
		require.NoError(t, s.InsertEvent(ctx, domain.Event{
			ID: randomHex(t), ProjectID: p.ID, SessionID: "s1", Name: name,
			IngestID: randomHex(t), OccurredAt: now,
		}))
	}

	// Fully wired.
	good, err := s.CreateFunnel(ctx, domain.Funnel{
		ProjectID: p.ID, Name: "Purchase",
		Steps: []domain.FunnelStep{{EventName: "page_view"}, {EventName: "purchase"}},
	})
	require.NoError(t, err)
	// A template funnel nobody wired up: neither name was ever sent, and
	// "your_goal" appears twice to check it is reported once.
	bad, err := s.CreateFunnel(ctx, domain.Funnel{
		ProjectID: p.ID, Name: "Registration",
		Steps: []domain.FunnelStep{
			{EventName: "sign_up"}, {EventName: "your_goal"}, {EventName: "your_goal"},
		},
	})
	require.NoError(t, err)
	// Half wired: stalls at the second step.
	partial, err := s.CreateFunnel(ctx, domain.Funnel{
		ProjectID: p.ID, Name: "Half",
		Steps: []domain.FunnelStep{{EventName: "page_view"}, {EventName: "form_submit"}},
	})
	require.NoError(t, err)

	funnels, err := s.ListFunnels(ctx, p.ID)
	require.NoError(t, err)
	require.Len(t, funnels, 3)

	byID := map[string][]string{}
	for _, f := range funnels {
		byID[f.ID] = f.UnmatchedSteps
	}
	assert.Empty(t, byID[good.ID], "a fully wired funnel must not be flagged")
	assert.Equal(t, []string{"sign_up", "your_goal"}, byID[bad.ID],
		"a repeated unmatched name should be reported once")
	assert.Equal(t, []string{"form_submit"}, byID[partial.ID])

	// FunnelByID reports the same thing, so the detail view agrees with the list.
	one, err := s.FunnelByID(ctx, bad.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"sign_up", "your_goal"}, one.UnmatchedSteps)
}

// Another project's events must not make a step look matched.
func TestListFunnels_UnmatchedStepsAreProjectScoped(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	pa, err := s.CreateProject(ctx, "Scope A", "unmatched-scope-a")
	require.NoError(t, err)
	pb, err := s.CreateProject(ctx, "Scope B", "unmatched-scope-b")
	require.NoError(t, err)

	now := time.Now().UTC().Truncate(time.Second)
	// Project A is live, but only ever sends "page_view".
	require.NoError(t, s.InsertEvent(ctx, domain.Event{
		ID: randomHex(t), ProjectID: pa.ID, SessionID: "s1", Name: "page_view",
		IngestID: randomHex(t), OccurredAt: now,
	}))
	// Only project B ever sends "purchase".
	require.NoError(t, s.InsertEvent(ctx, domain.Event{
		ID: randomHex(t), ProjectID: pb.ID, SessionID: "s1", Name: "purchase",
		IngestID: randomHex(t), OccurredAt: now,
	}))

	_, err = s.CreateFunnel(ctx, domain.Funnel{
		ProjectID: pa.ID, Name: "A's purchase funnel",
		Steps: []domain.FunnelStep{{EventName: "purchase"}},
	})
	require.NoError(t, err)

	funnels, err := s.ListFunnels(ctx, pa.ID)
	require.NoError(t, err)
	require.Len(t, funnels, 1)
	assert.Equal(t, []string{"purchase"}, funnels[0].UnmatchedSteps,
		"another project's events made the step look matched")
}

// A project that has sent nothing has no evidence either way, and flagging
// every step of every funnel on day one is noise, not a warning.
func TestListFunnels_NoEventsFlagsNothing(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Brand New", "brand-new")
	require.NoError(t, err)

	_, err = s.CreateFunnel(ctx, domain.Funnel{
		ProjectID: p.ID, Name: "Registration",
		Steps: []domain.FunnelStep{{EventName: "sign_up"}},
	})
	require.NoError(t, err)

	funnels, err := s.ListFunnels(ctx, p.ID)
	require.NoError(t, err)
	require.Len(t, funnels, 1)
	assert.Empty(t, funnels[0].UnmatchedSteps,
		"a project with no events yet should not have every funnel flagged")
}
