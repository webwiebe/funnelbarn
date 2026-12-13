package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"

	"github.com/wiebe-xyz/funnelbarn/internal/command"
	"github.com/wiebe-xyz/funnelbarn/internal/domain"
	"github.com/wiebe-xyz/funnelbarn/internal/ports"
	"github.com/wiebe-xyz/funnelbarn/internal/tracing"
)

// FlagEvalResult follows the OpenFeature resolution details structure.
type FlagEvalResult struct {
	Value        any            `json:"value"`
	Variant      string         `json:"variant"`
	Reason       string         `json:"reason"`
	FlagKey      string         `json:"flag_key"`
	ErrorCode    string         `json:"error_code,omitempty"`
	FlagMetadata map[string]any `json:"flag_metadata,omitempty"`
	// CacheMaxAgeSeconds is how long the caller may reuse this result without
	// re-evaluating. It is the one sanctioned polling interval, so every
	// consumer doesn't invent its own. Zero means "do not cache": an experiment
	// resolves per targeting key and each read is a data point, so caching one
	// would both mis-bucket and silently drop the analytics.
	CacheMaxAgeSeconds int `json:"cache_max_age_seconds"`
}

// DefaultConfigCacheTTL is how long a config flag's value may be cached by
// default. Long enough that a fleet polling a value costs the database almost
// nothing; short enough that widening a cap from the dashboard takes effect
// while you are still looking at the page.
const DefaultConfigCacheTTL = 60 * time.Second

type FlagService struct {
	store          ports.FlagRepo
	configCacheTTL time.Duration

	// touchedMu guards the last_evaluated_at write throttle.
	touchedMu sync.Mutex
	touchedAt map[string]time.Time

	missingVariants missingVariantReports // flag_targeting.go

	// usageMu guards usageCache, the per-project Usage report (flag_usage.go).
	usageMu    sync.Mutex
	usageCache map[string]flagUsageCacheEntry

	// commands, when set, takes every write the evaluate path used to make
	// synchronously (see flags_async.go). Nil keeps the synchronous behaviour.
	commands command.Bus
	// background, when set, takes the evaluation row and the last_evaluated_at
	// touch instead of commands, so the request does not wait on their publish.
	background command.Bus
	snapshot   *FlagSnapshot // answers evaluate's flag read from memory (flags_snapshot.go)
}

func NewFlagService(store ports.FlagRepo) *FlagService {
	return &FlagService{
		store:          store,
		configCacheTTL: DefaultConfigCacheTTL,
		touchedAt:      make(map[string]time.Time),
	}
}

// WithConfigCacheTTL overrides the cache hint returned for config flags.
// A non-positive ttl restores the default.
func (svc *FlagService) WithConfigCacheTTL(ttl time.Duration) *FlagService {
	if ttl <= 0 {
		ttl = DefaultConfigCacheTTL
	}
	svc.configCacheTTL = ttl
	return svc
}

// cacheHintSeconds is the max-age advertised for a resolved flag.
func (svc *FlagService) cacheHintSeconds(flag domain.FeatureFlag) int {
	if flag.Kind != domain.FlagKindConfig {
		return 0
	}
	ttl := svc.configCacheTTL
	if ttl <= 0 {
		ttl = DefaultConfigCacheTTL
	}
	return int(ttl.Seconds())
}

// NormalizeFlagKind defaults an unset kind to "experiment" (what every flag
// was before the column existed) and rejects anything else, so a typo can't
// create a flag whose evaluation semantics nobody can predict.
func NormalizeFlagKind(kind string) (string, error) {
	switch kind {
	case "":
		return domain.FlagKindExperiment, nil
	case domain.FlagKindExperiment, domain.FlagKindConfig:
		return kind, nil
	default:
		return "", fmt.Errorf("flag_kind must be %q or %q", domain.FlagKindExperiment, domain.FlagKindConfig)
	}
}

