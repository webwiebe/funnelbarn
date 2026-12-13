package service

import (
	"context"

	"github.com/wiebe-xyz/funnelbarn/internal/domain"
)

// prepareFlag is the validation and defaulting that creating and updating a
// flag share: required fields, the "[]" default for targeting rules, rule
// validation, and the kind (see NormalizeFlagKind). Creating also requires the
// key, defaults the type, status and origin, and validates the rules as given;
// an update tolerates a stored rule set that was already invalid and is unchanged
// (see validateUpdatedRules).
func (svc *FlagService) prepareFlag(ctx context.Context, f domain.FeatureFlag, creating bool) (domain.FeatureFlag, error) {
	if err := requireFlagFields(f, creating); err != nil {
		return domain.FeatureFlag{}, err
	}
	if f.TargetingRules == "" {
		f.TargetingRules = "[]"
	}
	var rulesErr error
	if creating {
		rulesErr = validateFlagRules(f.TargetingRules, f.Variants)
	} else {
		rulesErr = svc.validateUpdatedRules(ctx, f)
	}
	if rulesErr != nil {
		return domain.FeatureFlag{}, &domain.ValidationError{Message: rulesErr.Error()}
	}
	kind, err := NormalizeFlagKind(f.Kind)
	if err != nil {
		return domain.FeatureFlag{}, &domain.ValidationError{Field: "flag_kind", Message: err.Error()}
	}
	f.Kind = kind
	if creating {
		f.Origin = "manual"
		if f.FlagType == "" {
			f.FlagType = "boolean"
		}
		if f.Status == "" {
			f.Status = "active"
		}
	}
	return f, nil
}

// requireFlagFields rejects a flag without the fields it cannot be saved
// without: the name always, and the key when creating.
func requireFlagFields(f domain.FeatureFlag, creating bool) error {
	if creating && f.FlagKey == "" {
		return &domain.ValidationError{Field: "flag_key", Message: "is required"}
	}
	if f.Name == "" {
		return &domain.ValidationError{Field: "name", Message: "is required"}
	}
	return nil
}
