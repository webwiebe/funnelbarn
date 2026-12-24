// Package openfeature is the FunnelBarn provider for the official OpenFeature
// Go SDK (github.com/open-feature/go-sdk).
//
// It sits on the FunnelBarn Go SDK: call funnelbarn.Init once, then register
// the provider.
//
//	funnelbarn.Init(funnelbarn.Options{APIKey: key, Endpoint: url, ProjectName: "my-app"})
//	_ = of.SetProvider(fbof.New())
//	client := of.NewClient("my-app")
//	on, _ := client.BooleanValue(ctx, "new-checkout", false,
//	    of.NewEvaluationContext("user-42", nil))
//
// Every evaluation is one call to FunnelBarn's evaluate endpoint, bounded by
// the provider's timeout (two seconds by default). A timeout, an outage, an
// unknown flag or a value of the wrong type gives the caller its own default
// plus an OpenFeature error code, so FunnelBarn being down never holds a
// request open past the timeout.
package openfeature

import (
	"context"
	"encoding/json"
	"math"
	"time"

	of "github.com/open-feature/go-sdk/openfeature"
	funnelbarn "github.com/webwiebe/funnelbarn/sdks/go"
)

// DefaultTimeout bounds one evaluation when WithTimeout is not given.
const DefaultTimeout = 2 * time.Second

// Provider evaluates OpenFeature flags through the FunnelBarn Go SDK.
type Provider struct {
	timeout time.Duration
}

// Option configures a Provider.
type Option func(*Provider)

// WithTimeout bounds one evaluation. A value of zero or less keeps
// DefaultTimeout.
func WithTimeout(d time.Duration) Option {
	return func(p *Provider) {
		if d > 0 {
			p.timeout = d
		}
	}
}

// New returns a provider. funnelbarn.Init must have been called; until then
// every evaluation answers the caller's default with a GENERAL error.
func New(opts ...Option) *Provider {
	p := &Provider{timeout: DefaultTimeout}
	for _, o := range opts {
		o(p)
	}
	return p
}

var _ of.FeatureProvider = (*Provider)(nil)

// Metadata names the provider.
func (p *Provider) Metadata() of.Metadata { return of.Metadata{Name: "FunnelBarn"} }

// Hooks returns no provider hooks.
func (p *Provider) Hooks() []of.Hook { return nil }

// resolve asks FunnelBarn for one flag. The targeting key and every other
// context attribute travel as the evaluation context; the server buckets on
// "targetingKey" and records the exposure once per evaluation.
func (p *Provider) resolve(ctx context.Context, flag string, def any, flat of.FlattenedContext) funnelbarn.EvalResult {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	return funnelbarn.Evaluate(ctx, flag, def, map[string]any(flat))
}

// BooleanEvaluation resolves a boolean flag.
func (p *Provider) BooleanEvaluation(ctx context.Context, flag string, def bool, flat of.FlattenedContext) of.BoolResolutionDetail {
	res := p.resolve(ctx, flag, def, flat)
	d := detail(res)
	if d.Reason == of.ErrorReason {
		return of.BoolResolutionDetail{Value: def, ProviderResolutionDetail: d}
	}
	v, ok := res.Value.(bool)
	if !ok {
		return of.BoolResolutionDetail{Value: def, ProviderResolutionDetail: mismatch(flag, "boolean", res)}
	}
	return of.BoolResolutionDetail{Value: v, ProviderResolutionDetail: d}
}

// StringEvaluation resolves a string flag.
func (p *Provider) StringEvaluation(ctx context.Context, flag string, def string, flat of.FlattenedContext) of.StringResolutionDetail {
	res := p.resolve(ctx, flag, def, flat)
	d := detail(res)
	if d.Reason == of.ErrorReason {
		return of.StringResolutionDetail{Value: def, ProviderResolutionDetail: d}
	}
	v, ok := res.Value.(string)
	if !ok {
		return of.StringResolutionDetail{Value: def, ProviderResolutionDetail: mismatch(flag, "string", res)}
	}
	return of.StringResolutionDetail{Value: v, ProviderResolutionDetail: d}
}

