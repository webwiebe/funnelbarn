package openfeature

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	of "github.com/open-feature/go-sdk/openfeature"
	funnelbarn "github.com/webwiebe/funnelbarn/sdks/go"
)

// fake stands in for FunnelBarn's POST /api/v1/evaluate. flags maps a flag key
// to the JSON body it answers with; bodies records each request it received.
type fake struct {
	mu     sync.Mutex
	flags  map[string]map[string]any
	bodies []map[string]any
	delay  time.Duration
}

func (f *fake) start(t *testing.T) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.bodies = append(f.bodies, body)
		answer, ok := f.flags[body["flag_key"].(string)]
		f.mu.Unlock()
		if f.delay > 0 {
			select {
			case <-time.After(f.delay):
			case <-r.Context().Done():
				return
			}
		}
		if !ok {
			answer = map[string]any{
				"flag_key": body["flag_key"], "value": body["default_value"], "variant": "",
				"reason": "ERROR", "error_code": "FLAG_NOT_FOUND", "cache_max_age_seconds": 0,
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(answer)
	}))
	t.Cleanup(srv.Close)
	funnelbarn.Init(funnelbarn.Options{APIKey: "k", Endpoint: srv.URL, ProjectName: "p", FlagCacheTTL: -1})
	t.Cleanup(func() { _ = funnelbarn.Shutdown(time.Second) })
}

func (f *fake) lastContext() map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	ctx, _ := f.bodies[len(f.bodies)-1]["context"].(map[string]any)
	return ctx
}

func served(value any, variant string) map[string]any {
	return map[string]any{"value": value, "variant": variant, "reason": "SPLIT", "cache_max_age_seconds": 0}
}

func TestEveryValueType(t *testing.T) {
	f := &fake{flags: map[string]map[string]any{
		"b": served(true, "on"),
		"s": served("blue", "blue"),
		"f": served(1.5, "x"),
		"i": served(42, "x"),
		"o": served(map[string]any{"limit": 3}, "x"),
		"a": served([]any{"x", "y"}, "x"),
	}}
	f.start(t)
	p, ctx := New(), context.Background()

	if r := p.BooleanEvaluation(ctx, "b", false, nil); !r.Value || r.Variant != "on" || r.Reason != of.SplitReason || r.Reason == of.ErrorReason {
		t.Fatalf("bool: %+v", r)
	}
	if r := p.StringEvaluation(ctx, "s", "red", nil); r.Value != "blue" {
		t.Fatalf("string: %+v", r)
	}
	if r := p.FloatEvaluation(ctx, "f", 0, nil); r.Value != 1.5 {
		t.Fatalf("float: %+v", r)
	}
	if r := p.FloatEvaluation(ctx, "i", 0, nil); r.Value != 42 {
		t.Fatalf("float from whole number: %+v", r)
	}
	if r := p.IntEvaluation(ctx, "i", 0, nil); r.Value != 42 {
		t.Fatalf("int: %+v", r)
	}
	if r := p.ObjectEvaluation(ctx, "o", nil, nil); r.Value.(map[string]any)["limit"] != float64(3) {
		t.Fatalf("object: %+v", r)
	}
	if r := p.ObjectEvaluation(ctx, "a", nil, nil); len(r.Value.([]any)) != 2 {
		t.Fatalf("array: %+v", r)
	}
	if m := p.Metadata().Name; m != "FunnelBarn" {
		t.Fatalf("metadata: %q", m)
	}
}

func TestFailuresGiveTheCallersDefaultAndAnErrorCode(t *testing.T) {
	f := &fake{flags: map[string]map[string]any{
		"str": served("blue", "blue"),
		"num": served(1.5, "x"),
		"obj": served("not an object", "x"),
		"bad": {"reason": "ERROR", "error_code": "AUTO_REGISTER_LIMIT", "value": true},
	}}
	f.start(t)
	p, ctx := New(), context.Background()

	cases := []struct {
		name string
		got  func() (any, of.ProviderResolutionDetail)
		want any
		code of.ErrorCode
	}{
		{"unknown flag", func() (any, of.ProviderResolutionDetail) {
			r := p.BooleanEvaluation(ctx, "nope", true, nil)
			return r.Value, r.ProviderResolutionDetail
		}, true, of.FlagNotFoundCode},
		{"string asked as bool", func() (any, of.ProviderResolutionDetail) {
			r := p.BooleanEvaluation(ctx, "str", true, nil)
			return r.Value, r.ProviderResolutionDetail
		}, true, of.TypeMismatchCode},
		{"bool asked as string", func() (any, of.ProviderResolutionDetail) {
			r := p.StringEvaluation(ctx, "num", "dflt", nil)
			return r.Value, r.ProviderResolutionDetail
		}, "dflt", of.TypeMismatchCode},
		{"fraction asked as int", func() (any, of.ProviderResolutionDetail) {
			r := p.IntEvaluation(ctx, "num", 7, nil)
			return r.Value, r.ProviderResolutionDetail
		}, int64(7), of.TypeMismatchCode},
		{"string asked as float", func() (any, of.ProviderResolutionDetail) {
			r := p.FloatEvaluation(ctx, "str", 2.5, nil)
			return r.Value, r.ProviderResolutionDetail
		}, 2.5, of.TypeMismatchCode},
		{"scalar asked as object", func() (any, of.ProviderResolutionDetail) {
			r := p.ObjectEvaluation(ctx, "obj", "dflt", nil)
			return r.Value, r.ProviderResolutionDetail
		}, "dflt", of.TypeMismatchCode},
		{"server error code", func() (any, of.ProviderResolutionDetail) {
			r := p.BooleanEvaluation(ctx, "bad", false, nil)
			return r.Value, r.ProviderResolutionDetail
		}, false, of.GeneralCode},
	}
	for _, c := range cases {
		got, d := c.got()
		if got != c.want {
			t.Errorf("%s: value %v, want the default %v", c.name, got, c.want)
		}
		if d.Reason != of.ErrorReason {
			t.Errorf("%s: reason %q, want ERROR", c.name, d.Reason)
		}
		if code := resolutionCode(d); code != c.code {
			t.Errorf("%s: code %q, want %q", c.name, code, c.code)
		}
	}
}