// CreateFlag validates and creates a manually-authored flag: flag_key and
// name are required, flag_type defaults to "boolean", targeting_rules to
// "[]", and the kind is normalized (see NormalizeFlagKind). Origin is always
// "manual": this is the dashboard, API and MCP creation path. Auto-registered flags
// go through EnsureAutoFlag (via EvaluateOrRegisterFlag) instead and never
// reach here, so they keep working unchanged.
func (svc *FlagService) CreateFlag(ctx context.Context, f domain.FeatureFlag) (domain.FeatureFlag, error) {
	if f.FlagKey == "" {
		return domain.FeatureFlag{}, &domain.ValidationError{Field: "flag_key", Message: "is required"}
	}
	if f.Name == "" {
		return domain.FeatureFlag{}, &domain.ValidationError{Field: "name", Message: "is required"}
	}
	if f.FlagType == "" {
		f.FlagType = "boolean"
	}
	if f.TargetingRules == "" {
		f.TargetingRules = "[]"
	}
	if err := validateFlagRules(f.TargetingRules, f.Variants); err != nil {
		return domain.FeatureFlag{}, &domain.ValidationError{Message: err.Error()}
	}
	kind, err := NormalizeFlagKind(f.Kind)
	if err != nil {
		return domain.FeatureFlag{}, &domain.ValidationError{Field: "flag_kind", Message: err.Error()}
	}
	f.Kind = kind
	if f.Status == "" {
		f.Status = "active"
	}
	f.Origin = "manual"
	return svc.store.CreateFlag(ctx, f)
}

func (svc *FlagService) GetFlag(ctx context.Context, id string) (domain.FeatureFlag, error) {
	f, err := svc.store.FlagByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.FeatureFlag{}, fmt.Errorf("%w: flag %s", domain.ErrNotFound, id)
		}
		return domain.FeatureFlag{}, err
	}
	return f, nil
}

func (svc *FlagService) GetFlagByKey(ctx context.Context, projectID, flagKey string) (domain.FeatureFlag, error) {
	f, err := svc.store.FlagByKey(ctx, projectID, flagKey)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.FeatureFlag{}, fmt.Errorf("%w: flag %s", domain.ErrNotFound, flagKey)
		}
		return domain.FeatureFlag{}, err
	}
	return f, nil
}

func (svc *FlagService) ListFlags(ctx context.Context, projectID string) ([]domain.FeatureFlag, error) {
	return svc.store.ListFlags(ctx, projectID)
}

// UpdateFlag validates and saves an update to an existing flag: targeting
// rules must be well-formed and the kind is normalized (see
// NormalizeFlagKind). The caller merges a partial update (see internal/api's
// handleUpdateFlag), because only the caller knows which fields the request
// actually included.
func (svc *FlagService) UpdateFlag(ctx context.Context, f domain.FeatureFlag) (domain.FeatureFlag, error) {
	if f.Name == "" {
		return domain.FeatureFlag{}, &domain.ValidationError{Field: "name", Message: "is required"}
	}
	if f.TargetingRules == "" {
		f.TargetingRules = "[]"
	}
	if err := svc.validateUpdatedRules(ctx, f); err != nil {
		return domain.FeatureFlag{}, &domain.ValidationError{Message: err.Error()}
	}
	kind, err := NormalizeFlagKind(f.Kind)
	if err != nil {
		return domain.FeatureFlag{}, &domain.ValidationError{Field: "flag_kind", Message: err.Error()}
	}
	f.Kind = kind
	return svc.store.UpdateFlag(ctx, f)
}

func (svc *FlagService) DeleteFlag(ctx context.Context, id string) error {
	return svc.store.DeleteFlag(ctx, id)
}

func (svc *FlagService) EvaluateFlag(ctx context.Context, projectID, flagKey string, evalContext map[string]any) (FlagEvalResult, error) {
	return svc.evaluateFlag(ctx, projectID, flagKey, evalContext, true)
}

// PreviewFlag evaluates a flag exactly like EvaluateFlag but writes no
// evaluation row, so a dry run from an assistant never shows up in the flag's
// exposure counts or A/B analysis.
func (svc *FlagService) PreviewFlag(ctx context.Context, projectID, flagKey string, evalContext map[string]any) (FlagEvalResult, error) {
	return svc.evaluateFlag(ctx, projectID, flagKey, evalContext, false)
}