// FloatEvaluation resolves a number flag as a float64.
func (p *Provider) FloatEvaluation(ctx context.Context, flag string, def float64, flat of.FlattenedContext) of.FloatResolutionDetail {
	res := p.resolve(ctx, flag, def, flat)
	d := detail(res)
	if d.Reason == of.ErrorReason {
		return of.FloatResolutionDetail{Value: def, ProviderResolutionDetail: d}
	}
	v, ok := asFloat(res.Value)
	if !ok {
		return of.FloatResolutionDetail{Value: def, ProviderResolutionDetail: mismatch(flag, "number", res)}
	}
	return of.FloatResolutionDetail{Value: v, ProviderResolutionDetail: d}
}

// IntEvaluation resolves a number flag as an int64. A number with a fraction
// is a type mismatch: the caller asked for a whole number.
func (p *Provider) IntEvaluation(ctx context.Context, flag string, def int64, flat of.FlattenedContext) of.IntResolutionDetail {
	res := p.resolve(ctx, flag, def, flat)
	d := detail(res)
	if d.Reason == of.ErrorReason {
		return of.IntResolutionDetail{Value: def, ProviderResolutionDetail: d}
	}
	v, ok := asInt(res.Value)
	if !ok {
		return of.IntResolutionDetail{Value: def, ProviderResolutionDetail: mismatch(flag, "integer", res)}
	}
	return of.IntResolutionDetail{Value: v, ProviderResolutionDetail: d}
}

// ObjectEvaluation resolves a JSON object or array flag.
func (p *Provider) ObjectEvaluation(ctx context.Context, flag string, def any, flat of.FlattenedContext) of.InterfaceResolutionDetail {
	res := p.resolve(ctx, flag, def, flat)
	d := detail(res)
	if d.Reason == of.ErrorReason {
		return of.InterfaceResolutionDetail{Value: def, ProviderResolutionDetail: d}
	}
	switch res.Value.(type) {
	case map[string]any, []any:
		return of.InterfaceResolutionDetail{Value: res.Value, ProviderResolutionDetail: d}
	}
	return of.InterfaceResolutionDetail{Value: def, ProviderResolutionDetail: mismatch(flag, "object", res)}
}

// detail maps a FunnelBarn result to the resolution detail without looking at
// the value's type.
func detail(res funnelbarn.EvalResult) of.ProviderResolutionDetail {
	d := of.ProviderResolutionDetail{Variant: res.Variant, Reason: of.Reason(res.Reason)}
	if res.Cached {
		d.Reason = of.CachedReason
	}
	if res.Reason != "ERROR" {
		return d
	}
	d.Reason = of.ErrorReason
	d.Variant = ""
	switch res.ErrorCode {
	case "FLAG_NOT_FOUND":
		d.ResolutionError = of.NewFlagNotFoundResolutionError("flag " + res.FlagKey + " not found")
	case "":
		d.ResolutionError = of.NewGeneralResolutionError("funnelbarn: evaluation failed")
	default:
		d.ResolutionError = of.NewGeneralResolutionError("funnelbarn: " + res.ErrorCode)
	}
	return d
}

// mismatch is the detail for a resolved value that is not the type asked for.
func mismatch(flag, want string, res funnelbarn.EvalResult) of.ProviderResolutionDetail {
	return of.ProviderResolutionDetail{
		Reason:          of.ErrorReason,
		ResolutionError: of.NewTypeMismatchResolutionError("flag " + flag + " is not a " + want),
	}
}

func asFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

func asInt(v any) (int64, bool) {
	switch n := v.(type) {
	case int:
		return int64(n), true
	case int64:
		return n, true
	case json.Number:
		i, err := n.Int64()
		return i, err == nil
	case float64:
		// 2^63 is the first float64 above MaxInt64.
		if n != math.Trunc(n) || n >= 1<<63 || n < -(1<<63) {
			return 0, false
		}
		return int64(n), true
	}
	return 0, false
}
