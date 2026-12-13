package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/wiebe-xyz/funnelbarn/internal/auth"
	"github.com/wiebe-xyz/funnelbarn/internal/domain"
	"github.com/wiebe-xyz/funnelbarn/internal/features/abtests"
	"github.com/wiebe-xyz/funnelbarn/internal/features/widgets"
	"github.com/wiebe-xyz/funnelbarn/internal/ingest"
	"github.com/wiebe-xyz/funnelbarn/internal/repository"
	"github.com/wiebe-xyz/funnelbarn/internal/service"
)

// ---------------------------------------------------------------------------
// handlePlaygroundEvaluateFlag — session-authed eval used by the dashboard.
// ---------------------------------------------------------------------------

// playgroundFlag creates a project + simple boolean flag and returns both,
// plus the CSRF token a session-authed request needs.
func playgroundFlag(t *testing.T, srv *Server, store *repository.Store, slug string) (domain.Project, domain.FeatureFlag, *http.Cookie, string) {
	t.Helper()
	ctx := context.Background()
	p, err := store.CreateProject(ctx, "FlagEval-"+slug, "flageval-"+slug)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	flag, err := store.CreateFlag(ctx, domain.FeatureFlag{
		ProjectID:      p.ID,
		FlagKey:        "test_flag",
		Name:           "Test Flag",
		FlagType:       "release",
		Variants:       `{"on":true,"off":false}`,
		DefaultVariant: "off",
		Split:          `{"on":100,"off":0}`,
		Status:         "active",
	})
	if err != nil {
		t.Fatalf("CreateFlag: %v", err)
	}
	// Mint a session once and derive both the cookie and the matching CSRF
	// token from it — they have to come from the same token because the CSRF
	// check on the server side computes CSRFToken(cookie.Value).
	cookie := sessionCookieFor(t, srv, "test-user")
	return p, flag, cookie, srv.sessionManager.CSRFToken(cookie.Value)
}

func TestPlaygroundEvaluate_HappyPath(t *testing.T) {
	srv, store := newAuthedServer(t)
	p, flag, cookie, csrf := playgroundFlag(t, srv, store, "happy")

	w := postJSONWithCSRF(t, srv, "/api/v1/projects/"+p.ID+"/flags/evaluate", map[string]any{
		"flag_key": flag.FlagKey,
		"context":  map[string]any{"user_id": "u1"},
	}, cookie, csrf)

	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (body: %s)", w.Code, w.Body.String())
	}
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["flag_key"] != flag.FlagKey {
		t.Errorf("flag_key: want %q, got %v", flag.FlagKey, resp["flag_key"])
	}
	if _, ok := resp["variant"]; !ok {
		t.Error("response missing 'variant'")
	}
	if _, ok := resp["reason"]; !ok {
		t.Error("response missing 'reason'")
	}
}

func TestPlaygroundEvaluate_FlagNotFound_ReturnsErrorReason(t *testing.T) {
	srv, store := newAuthedServer(t)
	p, _, cookie, csrf := playgroundFlag(t, srv, store, "notfound")

	w := postJSONWithCSRF(t, srv, "/api/v1/projects/"+p.ID+"/flags/evaluate", map[string]any{
		"flag_key":      "does_not_exist",
		"default_value": "fallback",
		"context":       map[string]any{},
	}, cookie, csrf)

	// The handler intentionally returns 200 with reason=ERROR so SDKs can fall
	// back to the default value rather than crashing on a 404.
	if w.Code != http.StatusOK {
		t.Fatalf("want 200 for missing flag, got %d (body: %s)", w.Code, w.Body.String())
	}
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["reason"] != "ERROR" {
		t.Errorf("reason: want ERROR, got %v", resp["reason"])
	}
	if resp["error_code"] != "FLAG_NOT_FOUND" {
		t.Errorf("error_code: want FLAG_NOT_FOUND, got %v", resp["error_code"])
	}
	if resp["value"] != "fallback" {
		t.Errorf("value: want fallback (default), got %v", resp["value"])
	}
}