func (svc *FlagService) evaluateFlag(ctx context.Context, projectID, flagKey string, evalContext map[string]any, record bool) (FlagEvalResult, error) {
	ctx, span := tracing.StartSpan(ctx, "flags.evaluate",
		attribute.String("flag.key", flagKey),
		attribute.String("project.id", projectID),
	)
	defer span.End()

	flag, err := svc.flagForEvaluate(ctx, projectID, flagKey)
	if err != nil {
		// A missing flag is an expected, well-defined outcome — the caller gets
		// its own default (FLAG_NOT_FOUND), and auto-registration is built on
		// exactly this path. Recording it as a span error made every evaluation
		// of an unregistered flag look like a fault in SpanBarn.
		if errors.Is(err, sql.ErrNoRows) {
			span.SetAttributes(attribute.String("flag.reason", "FLAG_NOT_FOUND"))
			return FlagEvalResult{}, fmt.Errorf("%w: %w", domain.ErrFlagNotFound, err)
		}
		// Any other failure (a database error) is a fault, not a missing flag.
		tracing.RecordError(span, err)
		return FlagEvalResult{}, fmt.Errorf("read flag %s: %w", flagKey, err)
	}

	targetingKey := evalTargetingKey(evalContext)
	out := svc.resolveFlag(flag, evalContext, targetingKey)
	if out.reason != "DISABLED" {
		span.SetAttributes(attribute.String("flag.kind", flag.Kind), attribute.Bool("flag.preview", !record))
	}
	if out.missing != nil {
		return svc.ruleVariantMissing(ctx, span, flag, out.rule, out.missing), nil
	}

	span.SetAttributes(attribute.String("flag.reason", out.reason))
	if out.reason != "DISABLED" {
		span.SetAttributes(attribute.String("flag.variant", out.variant))
	}
	result := FlagEvalResult{
		Value:              out.value,
		Variant:            out.variant,
		Reason:             out.reason,
		FlagKey:            flag.FlagKey,
		CacheMaxAgeSeconds: svc.cacheHintSeconds(flag),
	}
	if out.reason == "TARGETING_MATCH" {
		span.SetAttributes(attribute.String("flag.rule_name", out.rule))
		result.FlagMetadata = map[string]any{"evaluated_rule_name": out.rule}
	}
	if record && out.recordPath != "" {
		svc.recordEvaluation(ctx, flag, out.variant, targetingKey, contextString(evalContext, "session_id"), contextKeyNames(evalContext), out.recordPath)
	}
	return result, nil
}

// flagOutcome is how one flag resolved for one context: what to serve and why.
// resolveFlag builds it, and evaluateFlag turns it into the result, the span
// attributes and the analytics row, so each of those happens once.
type flagOutcome struct {
	variant string
	value   any
	reason  string // DISABLED, TARGETING_MATCH, STATIC or SPLIT
	rule    string // the matched rule, for TARGETING_MATCH and for missing
	// missing is set when the matched rule names a variant the flag lacks.
	missing error
	// recordPath names the analytics row ("targeting" or "split"); empty
	// writes none.
	recordPath string
}

// resolveFlag decides the variant for a flag and a context without side effects.
func (svc *FlagService) resolveFlag(flag domain.FeatureFlag, evalContext map[string]any, targetingKey string) flagOutcome {
	if flag.Status != "active" {
		val, _ := variantValue(flag.Variants, flag.DefaultVariant)
		return flagOutcome{variant: flag.DefaultVariant, value: val, reason: "DISABLED"}
	}

	if variant, ruleName, matched := evaluateTargetingRules(flag.TargetingRules, evalContext); matched {
		val, err := variantValue(flag.Variants, variant)
		if err != nil {
			return flagOutcome{reason: "ERROR", rule: ruleName, missing: err}
		}
		out := flagOutcome{variant: variant, value: val, reason: "TARGETING_MATCH", rule: ruleName}
		if flag.Kind != domain.FlagKindConfig {
			out.recordPath = "targeting"
		}
		return out
	}

	// A config flag holds one value for everyone. Bucketing it by targeting key
	// would let separate pods read different values for the same setting, which
	// is exactly the failure the kind exists to prevent. It is also a singleton
	// value polled by a server: no user, no bucket, no conversion. Recording a
	// row per read would write thousands a day for a value that changes twice,
	// and would drown the flag's own analytics in machine reads.
	if flag.Kind == domain.FlagKindConfig {
		val, _ := variantValue(flag.Variants, flag.DefaultVariant)
		return flagOutcome{variant: flag.DefaultVariant, value: val, reason: "STATIC"}
	}

	variant := resolveVariant(flag.Split, flag.FlagKey, targetingKey, flag.DefaultVariant)
	val, _ := variantValue(flag.Variants, variant)
	return flagOutcome{variant: variant, value: val, reason: "SPLIT", recordPath: "split"}
}