// resolutionCode reads the OpenFeature error code out of a resolution error,
// whose text is "CODE: message".
func resolutionCode(d of.ProviderResolutionDetail) of.ErrorCode {
	code, _, _ := strings.Cut(d.ResolutionError.Error(), ":")
	return of.ErrorCode(code)
}

func TestTargetingKeyAndContextArePassedThrough(t *testing.T) {
	f := &fake{flags: map[string]map[string]any{"b": served(true, "on")}}
	f.start(t)

	p := New()
	p.BooleanEvaluation(context.Background(), "b", false, of.FlattenedContext{
		of.TargetingKey: "user-42", "plan": "pro",
	})
	got := f.lastContext()
	if got["targetingKey"] != "user-42" || got["plan"] != "pro" {
		t.Fatalf("context sent to FunnelBarn: %v", got)
	}
}

func TestSlowServerGivesTheDefaultWithinTheTimeout(t *testing.T) {
	f := &fake{flags: map[string]map[string]any{"b": served(true, "on")}, delay: 5 * time.Second}
	f.start(t)

	p := New(WithTimeout(80 * time.Millisecond))
	start := time.Now()
	r := p.BooleanEvaluation(context.Background(), "b", false, nil)
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("evaluation held the caller for %v", elapsed)
	}
	if r.Value || r.Reason != of.ErrorReason || resolutionCode(r.ProviderResolutionDetail) != of.GeneralCode {
		t.Fatalf("want the default and a GENERAL error, got %+v", r)
	}
}

func TestUninitialisedSDKGivesTheDefault(t *testing.T) {
	_ = funnelbarn.Shutdown(time.Second)
	r := New().StringEvaluation(context.Background(), "s", "dflt", nil)
	if r.Value != "dflt" || r.Reason != of.ErrorReason {
		t.Fatalf("got %+v", r)
	}
}

func TestWithTimeoutIgnoresNonPositive(t *testing.T) {
	if got := New(WithTimeout(0)).timeout; got != DefaultTimeout {
		t.Fatalf("timeout %v, want the default", got)
	}
	if got := New(WithTimeout(time.Second)).timeout; got != time.Second {
		t.Fatalf("timeout %v, want 1s", got)
	}
}

func TestCachedResultReportsCachedReason(t *testing.T) {
	f := &fake{flags: map[string]map[string]any{"c": {
		"value": true, "variant": "on", "reason": "STATIC", "cache_max_age_seconds": 60,
	}}}
	f.start(t)
	p := New()
	first := p.BooleanEvaluation(context.Background(), "c", false, nil)
	second := p.BooleanEvaluation(context.Background(), "c", false, nil)
	if first.Reason != of.StaticReason || second.Reason != of.CachedReason || !second.Value {
		t.Fatalf("first %+v second %+v", first, second)
	}
}

// The provider is meant to be driven by the OpenFeature client; this goes
// through the real SDK so a signature the SDK rejects fails here.
func TestThroughTheOpenFeatureClient(t *testing.T) {
	f := &fake{flags: map[string]map[string]any{
		"new-checkout": served(true, "on"),
		"limit":        served(5, "five"),
	}}
	f.start(t)
	if err := of.SetProviderAndWait(New()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(of.Shutdown)

	client := of.NewClient("test")
	ctx := context.Background()
	ec := of.NewEvaluationContext("user-42", map[string]any{"plan": "pro"})

	on, err := client.BooleanValue(ctx, "new-checkout", false, ec)
	if err != nil || !on {
		t.Fatalf("bool: %v %v", on, err)
	}
	n, err := client.IntValue(ctx, "limit", 1, ec)
	if err != nil || n != 5 {
		t.Fatalf("int: %v %v", n, err)
	}
	if ctxSent := f.lastContext(); ctxSent["targetingKey"] != "user-42" || ctxSent["plan"] != "pro" {
		t.Fatalf("context: %v", ctxSent)
	}

	d, err := client.BooleanValueDetails(ctx, "missing", true, ec)
	if err == nil || !d.Value || d.ErrorCode != of.FlagNotFoundCode || d.Reason != of.ErrorReason {
		t.Fatalf("unknown flag: %+v err %v", d, err)
	}
}
