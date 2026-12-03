package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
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

// memStorage is an in-memory RecordingStorage for tests.
type memStorage struct {
	mu sync.Mutex
	m  map[string][]byte
}

func newMemStorage() *memStorage { return &memStorage{m: map[string][]byte{}} }

func (s *memStorage) Put(_ context.Context, key string, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := make([]byte, len(data))
	copy(cp, data)
	s.m[key] = cp
	return nil
}

func (s *memStorage) Get(_ context.Context, key string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[key]
	if !ok {
		return nil, fmt.Errorf("not found")
	}
	return v, nil
}

func (s *memStorage) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, key)
	return nil
}

// newRecordingServer builds a server with session recording enabled and a
// DB-backed API key authorizer (so a key can be bound to a real project).
func newRecordingServer(t *testing.T, staticKey ...string) (*Server, *repository.Store) {
	t.Helper()
	return newRecordingServerWithStorage(t, newMemStorage(), staticKey...)
}

// newRecordingServerWithStorage is newRecordingServer with a caller-supplied
// object store, for tests that need the store to misbehave.
func newRecordingServerWithStorage(t *testing.T, storage service.RecordingStorage, staticKey ...string) (*Server, *repository.Store) {
	t.Helper()
	store := openMemoryStore(t)
	sp := newTestSpool(t)
	global := ""
	if len(staticKey) > 0 {
		global = staticKey[0]
	}
	authz := auth.New(global).WithDBLookup(store.ValidAPIKeySHA256, store.TouchAPIKey).WithKeyEnvironment(store.APIKeyEnvironmentSHA256)
	ingestHandler := ingest.NewHandler(authz, sp, 0)
	sm := auth.NewSessionManager("test-secret", time.Hour)
	userAuth, _ := auth.NewUserAuthenticator("", "", "")
	recSvc := service.NewRecordingService(store, store, store, storage)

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
		Recordings:          recSvc,
		UserAuth:            userAuth,
		SessionManager:      sm,
		PublicURL:           "http://localhost",
		LoginRatePerMinute:  1000,
		LoginRateBurst:      1000,
		APIRatePerMinute:    1000,
		APIRateBurst:        1000,
		IngestRatePerMinute: 1000,
		IngestRateBurst:     1000,
		DB:                  store,
		WebSessions:         service.NewWebSessionService(store),
		Version:             "test",
	})
	return srv, store
}

// projectKey creates a project and an ingest-scoped API key bound to it,
// returning the project ID and the plaintext key.
func projectKey(t *testing.T, store *repository.Store, name, slug string) (projectID, plaintextKey string) {
	t.Helper()
	ctx := context.Background()
	p, err := store.CreateProject(ctx, name, slug)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	plaintextKey = "key-" + slug
	sum := sha256.Sum256([]byte(plaintextKey))
	if _, err := store.CreateAPIKey(ctx, "test", p.ID, hex.EncodeToString(sum[:]), "ingest"); err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}
	return p.ID, plaintextKey
}

// fullKey mints a full-scope API key bound to projectID. The recording read
// endpoints (trace lookup, chunk-by-key) reject ingest-scoped public keys, so
// programmatic replay consumers must use a full-scope key.
func fullKey(t *testing.T, store *repository.Store, projectID, slug string) string {
	t.Helper()
	plaintext := "full-" + slug
	sum := sha256.Sum256([]byte(plaintext))
	if _, err := store.CreateAPIKey(context.Background(), "test-full", projectID, hex.EncodeToString(sum[:]), "full"); err != nil {
		t.Fatalf("CreateAPIKey(full): %v", err)
	}
	return plaintext
}