// evalTargetingKey is the key a split buckets on: the OpenFeature targetingKey,
// then targeting_key, then the session id.
func evalTargetingKey(evalContext map[string]any) string {
	for _, k := range []string{"targetingKey", "targeting_key", "session_id"} {
		if v := contextString(evalContext, k); v != "" {
			return v
		}
	}
	return ""
}

// recordEvaluation writes the analytics row for one evaluation. It is
// best-effort: the evaluation already happened and only the row is lost, so a
// storage failure is logged at Warn and the caller still gets its value. With a
// dispatcher the row is queued and the request does not touch the write pool.
func (svc *FlagService) recordEvaluation(ctx context.Context, flag domain.FeatureFlag, variant, targetingKey, sessionID string, ctxKeys []string, path string) {
	eval := domain.FlagEvaluation{
		FlagID:      flag.ID,
		ProjectID:   flag.ProjectID,
		Variant:     variant,
		ContextHash: hashContext(targetingKey),
		SessionID:   sessionID,
		ContextKeys: ctxKeys,
	}
	if svc.commands != nil {
		svc.submitBookkeeping(ctx, command.RecordEvaluation{Eval: eval})
		return
	}
	if err := svc.store.RecordEvaluation(ctx, eval); err != nil {
		slog.WarnContext(ctx, "flag: record evaluation ("+path+")",
			"err", err, "handled", true,
			"flag_id", flag.ID, "project_id", flag.ProjectID)
	}
}

