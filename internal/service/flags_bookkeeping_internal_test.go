package service

import (
	"context"
	"errors"
	"testing"

	"github.com/wiebe-xyz/funnelbarn/internal/domain"
	"github.com/wiebe-xyz/funnelbarn/internal/ports"
)

func TestChooseBookkeeperFollowsTheBuses(t *testing.T) {
	store := newAsyncFlagStore(t)
	commands, background := &recordingBus{}, &recordingBus{}

	if _, ok := NewFlagService(store).books.(directBookkeeper); !ok {
		t.Error("a new service writes through the store")
	}
	if _, ok := NewFlagService(store).WithBackgroundCommands(background).books.(directBookkeeper); !ok {
		t.Error("a background bus alone has no effect")
	}
	if _, ok := NewFlagService(store).WithCommands(commands).WithCommands(nil).books.(directBookkeeper); !ok {
		t.Error("a nil commands bus returns to synchronous writes")
	}

	for name, svc := range map[string]*FlagService{
		"commands then background": NewFlagService(store).WithCommands(commands).WithBackgroundCommands(background),
		"background then commands": NewFlagService(store).WithBackgroundCommands(background).WithCommands(commands),
	} {
		bus, ok := svc.books.(busBookkeeper)
		if !ok {
			t.Fatalf("%s: want the bus bookkeeper, got %T", name, svc.books)
		}
		if bus.background != background {
			t.Errorf("%s: the evaluation row and touch must go to the background bus", name)
		}
	}

	bus := NewFlagService(store).WithCommands(commands).books.(busBookkeeper)
	if bus.background != commands {
		t.Error("without a background bus the commands bus takes the bookkeeping")
	}
}

func TestBusBookkeeperRoutesEachWriteToItsBus(t *testing.T) {
	commands, background := &recordingBus{}, &recordingBus{}
	svc := NewFlagService(newAsyncFlagStore(t)).WithCommands(commands).WithBackgroundCommands(background)
	ctx := context.Background()

	svc.books.recordEvaluation(ctx, domain.FlagEvaluation{FlagID: "f1"}, "evaluate")
	svc.books.touch(ctx, "p1", "exp")
	res, err := svc.books.autoRegister(ctx, autoRegistration{
		flag:         buildAutoFlag("p1", "new", true, domain.FlagKindExperiment),
		defaultValue: true,
		max:          5,
		reevaluate: func() (FlagEvalResult, error) {
			t.Error("the bus path does not re-evaluate")
			return FlagEvalResult{}, nil
		},
	})
	if err != nil || res.Reason != "DISABLED" || res.Variant != "default" || res.Value != true || res.FlagKey != "new" {
		t.Errorf("auto-register result = %+v, %v", res, err)
	}

	if len(background.cmds) != 3 {
		t.Fatalf("background got %v, want the evaluation row and two touches", background.cmds)
	}
	if len(commands.cmds) != 1 {
		t.Errorf("commands got %v, want only the flag creation", commands.cmds)
	}
}

// failingEnsureStore fails the auto-registration write.
type failingEnsureStore struct{ ports.FlagRepo }

func (failingEnsureStore) EnsureAutoFlag(context.Context, domain.FeatureFlag) (domain.FeatureFlag, error) {
	return domain.FeatureFlag{}, errors.New("disk full")
}

func TestDirectBookkeeperAutoRegisterFailureStillReturnsTheDefault(t *testing.T) {
	svc := NewFlagService(failingEnsureStore{})
	res, err := svc.books.autoRegister(context.Background(), autoRegistration{
		flag:         buildAutoFlag("p1", "new", "x", domain.FlagKindExperiment),
		defaultValue: "x",
		reevaluate: func() (FlagEvalResult, error) {
			t.Error("no re-evaluation after a failed write")
			return FlagEvalResult{}, nil
		},
	})
	if err != nil || res.Value != "x" || res.Reason != "DISABLED" || res.FlagKey != "new" {
		t.Errorf("result = %+v, %v", res, err)
	}
}