// A database failure while reading the flag is a server problem. It used to be
// wrapped as "flag not found" and answered FLAG_NOT_FOUND, logged at debug (#495).
func TestPlaygroundEvaluate_DatabaseError_IsNotFlagNotFound(t *testing.T) {
	srv, store := newAuthedServer(t)
	p, flag, cookie, csrf := playgroundFlag(t, srv, store, "dberr")

	if _, err := store.DB().Exec(`ALTER TABLE feature_flags RENAME TO feature_flags_away`); err != nil {
		t.Fatalf("rename: %v", err)
	}

	w := postJSONWithCSRF(t, srv, "/api/v1/projects/"+p.ID+"/flags/evaluate", map[string]any{
		"flag_key":      flag.FlagKey,
		"default_value": "fallback",
		"context":       map[string]any{},
	}, cookie, csrf)

	if w.Code != http.StatusOK {
		t.Fatalf("want 200 with an error reason, got %d (body: %s)", w.Code, w.Body.String())
	}
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["reason"] != "ERROR" {
		t.Errorf("reason: want ERROR, got %v", resp["reason"])
	}
	if resp["error_code"] == "FLAG_NOT_FOUND" {
		t.Errorf("error_code: a database failure must not read as FLAG_NOT_FOUND, got %v", resp["error_code"])
	}
}

func TestPlaygroundEvaluate_MissingFlagKey_Returns422(t *testing.T) {
	srv, store := newAuthedServer(t)
	p, _, cookie, csrf := playgroundFlag(t, srv, store, "missingkey")

	w := postJSONWithCSRF(t, srv, "/api/v1/projects/"+p.ID+"/flags/evaluate", map[string]any{
		"context": map[string]any{"user_id": "u1"},
	}, cookie, csrf)

	if w.Code != http.StatusUnprocessableEntity {
		t.Errorf("want 422, got %d (body: %s)", w.Code, w.Body.String())
	}
}

func TestPlaygroundEvaluate_NoSession_Returns401(t *testing.T) {
	srv, store := newAuthedServer(t)
	p, flag, _, _ := playgroundFlag(t, srv, store, "noses")

	// No cookie, no CSRF — requireSession should reject before reaching the handler.
	w := postJSON(t, srv, "/api/v1/projects/"+p.ID+"/flags/evaluate", map[string]any{
		"flag_key": flag.FlagKey,
	}, nil)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("want 401, got %d (body: %s)", w.Code, w.Body.String())
	}
}

func TestPlaygroundEvaluate_MissingCSRF_Returns403(t *testing.T) {
	srv, store := newAuthedServer(t)
	p, flag, cookie, _ := playgroundFlag(t, srv, store, "nocsrf")

	w := postJSONWithCSRF(t, srv, "/api/v1/projects/"+p.ID+"/flags/evaluate", map[string]any{
		"flag_key": flag.FlagKey,
	}, cookie, "" /* empty CSRF */)

	if w.Code != http.StatusForbidden {
		t.Errorf("want 403, got %d (body: %s)", w.Code, w.Body.String())
	}
}

func TestPlaygroundEvaluate_ContextSplitsEvenly(t *testing.T) {
	// Confirm the context map is actually being passed through — flag with a
	// 50/50 split should produce both variants across a handful of distinct
	// user_ids, not always the same one.
	srv, store := newAuthedServer(t)
	ctx := context.Background()
	p, _ := store.CreateProject(ctx, "FlagEval-Split", "flageval-split")
	flag, _ := store.CreateFlag(ctx, domain.FeatureFlag{
		ProjectID:      p.ID,
		FlagKey:        "split_test",
		Name:           "Split Test",
		FlagType:       "experiment",
		Variants:       `{"a":"a","b":"b"}`,
		DefaultVariant: "a",
		Split:          `{"a":50,"b":50}`,
		Status:         "active",
	})

	cookie := sessionCookieFor(t, srv, "test-user")
	csrf := srv.sessionManager.CSRFToken(cookie.Value)

	// 50 distinct user IDs — overwhelmingly improbable to all bucket to the
	// same variant if the context is being honored.
	userIDs := []string{
		"alice", "bob", "carol", "dave", "eve", "frank", "grace", "heidi",
		"ivan", "judy", "kim", "leo", "mallory", "nick", "olivia", "peggy",
		"quentin", "ruth", "steve", "trent", "ursula", "victor", "wendy",
		"xavier", "yvonne", "zoe", "alex", "blake", "casey", "drew",
		"erin", "finley", "gale", "harper", "indigo", "jordan", "kai",
		"lane", "morgan", "noel", "oakley", "parker", "quinn", "river",
		"sage", "taylor", "umi", "val", "winter", "yael",
	}
	seen := map[string]int{}
	for _, uid := range userIDs {
		w := postJSONWithCSRF(t, srv, "/api/v1/projects/"+p.ID+"/flags/evaluate", map[string]any{
			"flag_key": flag.FlagKey,
			"context":  map[string]any{"targeting_key": uid},
		}, cookie, csrf)
		if w.Code != http.StatusOK {
			t.Fatalf("user_id %q: want 200, got %d", uid, w.Code)
		}
		var resp map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &resp)
		if v, ok := resp["variant"].(string); ok {
			seen[v]++
		}
	}
	if len(seen) < 2 {
		t.Errorf("expected both variants across %d distinct user_ids, only saw %v", len(userIDs), seen)
	}
}

