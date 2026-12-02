package service

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"runtime"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/wiebe-xyz/funnelbarn/internal/command"
	"github.com/wiebe-xyz/funnelbarn/internal/domain"
	"github.com/wiebe-xyz/funnelbarn/internal/ports"
)

// goroutineID identifies the calling goroutine, so a fake store can tell a
// write made on the request goroutine from one made by the dispatcher.
func goroutineID() uint64 {
	buf := make([]byte, 64)
	buf = buf[:runtime.Stack(buf, false)]
	buf = bytes.TrimPrefix(buf, []byte("goroutine "))
	if i := bytes.IndexByte(buf, ' '); i > 0 {
		buf = buf[:i]
	}
	id, _ := strconv.ParseUint(string(buf), 10, 64)
	return id
}

// asyncFlagStore is a FlagRepo whose write methods fail the test when called
// on the request goroutine. Unimplemented methods panic through the nil
// embedded interface, which flags an unexpected call.
type asyncFlagStore struct {
	ports.FlagRepo
	t         *testing.T
	requestID uint64

	mu      sync.Mutex
	flags   map[string]domain.FeatureFlag
	records []domain.FlagEvaluation
	ensured []domain.FeatureFlag
	touched []string
}

func newAsyncFlagStore(t *testing.T) *asyncFlagStore {
	return &asyncFlagStore{t: t, requestID: goroutineID(), flags: map[string]domain.FeatureFlag{}}
}

func (s *asyncFlagStore) noSyncWrite(name string) {
	if goroutineID() == s.requestID {
		s.t.Errorf("%s ran on the request goroutine", name)
	}
}

func (s *asyncFlagStore) FlagByKey(_ context.Context, projectID, key string) (domain.FeatureFlag, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, ok := s.flags[projectID+"/"+key]
	if !ok {
		return domain.FeatureFlag{}, sql.ErrNoRows
	}
	return f, nil
}

func (s *asyncFlagStore) CountAutoFlags(context.Context, string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.ensured), nil
}

func (s *asyncFlagStore) RecordEvaluation(_ context.Context, e domain.FlagEvaluation) error {
	s.noSyncWrite("RecordEvaluation")
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records = append(s.records, e)
	return nil
}

func (s *asyncFlagStore) EnsureAutoFlag(_ context.Context, f domain.FeatureFlag) (domain.FeatureFlag, error) {
	s.noSyncWrite("EnsureAutoFlag")
	s.mu.Lock()
	defer s.mu.Unlock()
	f.ID = "auto-" + f.FlagKey
	s.flags[f.ProjectID+"/"+f.FlagKey] = f
	s.ensured = append(s.ensured, f)
	return f, nil
}

func (s *asyncFlagStore) TouchFlagEvaluated(_ context.Context, id string) error {
	s.noSyncWrite("TouchFlagEvaluated")
	s.mu.Lock()
	defer s.mu.Unlock()
	s.touched = append(s.touched, id)
	return nil
}

// TouchAPIKey completes command.Store; the flag service never submits it.
func (s *asyncFlagStore) TouchAPIKey(context.Context, string) error { return nil }