func postChunk(t *testing.T, srv *Server, key string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(body); err != nil {
		t.Fatalf("encode: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/recordings/chunk", &buf)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(auth.HeaderAPIKey, key)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	return w
}

func getTrace(t *testing.T, srv *Server, key, traceID string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/traces/"+traceID, nil)
	if key != "" {
		req.Header.Set(auth.HeaderAPIKey, key)
	}
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	return w
}

func TestLookupTrace_EndToEnd(t *testing.T) {
	srv, store := newRecordingServer(t)
	projectID, key := projectKey(t, store, "Trace E2E", "trace-e2e")
	readKey := fullKey(t, store, projectID, "trace-e2e")

	start := time.Now().UTC().Truncate(time.Second)
	traceTime := start.Add(4 * time.Second)

	// Ingest a recording chunk carrying a trace link.
	w := postChunk(t, srv, key, map[string]any{
		"recording_id": "recE2E",
		"session_id":   "sessE2E",
		"chunk_index":  0,
		"events":       json.RawMessage(`[{"type":2,"data":{}}]`),
		"started_at":   start,
		"duration_ms":  5000,
		"page_url":     "https://shop.example/checkout",
		"traces": []map[string]any{
			{"trace_id": "trace-xyz", "span_id": "span-1", "url": "https://shop.example/api/pay", "occurred_at": traceTime},
		},
	})
	if w.Code != http.StatusAccepted {
		t.Fatalf("chunk ingest: expected 202, got %d (body: %s)", w.Code, w.Body.String())
	}

	// Resolve the trace back to the recording (full-scope read key).
	wl := getTrace(t, srv, readKey, "trace-xyz")
	if wl.Code != http.StatusOK {
		t.Fatalf("lookup: expected 200, got %d (body: %s)", wl.Code, wl.Body.String())
	}
	var got domain.TraceLookup
	if err := json.Unmarshal(wl.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.RecordingID != "recE2E" || got.SessionID != "sessE2E" {
		t.Errorf("lookup mismatch: %+v", got)
	}
	if got.ProjectID != projectID {
		t.Errorf("project: want %s, got %s", projectID, got.ProjectID)
	}
	if got.OffsetMs != 4000 {
		t.Errorf("offset: want 4000ms, got %d", got.OffsetMs)
	}
	// Chunk range + metadata travel with the lookup so a replay client can fetch
	// without a second round-trip.
	if got.ChunkCount != 1 || got.FirstChunkIndex != 0 || got.LastChunkIndex != 0 {
		t.Errorf("chunk range: got first=%d last=%d count=%d", got.FirstChunkIndex, got.LastChunkIndex, got.ChunkCount)
	}
	if got.PageURL != "https://shop.example/checkout" {
		t.Errorf("page_url: got %q", got.PageURL)
	}

	// A full-scope key can fetch the recording's chunks for replay.
	wc := getChunkByKey(t, srv, readKey, "recE2E", 0)
	if wc.Code != http.StatusOK {
		t.Fatalf("chunk fetch: expected 200, got %d (body: %s)", wc.Code, wc.Body.String())
	}
	var events []map[string]any
	if err := json.Unmarshal(wc.Body.Bytes(), &events); err != nil {
		t.Fatalf("chunk unmarshal: %v (body: %s)", err, wc.Body.String())
	}
	if len(events) != 1 || events[0]["type"] != float64(2) {
		t.Errorf("expected one full-snapshot event, got %v", events)
	}
}

func getChunkByKey(t *testing.T, srv *Server, key, rid string, index int) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/recordings/"+rid+"/chunks/"+strconv.Itoa(index), nil)
	if key != "" {
		req.Header.Set(auth.HeaderAPIKey, key)
	}
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	return w
}

func TestGetRecordingChunkByKey_CrossProjectDenied(t *testing.T) {
	srv, store := newRecordingServer(t)
	_, keyA := projectKey(t, store, "Owner", "owner-proj")
	projectB, _ := projectKey(t, store, "Other", "other-proj")
	// Full-scope key for project B: it passes the scope gate, so the test
	// exercises the cross-project ownership check (404), not the scope check.
	keyB := fullKey(t, store, projectB, "other-proj")

	start := time.Now().UTC().Truncate(time.Second)
	w := postChunk(t, srv, keyA, map[string]any{
		"recording_id": "recOwned",
		"session_id":   "sessOwned",
		"chunk_index":  0,
		"events":       json.RawMessage(`[{"type":2,"data":{}}]`),
		"started_at":   start,
		"duration_ms":  1000,
	})
	if w.Code != http.StatusAccepted {
		t.Fatalf("ingest: expected 202, got %d", w.Code)
	}

	// Project B must not read project A's recording chunk.
	wc := getChunkByKey(t, srv, keyB, "recOwned", 0)
	if wc.Code != http.StatusNotFound {
		t.Errorf("cross-project chunk read: expected 404, got %d", wc.Code)
	}

	// No key at all -> 401.
	wn := getChunkByKey(t, srv, "", "recOwned", 0)
	if wn.Code != http.StatusUnauthorized {
		t.Errorf("no key chunk read: expected 401, got %d", wn.Code)
	}
}

func TestLookupTrace_Unauthorized(t *testing.T) {
	srv, _ := newRecordingServer(t)
	w := getTrace(t, srv, "", "anything")
	if w.Code != http.StatusUnauthorized {
		t.Errorf("no key: expected 401, got %d", w.Code)
	}
}

func TestLookupTrace_NotFound(t *testing.T) {
	srv, store := newRecordingServer(t)
	projectID, _ := projectKey(t, store, "Trace NF", "trace-nf")
	key := fullKey(t, store, projectID, "trace-nf")
	w := getTrace(t, srv, key, "unknown-trace")
	if w.Code != http.StatusNotFound {
		t.Errorf("unknown trace: expected 404, got %d (body: %s)", w.Code, w.Body.String())
	}
}

// TestReadEndpoints_IngestScopeForbidden verifies REC-1: a public ingest-scoped
// key must NOT be able to read session replays or resolve traces, even for its
// own project.
func TestReadEndpoints_IngestScopeForbidden(t *testing.T) {
	srv, store := newRecordingServer(t)
	_, ingestKey := projectKey(t, store, "Ingest Only", "ingest-only")

	if w := getTrace(t, srv, ingestKey, "any-trace"); w.Code != http.StatusForbidden {
		t.Errorf("trace lookup with ingest key: expected 403, got %d (body: %s)", w.Code, w.Body.String())
	}
	if w := getChunkByKey(t, srv, ingestKey, "any-rec", 0); w.Code != http.StatusForbidden {
		t.Errorf("chunk read with ingest key: expected 403, got %d (body: %s)", w.Code, w.Body.String())
	}
}

// TestKeyedReadRoutes_AreRateLimited verifies the trace lookup and the keyed
// chunk read answer 429 with Retry-After once the per-IP ingest budget is
// spent, including for requests that carry no valid key.
func TestKeyedReadRoutes_AreRateLimited(t *testing.T) {
	cases := map[string]func(srv *Server) *httptest.ResponseRecorder{
		"trace lookup": func(srv *Server) *httptest.ResponseRecorder { return getTrace(t, srv, "", "anything") },
		"chunk read":   func(srv *Server) *httptest.ResponseRecorder { return getChunkByKey(t, srv, "", "rec", 0) },
	}
	for name, call := range cases {
		t.Run(name, func(t *testing.T) {
			srv, _ := newRecordingServer(t)
			// No refill: on a slow runner the wall clock would hand the third
			// request a new token and it would pass the limiter.
			srv.eventsLimiter.capacity, srv.eventsLimiter.rate = 2, 0
			for i := 0; i < 2; i++ {
				if w := call(srv); w.Code != http.StatusUnauthorized {
					t.Fatalf("request %d: want 401 within the budget, got %d", i+1, w.Code)
				}
			}
			w := call(srv)
			if w.Code != http.StatusTooManyRequests {
				t.Fatalf("request over the budget: want 429, got %d", w.Code)
			}
			if w.Header().Get("Retry-After") == "" {
				t.Error("429 should carry Retry-After")
			}
		})
	}
}