// ---------------------------------------------------------------------------
// handleClientConfig — public config, no auth.
// ---------------------------------------------------------------------------

func TestHandleClientConfig_ExposesBugbarnFields(t *testing.T) {
	store := openMemoryStore(t)
	sp := newTestSpool(t)
	ingestHandler := ingest.NewHandler(auth.New("test-key"), sp, 0)
	sm := auth.NewSessionManager("test-secret", time.Hour)
	userAuth, _ := auth.NewUserAuthenticator("", "", "")

	srv := NewServer(ServerConfig{
		Ingest:             ingestHandler,
		Projects:           service.NewProjectService(store),
		Funnels:            service.NewFunnelService(store),
		ABTests:            abtests.New(store.DB(), store.ReadDB()),
		Flags:              service.NewFlagService(store),
		Events:             service.NewEventService(store),
		Overview:           service.NewOverviewService(store),
		Sessions:           service.NewSessionService(store),
		APIKeys:            service.NewAPIKeyService(store),
		Widgets:            widgets.New(store.DB(), store.ReadDB()),
		UserAuth:           userAuth,
		SessionManager:     sm,
		PublicURL:          "http://localhost",
		LoginRate:          RateLimit{PerMinute: 1000, Burst: 1000},
		APIRate:            RateLimit{PerMinute: 1000, Burst: 1000},
		IngestRate:         RateLimit{PerMinute: 1000, Burst: 1000},
		DB:                 store,
		Version:            "test",
		SelfReport:         SelfReport{Endpoint: "https://bugbarn.example.com", IngestKey: "secret-key", Project: "funnelbarn"},
		DogfoodEnvironment: "staging",
	})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/client-config", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (body: %s)", w.Code, w.Body.String())
	}
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["bugbarn_endpoint"] != "https://bugbarn.example.com" {
		t.Errorf("bugbarn_endpoint: got %v", resp["bugbarn_endpoint"])
	}
	if resp["bugbarn_ingest_key"] != "secret-key" {
		t.Errorf("bugbarn_ingest_key: got %v", resp["bugbarn_ingest_key"])
	}
	if resp["bugbarn_project"] != "funnelbarn" {
		t.Errorf("bugbarn_project: got %v (expected dogfood routing slug)", resp["bugbarn_project"])
	}
	if resp["funnelbarn_environment"] != "staging" {
		t.Errorf("funnelbarn_environment: got %v (the dashboard tags its events with the deploy environment)", resp["funnelbarn_environment"])
	}
}

// ---------------------------------------------------------------------------
// handleEvaluateFlag — API-key SDK endpoint, which auto-registers unknown flags.
// ---------------------------------------------------------------------------

// newSDKServer builds a server whose ingest authorizer maps a fixed API key to a
// freshly-created project (scope "ingest"), so the SDK evaluate endpoint resolves
// a concrete project ID and can auto-register flags.
func newSDKServer(t *testing.T, maxAuto int) (*Server, *repository.Store, string, string) {
	t.Helper()
	store := openMemoryStore(t)
	sp := newTestSpool(t)
	p, err := store.CreateProject(context.Background(), "SDK", "sdk")
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	const apiKey = "proj-sdk-key"
	sum := sha256.Sum256([]byte(apiKey))
	wantHash := hex.EncodeToString(sum[:])
	lookup := func(_ context.Context, keySHA256 string) (string, string, bool, error) {
		if keySHA256 == wantHash {
			return p.ID, "ingest", true, nil
		}
		return "", "", false, nil
	}
	authorizer := auth.New("").WithDBLookup(lookup, nil)
	ingestHandler := ingest.NewHandler(authorizer, sp, 0)
	sm := auth.NewSessionManager("test-secret", time.Hour)
	userAuth, _ := auth.NewUserAuthenticator("", "", "")

	srv := NewServer(ServerConfig{
		Ingest:              ingestHandler,
		Projects:            service.NewProjectService(store),
		Funnels:             service.NewFunnelService(store),
		ABTests:             abtests.New(store.DB(), store.ReadDB()),
		Flags:               service.NewFlagService(store),
		Events:              service.NewEventService(store),
		Overview:            service.NewOverviewService(store),
		Sessions:            service.NewSessionService(store),
		APIKeys:             service.NewAPIKeyService(store),
		Widgets:             widgets.New(store.DB(), store.ReadDB()),
		UserAuth:            userAuth,
		SessionManager:      sm,
		PublicURL:           "http://localhost",
		LoginRate:           RateLimit{PerMinute: 1000, Burst: 1000},
		APIRate:             RateLimit{PerMinute: 1000, Burst: 1000},
		IngestRate:          RateLimit{PerMinute: 1000, Burst: 1000},
		DB:                  store,
		Version:             "test",
		FlagAutoRegisterMax: maxAuto,
	})
	return srv, store, p.ID, apiKey
}