func startDispatcher(t *testing.T, store command.Store) *command.Dispatcher {
	t.Helper()
	d := command.New(command.Options{Deps: command.Deps{
		Store:              store,
		MarkFlagsEvaluated: func(context.Context, string) error { return nil },
	}})
	d.Start(context.Background())
	t.Cleanup(func() {
		if err := d.Close(context.Background()); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return d
}

func TestEvaluateFlag_NoSynchronousWrite(t *testing.T) {
	store := newAsyncFlagStore(t)
	store.flags["p1/exp"] = domain.FeatureFlag{
		ID: "f1", ProjectID: "p1", FlagKey: "exp", Status: "active", Kind: domain.FlagKindExperiment,
		Variants: `{"on":true,"off":false}`, DefaultVariant: "off", Split: `{"on":100,"off":0}`, TargetingRules: "[]",
	}
	d := startDispatcher(t, store)
	svc := NewFlagService(store).WithCommands(d)

	res, err := svc.EvaluateFlag(context.Background(), "p1", "exp", map[string]any{"targetingKey": "u1"})
	if err != nil {
		t.Fatalf("EvaluateFlag: %v", err)
	}
	if res.Variant != "on" || res.Reason != "SPLIT" {
		t.Fatalf("unexpected result %+v", res)
	}
	if err := d.Flush(context.Background()); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if len(store.records) != 1 || store.records[0].FlagID != "f1" || store.records[0].Variant != "on" {
		t.Fatalf("want one evaluation row for f1/on after Flush, got %+v", store.records)
	}
}

func TestEvaluateFlag_PreviewWritesNothing(t *testing.T) {
	store := newAsyncFlagStore(t)
	store.flags["p1/exp"] = domain.FeatureFlag{
		ID: "f1", ProjectID: "p1", FlagKey: "exp", Status: "active", Kind: domain.FlagKindExperiment,
		Variants: `{"on":true}`, DefaultVariant: "on", Split: `{"on":100}`, TargetingRules: "[]",
	}
	d := startDispatcher(t, store)
	svc := NewFlagService(store).WithCommands(d)
	if _, err := svc.PreviewFlag(context.Background(), "p1", "exp", nil); err != nil {
		t.Fatal(err)
	}
	if err := d.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(store.records) != 0 {
		t.Fatalf("preview recorded %d rows", len(store.records))
	}
}

func TestEvaluateOrRegisterFlag_AsyncReturnsDisabledDefault(t *testing.T) {
	store := newAsyncFlagStore(t)
	d := startDispatcher(t, store)
	svc := NewFlagService(store).WithCommands(d)
	ctx, wait := WithSubmitWait(context.Background())

	res, err := svc.EvaluateOrRegisterFlag(ctx, "p1", "new_flag", nil, true, 5, "")
	if err != nil {
		t.Fatalf("EvaluateOrRegisterFlag: %v", err)
	}
	if res.Value != true || res.Variant != "default" || res.Reason != "DISABLED" || res.FlagKey != "new_flag" {
		t.Fatalf("want DISABLED default, got %+v", res)
	}
	if wait.Total() < 0 {
		t.Fatal("negative submit wait")
	}
	if err := d.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(store.ensured) != 1 || store.ensured[0].FlagKey != "new_flag" || store.ensured[0].Origin != "auto" {
		t.Fatalf("want one auto flag after Flush, got %+v", store.ensured)
	}
	if len(store.touched) != 1 || store.touched[0] != "auto-new_flag" {
		t.Fatalf("want a touch of the new flag after it exists, got %+v", store.touched)
	}

	// A second evaluation now finds the flag, which is inactive: same answer.
	res, err = svc.EvaluateOrRegisterFlag(ctx, "p1", "new_flag", nil, true, 5, "")
	if err != nil || res.Reason != "DISABLED" || res.Value != true {
		t.Fatalf("second evaluation: %+v, %v", res, err)
	}
}

func TestEvaluateOrRegisterFlag_AsyncRespectsCap(t *testing.T) {
	store := newAsyncFlagStore(t)
	store.ensured = []domain.FeatureFlag{{}, {}}
	d := startDispatcher(t, store)
	svc := NewFlagService(store).WithCommands(d)
	if _, err := svc.EvaluateOrRegisterFlag(context.Background(), "p1", "x", nil, 1, 2, ""); err == nil {
		t.Fatal("want the auto-register limit error")
	}
	if err := d.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(store.ensured) != 2 {
		t.Fatalf("a capped project must not gain a flag, have %d", len(store.ensured))
	}
}

// recordingBus is a command.Bus that keeps what it is handed and reports a
// fixed submit wait.
type recordingBus struct {
	wait time.Duration

	mu   sync.Mutex
	cmds []command.Command
}

func (b *recordingBus) Start(context.Context) {}
func (b *recordingBus) Submit(_ context.Context, c command.Command) time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.cmds = append(b.cmds, c)
	return b.wait
}
func (b *recordingBus) Flush(context.Context) error { return nil }
func (b *recordingBus) Close(context.Context) error { return nil }

func (b *recordingBus) types() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []string
	for _, c := range b.cmds {
		out = append(out, fmt.Sprintf("%T", c))
	}
	return out
}

