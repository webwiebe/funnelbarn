package service_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wiebe-xyz/funnelbarn/internal/domain"
	"github.com/wiebe-xyz/funnelbarn/internal/repository/mock"
	"github.com/wiebe-xyz/funnelbarn/internal/service"
)

// flagSpy records the flag the service hands to the store.
type flagSpy struct {
	*mock.Store
	saved domain.FeatureFlag
}

func (s *flagSpy) CreateFlag(_ context.Context, f domain.FeatureFlag) (domain.FeatureFlag, error) {
	s.saved = f
	return f, nil
}

func (s *flagSpy) UpdateFlag(_ context.Context, f domain.FeatureFlag) (domain.FeatureFlag, error) {
	s.saved = f
	return f, nil
}

func TestCreateFlagFillsDefaultsAndUpdateDoesNot(t *testing.T) {
	ctx := context.Background()
	spy := &flagSpy{Store: mock.New()}
	svc := service.NewFlagService(spy)
	in := domain.FeatureFlag{ProjectID: "p1", FlagKey: "k", Name: "K", Variants: `{"on":true,"off":false}`}

	_, err := svc.CreateFlag(ctx, in)
	require.NoError(t, err)
	assert.Equal(t, "boolean", spy.saved.FlagType)
	assert.Equal(t, "active", spy.saved.Status)
	assert.Equal(t, "manual", spy.saved.Origin)
	assert.Equal(t, "[]", spy.saved.TargetingRules)
	assert.Equal(t, domain.FlagKindExperiment, spy.saved.Kind)

	_, err = svc.UpdateFlag(ctx, in)
	require.NoError(t, err)
	assert.Empty(t, spy.saved.FlagType, "an update keeps the type the caller merged")
	assert.Empty(t, spy.saved.Status)
	assert.Empty(t, spy.saved.Origin)
	assert.Equal(t, "[]", spy.saved.TargetingRules)
	assert.Equal(t, domain.FlagKindExperiment, spy.saved.Kind)
}

func TestFlagWritesRequireTheNameAndCreateRequiresTheKey(t *testing.T) {
	ctx := context.Background()
	svc := service.NewFlagService(&flagSpy{Store: mock.New()})

	var ve *domain.ValidationError
	_, err := svc.CreateFlag(ctx, domain.FeatureFlag{Name: "K"})
	require.ErrorAs(t, err, &ve)
	assert.Equal(t, "flag_key", ve.Field)

	_, err = svc.CreateFlag(ctx, domain.FeatureFlag{FlagKey: "k"})
	require.ErrorAs(t, err, &ve)
	assert.Equal(t, "name", ve.Field)

	_, err = svc.UpdateFlag(ctx, domain.FeatureFlag{FlagKey: "k"})
	require.ErrorAs(t, err, &ve)
	assert.Equal(t, "name", ve.Field)

	_, err = svc.UpdateFlag(ctx, domain.FeatureFlag{Name: "K"})
	require.NoError(t, err, "an update does not need the key")
}

func TestFlagWritesWrapAnInvalidKindInAValidationError(t *testing.T) {
	ctx := context.Background()
	svc := service.NewFlagService(&flagSpy{Store: mock.New()})
	var ve *domain.ValidationError

	_, err := svc.CreateFlag(ctx, domain.FeatureFlag{FlagKey: "k", Name: "K", Kind: "bogus"})
	require.ErrorAs(t, err, &ve)
	assert.Equal(t, "flag_kind", ve.Field)

	_, err = svc.UpdateFlag(ctx, domain.FeatureFlag{Name: "K", Kind: "bogus"})
	require.ErrorAs(t, err, &ve)
	assert.Equal(t, "flag_kind", ve.Field)
}