func postEvaluateSDK(t *testing.T, srv *Server, apiKey string, body any) *httptest.ResponseRecorder {
	t.Helper()
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/evaluate", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(auth.HeaderAPIKey, apiKey)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	return w
}

func TestSDKEvaluate_AutoRegistersUnknownFlag(t *testing.T) {
	srv, store, projectID, apiKey := newSDKServer(t, 100)

	w := postEvaluateSDK(t, srv, apiKey, map[string]any{
		"flag_key":      "anon_qr_limit",
		"default_value": float64(3),
		"context":       map[string]any{"targeting_key": "device-1"},
	})
	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (body: %s)", w.Code, w.Body.String())
	}
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["reason"] != "DISABLED" {
		t.Errorf("reason: want DISABLED for a freshly auto-created flag, got %v", resp["reason"])
	}
	if resp["value"] != float64(3) {
		t.Errorf("value: want 3 (caller default), got %v", resp["value"])
	}

	flags, err := store.ListFlags(context.Background(), projectID)
	if err != nil {
		t.Fatalf("ListFlags: %v", err)
	}
	if len(flags) != 1 {
		t.Fatalf("want 1 auto-registered flag, got %d", len(flags))
	}
	if flags[0].Origin != "auto" || flags[0].Status != "inactive" {
		t.Errorf("auto flag should be origin=auto status=inactive, got origin=%q status=%q", flags[0].Origin, flags[0].Status)
	}
}

func TestSDKEvaluate_AutoRegisterLimit(t *testing.T) {
	srv, store, projectID, apiKey := newSDKServer(t, 1)

	// First unknown flag registers fine.
	if w := postEvaluateSDK(t, srv, apiKey, map[string]any{"flag_key": "flag_a", "default_value": true}); w.Code != http.StatusOK {
		t.Fatalf("flag_a: want 200, got %d", w.Code)
	}
	// Second exceeds the cap of 1.
	w := postEvaluateSDK(t, srv, apiKey, map[string]any{"flag_key": "flag_b", "default_value": true})
	if w.Code != http.StatusOK {
		t.Fatalf("flag_b: want 200, got %d (body: %s)", w.Code, w.Body.String())
	}
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["error_code"] != "AUTO_REGISTER_LIMIT" {
		t.Errorf("error_code: want AUTO_REGISTER_LIMIT, got %v", resp["error_code"])
	}
	if resp["value"] != true {
		t.Errorf("value: want true (caller default), got %v", resp["value"])
	}

	flags, _ := store.ListFlags(context.Background(), projectID)
	if len(flags) != 1 {
		t.Errorf("cap should hold the project at 1 auto flag, got %d", len(flags))
	}
}

func TestPlaygroundEvaluate_DoesNotAutoRegister(t *testing.T) {
	srv, store := newAuthedServer(t)
	p, _, cookie, csrf := playgroundFlag(t, srv, store, "noauto")
	// Remove the seeded flag so we can assert nothing new is created.
	before, _ := store.ListFlags(context.Background(), p.ID)

	w := postJSONWithCSRF(t, srv, "/api/v1/projects/"+p.ID+"/flags/evaluate", map[string]any{
		"flag_key":      "never_created_by_playground",
		"default_value": "x",
		"context":       map[string]any{},
	}, cookie, csrf)
	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d", w.Code)
	}
	after, _ := store.ListFlags(context.Background(), p.ID)
	if len(after) != len(before) {
		t.Errorf("playground must not auto-register: flag count changed %d -> %d", len(before), len(after))
	}
}

// ---------------------------------------------------------------------------
// Config-kind flags over HTTP
// ---------------------------------------------------------------------------