// #337: the evaluation row and the touch go to the background bus, so the
// request waits only for its hand-off; auto-registration stays on the commands
// bus so a new flag is published before its touch is queued.
func TestEvaluate_BookkeepingGoesToTheBackgroundBus(t *testing.T) {
	store := newAsyncFlagStore(t)
	store.flags["p1/exp"] = domain.FeatureFlag{
		ID: "f1", ProjectID: "p1", FlagKey: "exp", Status: "active", Kind: domain.FlagKindExperiment,
		Variants: `{"on":true,"off":false}`, DefaultVariant: "off", Split: `{"on":100,"off":0}`, TargetingRules: "[]",
	}
	commands := &recordingBus{wait: time.Second}
	background := &recordingBus{wait: time.Millisecond}
	svc := NewFlagService(store).WithCommands(commands).WithBackgroundCommands(background)

	ctx, wait := WithSubmitWait(context.Background())
	if _, err := svc.EvaluateOrRegisterFlag(ctx, "p1", "exp", map[string]any{"targetingKey": "u1"}, false, 5, ""); err != nil {
		t.Fatalf("evaluate existing flag: %v", err)
	}
	if got := background.types(); !reflect.DeepEqual(got, []string{"command.RecordEvaluation", "command.TouchFlagEvaluated"}) {
		t.Fatalf("background bus got %v", got)
	}
	if got := commands.types(); len(got) != 0 {
		t.Fatalf("commands bus got %v; the evaluate path must not wait on it", got)
	}
	if wait.Total() != 2*time.Millisecond {
		t.Fatalf("submit wait %v, want the two background hand-offs (2ms)", wait.Total())
	}

	if _, err := svc.EvaluateOrRegisterFlag(context.Background(), "p1", "new_flag", nil, true, 5, ""); err != nil {
		t.Fatalf("evaluate new flag: %v", err)
	}
	if got := commands.types(); !reflect.DeepEqual(got, []string{"command.EnsureAutoFlag"}) {
		t.Fatalf("commands bus got %v, want only the auto-registration", got)
	}
	if got := background.types(); len(got) != 3 || got[2] != "command.TouchFlagEvaluated" {
		t.Fatalf("background bus got %v, want the new flag's touch last", got)
	}
}

func TestEvaluate_WithoutBackgroundBusUsesCommands(t *testing.T) {
	store := newAsyncFlagStore(t)
	store.flags["p1/exp"] = domain.FeatureFlag{
		ID: "f1", ProjectID: "p1", FlagKey: "exp", Status: "active", Kind: domain.FlagKindExperiment,
		Variants: `{"on":true}`, DefaultVariant: "on", Split: `{"on":100}`, TargetingRules: "[]",
	}
	commands := &recordingBus{}
	svc := NewFlagService(store).WithCommands(commands)
	if _, err := svc.EvaluateOrRegisterFlag(context.Background(), "p1", "exp", nil, false, 5, ""); err != nil {
		t.Fatal(err)
	}
	if got := commands.types(); !reflect.DeepEqual(got, []string{"command.RecordEvaluation", "command.TouchFlagEvaluated"}) {
		t.Fatalf("commands bus got %v", got)
	}
}

func TestMissingVariantReports_OncePerIntervalPerFlag(t *testing.T) {
	var reports missingVariantReports
	now := time.Now()

	if !reports.due("flag-a", now) {
		t.Fatal("first report of a flag must go out")
	}
	if reports.due("flag-a", now.Add(missingVariantReportInterval-time.Second)) {
		t.Fatal("a report inside the interval must be skipped")
	}
	if !reports.due("flag-b", now) {
		t.Fatal("another flag has its own interval")
	}
	if !reports.due("flag-a", now.Add(missingVariantReportInterval)) {
		t.Fatal("a report after the interval must go out")
	}
}

type slowBus struct{ wait map[string]time.Duration }

func (slowBus) Start(context.Context)                                       {}
func (slowBus) Flush(context.Context) error                                 { return nil }
func (slowBus) Close(context.Context) error                                 { return nil }
func (b slowBus) Submit(_ context.Context, c command.Command) time.Duration { return b.wait[c.Kind()] }

func TestSubmitWaitKind_NamesTheCommandThatWaitedLongest(t *testing.T) {
	ctx, wait := WithSubmitWait(context.Background())
	if SubmitWaitKind(ctx) != "" || SubmitWaitKind(context.Background()) != "" {
		t.Fatal("want no kind before any wait")
	}
	svc := NewFlagService(newAsyncFlagStore(t)).WithCommands(slowBus{wait: map[string]time.Duration{
		command.KindEnsureAutoFlag:   80 * time.Millisecond,
		command.KindRecordEvaluation: 5 * time.Millisecond,
	}})
	svc.submit(ctx, command.RecordEvaluation{})
	svc.submit(ctx, command.EnsureAutoFlag{})
	svc.submit(ctx, command.RecordEvaluation{})
	if got := SubmitWaitKind(ctx); got != command.KindEnsureAutoFlag {
		t.Fatalf("kind = %q, want %q", got, command.KindEnsureAutoFlag)
	}
	if wait.Total() != 90*time.Millisecond {
		t.Fatalf("total = %v", wait.Total())
	}
}