// flagKeyRe bounds auto-registration to sane keys so a spam caller can't create
// rows with arbitrary/oversized garbage keys.
var flagKeyRe = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,64}$`)

func validFlagKey(key string) bool { return flagKeyRe.MatchString(key) }

// buildAutoFlag describes an inert, auto-created flag: a single "default" variant
// holding the caller's default value, status "inactive" so evaluation returns that
// default (reason DISABLED) until a human configures it.
func buildAutoFlag(projectID, flagKey string, defaultValue any, kind string) domain.FeatureFlag {
	if kind != domain.FlagKindConfig {
		kind = domain.FlagKindExperiment
	}
	variants := map[string]any{"default": defaultValue}
	vb, err := json.Marshal(variants)
	if err != nil {
		vb = []byte(`{"default":null}`)
	}
	return domain.FeatureFlag{
		ProjectID:      projectID,
		FlagKey:        flagKey,
		Name:           flagKey,
		FlagType:       InferFlagType(defaultValue),
		Variants:       string(vb),
		DefaultVariant: "default",
		Split:          "{}",
		TargetingRules: "[]",
		Status:         "inactive",
		Origin:         "auto",
		Kind:           kind,
	}
}

// EvaluateOrRegisterFlag evaluates a flag and, when it doesn't exist yet,
// auto-registers an inert flag carrying the caller's default so it surfaces in
// the dashboard ready to configure. The caller always gets its default back in
// that case (reason DISABLED), so SDK behaviour is unchanged.
//
// maxAuto caps auto-created flags per project (0 disables auto-registration).
// Invalid keys, a missing project, or hitting the cap fall back to the original
// not-found behaviour (the cap case via domain.ErrAutoRegisterLimit).
// kind is the caller's declared flag kind, honoured only when the flag is
// auto-created here; an existing flag keeps whatever the dashboard says.
func (svc *FlagService) EvaluateOrRegisterFlag(ctx context.Context, projectID, flagKey string, evalContext map[string]any, defaultValue any, maxAuto int, kind string) (FlagEvalResult, error) {
	res, err := svc.EvaluateFlag(ctx, projectID, flagKey, evalContext)
	if err == nil {
		// Record that the flag was evaluated. This used to fire only for
		// origin='auto' flags returning DISABLED, which is the intersection of
		// two gates that between them excluded every flag actually in service:
		// a live manual flag returns a real reason, not DISABLED, and would be
		// filtered on origin anyway. last_evaluated_at therefore marked the
		// flags nobody used and left the busy ones reading as never-evaluated.
		svc.touchEvaluated(ctx, projectID, flagKey)
		return res, nil
	}
	if !errors.Is(err, domain.ErrFlagNotFound) {
		return FlagEvalResult{}, err // a real lookup failure, not a missing flag
	}
	if maxAuto <= 0 || projectID == "" || !validFlagKey(flagKey) {
		return FlagEvalResult{}, err // fall through to FLAG_NOT_FOUND + default
	}
	if n, cerr := svc.store.CountAutoFlags(ctx, projectID); cerr == nil && n >= maxAuto {
		return FlagEvalResult{}, fmt.Errorf("project %s: %w", projectID, domain.ErrAutoRegisterLimit)
	}
	if svc.commands != nil {
		// No synchronous write: the flag is created by the dispatcher and the
		// caller gets what a freshly registered inert flag evaluates to.
		auto := buildAutoFlag(projectID, flagKey, defaultValue, kind)
		svc.submit(ctx, command.EnsureAutoFlag{Flag: auto, Max: maxAuto})
		// FIFO order guarantees the flag exists when the touch is applied.
		svc.touchEvaluated(ctx, projectID, flagKey)
		return FlagEvalResult{
			Value:              defaultValue,
			Variant:            "default",
			Reason:             "DISABLED",
			FlagKey:            flagKey,
			CacheMaxAgeSeconds: svc.cacheHintSeconds(auto),
		}, nil
	}
	if _, cerr := svc.store.EnsureAutoFlag(ctx, buildAutoFlag(projectID, flagKey, defaultValue, kind)); cerr != nil {
		slog.WarnContext(ctx, "flag: auto-register failed", "err", cerr, "handled", true,
			"project_id", projectID, "flag_key", flagKey)
		// Still hand the caller its default so the SDK is unaffected.
		return FlagEvalResult{Value: defaultValue, Variant: "default", Reason: "DISABLED", FlagKey: flagKey}, nil
	}
	// Re-evaluate now that the inert flag exists (returns default, reason
	// DISABLED). Record this evaluation too: the flag is brand new, so the
	// sweep's COALESCE would fall back to created_at either way, but leaving it
	// null here means a flag auto-registered and then evaluated once a day
	// keeps reading as never-evaluated.
	res, err = svc.EvaluateFlag(ctx, projectID, flagKey, evalContext)
	if err == nil {
		svc.touchEvaluated(ctx, projectID, flagKey)
	}
	return res, err
}

func (svc *FlagService) AnalyzeFlag(ctx context.Context, flag domain.FeatureFlag, from, to time.Time) ([]domain.FlagAnalysisResult, error) {
	ctx, span := tracing.StartSpan(ctx, "flags.analyze",
		attribute.String("flag.id", flag.ID),
		attribute.String("flag.key", flag.FlagKey),
	)
	defer span.End()

	evals, err := svc.store.CountEvaluationsByVariant(ctx, flag.ID, from, to)
	if err != nil {
		tracing.RecordError(span, err)
		return nil, fmt.Errorf("count evaluations: %w", err)
	}

	conversions := make(map[string]int64)
	if flag.ConversionEvent != "" {
		conversions, err = svc.store.CountConversionsByVariant(ctx, flag.ID, flag.ConversionEvent, flag.ProjectID, from, to)
		if err != nil {
			tracing.RecordError(span, err)
			return nil, fmt.Errorf("count conversions: %w", err)
		}
	}

	var results []domain.FlagAnalysisResult
	for variant, sample := range evals {
		conv := conversions[variant]
		rate := 0.0
		if sample > 0 {
			rate = float64(conv) / float64(sample)
		}
		results = append(results, domain.FlagAnalysisResult{
			Variant:     variant,
			Sample:      sample,
			Conversions: conv,
			Rate:        rate,
		})
	}
	sort.Slice(results, func(i, j int) bool { return results[i].Variant < results[j].Variant })
	return results, nil
}

func (svc *FlagService) ContextKeySuggestions(ctx context.Context, projectID string) ([]domain.ContextKeySuggestion, error) {
	return svc.store.FlagContextKeySuggestions(ctx, projectID)
}
