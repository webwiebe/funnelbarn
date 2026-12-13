package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wiebe-xyz/funnelbarn/internal/domain"
	"github.com/wiebe-xyz/funnelbarn/internal/repository"
	"github.com/wiebe-xyz/funnelbarn/internal/service"
)

// limitSpy records the limit the service hands to the store, which fixes it.
type limitSpy struct {
	*repository.Store
	stepLimit, pageLimit int
}

func (s *limitSpy) SessionsAtStep(_ context.Context, _ domain.Funnel, _ int, _, _ time.Time, limit int, _ ...domain.SegmentRule) ([]string, error) {
	s.stepLimit = limit
	return []string{"s1"}, nil
}

func (s *limitSpy) SessionsForPage(_ context.Context, _, _ string, _, _ time.Time, limit int) ([]string, error) {
	s.pageLimit = limit
	return []string{"s2"}, nil
}

// Both session filters take the project first and cap their answer at the same
// limit. A funnel of another project is refused, and the swapped call is too.
func TestRecordingService_SessionFiltersTakeProjectFirstAndShareOneLimit(t *testing.T) {
	ctx := context.Background()
	spy := &limitSpy{Store: newTestStore(t)}
	projSvc := service.NewProjectService(spy)
	p, err := projSvc.CreateProject(ctx, "Sessions", "sessions")
	require.NoError(t, err)
	other, err := projSvc.CreateProject(ctx, "Sessions other", "sessions-other")
	require.NoError(t, err)
	f, err := service.NewFunnelService(spy).CreateFunnel(ctx, domain.Funnel{
		ProjectID: p.ID, Name: "Checkout",
		Steps: []domain.FunnelStep{{EventName: "cart_view"}, {EventName: "checkout"}},
	})
	require.NoError(t, err)
	svc := service.NewRecordingService(spy, spy, spy, newMemStorage())
	from, to := time.Now().Add(-time.Hour), time.Now()

	got, err := svc.SessionsAtStep(ctx, p.ID, f.ID, 1, from, to, "")
	require.NoError(t, err)
	assert.Equal(t, []string{"s1"}, got)

	_, err = svc.SessionsAtStep(ctx, other.ID, f.ID, 1, from, to, "")
	assert.Error(t, err, "a funnel of another project is refused")
	_, err = svc.SessionsAtStep(ctx, f.ID, p.ID, 1, from, to, "")
	assert.Error(t, err, "a swapped call is refused")

	got, err = svc.SessionsForPage(ctx, p.ID, "/pricing", from, to)
	require.NoError(t, err)
	assert.Equal(t, []string{"s2"}, got)
	assert.Equal(t, spy.stepLimit, spy.pageLimit)
	assert.Equal(t, 100, spy.pageLimit)
}