// A caller can declare the kind on the call that auto-registers the flag, so a
// config value lands in the dashboard already shaped as one.
func TestSDKEvaluate_AutoRegistersConfigKind(t *testing.T) {
	srv, store, projectID, apiKey := newSDKServer(t, 100)

	w := postEvaluateSDK(t, srv, apiKey, map[string]any{
		"flag_key":      "cold_email_daily_cap",
		"default_value": float64(250),
		"kind":          "config",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (body: %s)", w.Code, w.Body.String())
	}

	flags, err := store.ListFlags(context.Background(), projectID)
	if err != nil {
		t.Fatalf("ListFlags: %v", err)
	}
	if len(flags) != 1 || flags[0].Kind != domain.FlagKindConfig {
		t.Fatalf("want one config-kind flag, got %+v", flags)
	}
	if flags[0].FlagType != "number" {
		t.Errorf("a numeric default should infer flag_type=number, got %q", flags[0].FlagType)
	}
}

// The response carries one sanctioned polling interval, in the body and as a
// Cache-Control header. An experiment advertises none: it resolves per
// targeting key and every read is a data point.
func TestSDKEvaluate_CacheControlByKind(t *testing.T) {
	srv, store, projectID, apiKey := newSDKServer(t, 100)
	ctx := context.Background()

	mustFlag := func(key, kind string) {
		t.Helper()
		if _, err := store.CreateFlag(ctx, domain.FeatureFlag{
			ProjectID: projectID, FlagKey: key, Name: key, FlagType: "number",
			Variants: `{"default":42}`, DefaultVariant: "default",
			Split: `{"default":100}`, TargetingRules: "[]", Status: "active", Kind: kind,
		}); err != nil {
			t.Fatalf("CreateFlag(%s): %v", key, err)
		}
	}
	mustFlag("cfg", domain.FlagKindConfig)
	mustFlag("exp", domain.FlagKindExperiment)

	w := postEvaluateSDK(t, srv, apiKey, map[string]any{"flag_key": "cfg", "default_value": float64(0)})
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["reason"] != "STATIC" {
		t.Errorf("config flag reason: want STATIC, got %v", resp["reason"])
	}
	if resp["cache_max_age_seconds"] != float64(60) {
		t.Errorf("cache_max_age_seconds: want 60, got %v", resp["cache_max_age_seconds"])
	}
	if got := w.Header().Get("Cache-Control"); got != "private, max-age=60" {
		t.Errorf("Cache-Control: want private, max-age=60, got %q", got)
	}

	w = postEvaluateSDK(t, srv, apiKey, map[string]any{"flag_key": "exp", "default_value": float64(0)})
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["cache_max_age_seconds"] != float64(0) {
		t.Errorf("experiment cache_max_age_seconds: want 0, got %v", resp["cache_max_age_seconds"])
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control: want no-store for an experiment, got %q", got)
	}
}

// An error result is the caller's own default, never a resolved value — it must
// not be cached even when the flag it names is a config flag.
func TestSDKEvaluate_ErrorIsNeverCached(t *testing.T) {
	srv, _, _, apiKey := newSDKServer(t, 0) // auto-registration off

	w := postEvaluateSDK(t, srv, apiKey, map[string]any{"flag_key": "missing", "default_value": true})
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["reason"] != "ERROR" || resp["error_code"] != "FLAG_NOT_FOUND" {
		t.Fatalf("want ERROR/FLAG_NOT_FOUND, got %v", resp)
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control: want no-store, got %q", got)
	}
}

func TestSDKEvaluate_StoredRuleNamingMissingVariant(t *testing.T) {
	srv, store, projectID, apiKey := newSDKServer(t, 100)
	if _, err := store.CreateFlag(context.Background(), domain.FeatureFlag{
		ProjectID: projectID, FlagKey: "outreach", Name: "outreach", FlagType: "boolean",
		Variants: `{"default":true}`, DefaultVariant: "default", Split: `{}`, Status: "active",
		Kind:           domain.FlagKindConfig,
		TargetingRules: `[{"name":"testing sends","match":"all","conditions":[{"context_key":"environment","operator":"eq","value":"testing"}],"variant":"on"}]`,
	}); err != nil {
		t.Fatalf("CreateFlag: %v", err)
	}
	evalContext := map[string]any{"environment": "testing"}

	// The caller's default is echoed, as for every ERROR result.
	w := postEvaluateSDK(t, srv, apiKey, map[string]any{"flag_key": "outreach", "default_value": false, "context": evalContext})
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["reason"] != "ERROR" || resp["error_code"] != "VARIANT_NOT_FOUND" {
		t.Fatalf("want ERROR/VARIANT_NOT_FOUND, got %v", resp)
	}
	if resp["value"] != false {
		t.Errorf("value: want the caller's default false, got %v", resp["value"])
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control: want no-store, got %q", got)
	}

	// Without one the flag's own default is served, never null.
	w = postEvaluateSDK(t, srv, apiKey, map[string]any{"flag_key": "outreach", "context": evalContext})
	resp = nil
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["reason"] != "ERROR" || resp["value"] != true {
		t.Errorf("want ERROR with the flag's default true, got %v", resp)
	}
}
