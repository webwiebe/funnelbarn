package service

import (
	"context"
	"log/slog"

	"github.com/wiebe-xyz/funnelbarn/internal/bblog"
	"github.com/wiebe-xyz/funnelbarn/internal/command"
	"github.com/wiebe-xyz/funnelbarn/internal/domain"
)

// bookkeeper takes the writes the evaluate path makes besides reading the flag:
// the evaluation row, the last_evaluated_at touch and auto-registration. One
// implementation writes through the store, the other hands the writes to the
// command bus (spec 012). NewFlagService and the With* options pick it once, so
// the evaluate path never asks whether a bus is set.
type bookkeeper interface {
	// recordEvaluation stores the analytics row for one evaluation, best effort.
	recordEvaluation(ctx context.Context, eval domain.FlagEvaluation, path string)
	// touch bumps last_evaluated_at for a flag, best effort.
	touch(ctx context.Context, projectID, flagKey string)
	// autoRegister creates the inert flag in a and returns what the caller gets.
	autoRegister(ctx context.Context, a autoRegistration) (FlagEvalResult, error)
}

// autoRegistration is one request to create an inert flag on first evaluation.
type autoRegistration struct {
	flag         domain.FeatureFlag
	defaultValue any
	max          int
	// reevaluate evaluates the flag again once it exists.
	reevaluate func() (FlagEvalResult, error)
}

// chooseBookkeeper selects the implementation from the buses that are set.
// WithCommands and WithBackgroundCommands call it, so their order does not
// matter. Without a commands bus every write is synchronous, and a background
// bus alone has no effect.
func (svc *FlagService) chooseBookkeeper() {
	if svc.commands == nil {
		svc.books = directBookkeeper{svc: svc}
		return
	}
	background := svc.background
	if background == nil {
		background = svc.commands
	}
	svc.books = busBookkeeper{svc: svc, background: background}
}

// directBookkeeper writes through the store.
type directBookkeeper struct{ svc *FlagService }

func (b directBookkeeper) recordEvaluation(ctx context.Context, eval domain.FlagEvaluation, path string) {
	if err := b.svc.store.RecordEvaluation(ctx, eval); err != nil {
		slog.WarnContext(ctx, "flag: record evaluation ("+path+")",
			"err", err, "handled", true,
			"flag_id", eval.FlagID, "project_id", eval.ProjectID)
	}
}

func (b directBookkeeper) touch(_ context.Context, projectID, flagKey string) {
	bblog.Go("flags-touch-evaluated", func() {
		ctx := context.Background()
		f, err := b.svc.store.FlagByKey(ctx, projectID, flagKey)
		if err != nil {
			return
		}
		if err := b.svc.store.TouchFlagEvaluated(ctx, f.ID); err != nil {
			slog.WarnContext(ctx, "flag: touch last_evaluated_at", "err", err, "handled", true,
				"flag_id", f.ID, "project_id", projectID)
		}
	})
}

func (b directBookkeeper) autoRegister(ctx context.Context, a autoRegistration) (FlagEvalResult, error) {
	if _, err := b.svc.store.EnsureAutoFlag(ctx, a.flag); err != nil {
		slog.WarnContext(ctx, "flag: auto-register failed", "err", err, "handled", true,
			"project_id", a.flag.ProjectID, "flag_key", a.flag.FlagKey)
		// Still hand the caller its default so the SDK is unaffected.
		return FlagEvalResult{Value: a.defaultValue, Variant: "default", Reason: "DISABLED", FlagKey: a.flag.FlagKey}, nil
	}
	// Re-evaluate now that the inert flag exists (returns default, reason
	// DISABLED). Record this evaluation too: the flag is brand new, so the
	// sweep's COALESCE would fall back to created_at either way, but leaving it
	// null here means a flag auto-registered and then evaluated once a day
	// keeps reading as never-evaluated.
	res, err := a.reevaluate()
	if err == nil {
		b.svc.touchEvaluated(ctx, a.flag.ProjectID, a.flag.FlagKey)
	}
	return res, err
}

// busBookkeeper hands the writes to the command bus, so the request never
// touches the write pool. The evaluation row and the touch go to background,
// which is the commands bus unless WithBackgroundCommands set another.
type busBookkeeper struct {
	svc        *FlagService
	background command.Bus
}

// submitBackground queues c on the background bus and records the wait.
func (b busBookkeeper) submitBackground(ctx context.Context, c command.Command) {
	b.svc.addWait(ctx, c.Kind(), b.background.Submit(ctx, c))
}

func (b busBookkeeper) recordEvaluation(ctx context.Context, eval domain.FlagEvaluation, _ string) {
	b.submitBackground(ctx, command.RecordEvaluation{Eval: eval})
}

func (b busBookkeeper) touch(ctx context.Context, projectID, flagKey string) {
	b.submitBackground(ctx, command.TouchFlagEvaluated{ProjectID: projectID, FlagKey: flagKey})
}

func (b busBookkeeper) autoRegister(ctx context.Context, a autoRegistration) (FlagEvalResult, error) {
	// No synchronous write: the flag is created by the dispatcher and the
	// caller gets what a freshly registered inert flag evaluates to.
	b.svc.submit(ctx, command.EnsureAutoFlag{Flag: a.flag, Max: a.max})
	// FIFO order guarantees the flag exists when the touch is applied.
	b.svc.touchEvaluated(ctx, a.flag.ProjectID, a.flag.FlagKey)
	return FlagEvalResult{
		Value:              a.defaultValue,
		Variant:            "default",
		Reason:             "DISABLED",
		FlagKey:            a.flag.FlagKey,
		CacheMaxAgeSeconds: b.svc.cacheHintSeconds(a.flag),
	}, nil
}
