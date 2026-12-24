package pipeline

// PersistEvent tests use an in-memory fake that satisfies EventPersister.
// This validates the idempotency logic and session upsert without SQLite.

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/wiebe-xyz/funnelbarn/internal/domain"
	"github.com/wiebe-xyz/funnelbarn/internal/geoip"
)

// fakeEventStore is an in-memory implementation of EventPersister.
type fakeEventStore struct {
	events   []domain.Event
	sessions []domain.Session
	signals  []*domain.SessionSignals
	err      error
}

func (f *fakeEventStore) PersistEvent(_ context.Context, e domain.Event, sess domain.Session, signals *domain.SessionSignals) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	for i := range f.events {
		if f.events[i].IngestID == e.IngestID {
			return false, nil
		}
	}
	f.events = append(f.events, e)
	f.sessions = append(f.sessions, sess)
	f.signals = append(f.signals, signals)
	return true, nil
}

// A store failure is returned, so the worker retries or dead-letters the
// record. It used to log a failed session upsert and report success.
func TestPersistEvent_ReturnsStoreError(t *testing.T) {
	store := &fakeEventStore{err: errors.New("database is locked")}
	event := domain.Event{ID: "evt-err", ProjectID: "proj-1", SessionID: "sess-1", Name: "signup", IngestID: "ingest-err", OccurredAt: time.Now().UTC()}

	err := PersistEvent(context.Background(), store, event, nil)
	if err == nil || !strings.Contains(err.Error(), "database is locked") {
		t.Fatalf("want the store error, got %v", err)
	}
}

func TestPersistEvent_PassesSessionSignals(t *testing.T) {
	store := &fakeEventStore{}
	event := domain.Event{
		ID: "evt-sig", ProjectID: "proj-1", SessionID: "sess-sig", Name: "pageview", IngestID: "ingest-sig",
		OccurredAt:        time.Now().UTC(),
		SessionSignalsRaw: map[string]any{"screen_width": float64(1440), "dark_mode": true},
	}
	if err := PersistEvent(context.Background(), store, event, nil); err != nil {
		t.Fatalf("PersistEvent: %v", err)
	}
	got := store.signals[0]
	if got == nil || got.ScreenWidth == nil || *got.ScreenWidth != 1440 || got.DarkMode == nil || !*got.DarkMode {
		t.Fatalf("signals not passed through: %+v", got)
	}

	plain := event
	plain.IngestID, plain.SessionSignalsRaw = "ingest-plain", nil
	if err := PersistEvent(context.Background(), store, plain, nil); err != nil {
		t.Fatalf("PersistEvent: %v", err)
	}
	if store.signals[1] != nil {
		t.Fatalf("want nil signals without a payload, got %+v", store.signals[1])
	}
}

// An environment without a geo database still keeps the address.
func TestPersistEvent_KeepsTheAddressWithoutGeo(t *testing.T) {
	store := &fakeEventStore{}
	event := domain.Event{
		ID: "evt-ip", ProjectID: "proj-1", SessionID: "sess-ip", Name: "page_view", IngestID: "ingest-ip",
		OccurredAt: time.Now().UTC(), ClientIP: "203.0.113.7",
	}
	if err := PersistEvent(context.Background(), store, event, nil); err != nil {
		t.Fatalf("PersistEvent: %v", err)
	}
	if got := store.sessions[0].IP; got != "203.0.113.7" {
		t.Errorf("session address: want 203.0.113.7, got %q", got)
	}
}

func TestPersistEvent_InsertsEventAndUpsertSession(t *testing.T) {
	store := &fakeEventStore{}
	event := domain.Event{
		ID:         "evt-1",
		ProjectID:  "proj-1",
		SessionID:  "sess-1",
		Name:       "signup",
		IngestID:   "ingest-1",
		OccurredAt: time.Now().UTC(),
	}

	if err := PersistEvent(context.Background(), store, event, nil); err != nil {
		t.Fatalf("PersistEvent: %v", err)
	}
	if len(store.events) != 1 {
		t.Fatalf("want 1 event, got %d", len(store.events))
	}
	if len(store.sessions) != 1 {
		t.Fatalf("want 1 session upsert, got %d", len(store.sessions))
	}
	if store.sessions[0].ID != "sess-1" {
		t.Errorf("session ID: want sess-1, got %q", store.sessions[0].ID)
	}
}

func TestPersistEvent_Idempotency(t *testing.T) {
	store := &fakeEventStore{}
	event := domain.Event{
		ID:         "evt-dup",
		ProjectID:  "proj-dup",
		SessionID:  "sess-dup",
		Name:       "purchase",
		IngestID:   "ingest-dup",
		OccurredAt: time.Now().UTC(),
	}

	// First call: inserts.
	if err := PersistEvent(context.Background(), store, event, nil); err != nil {
		t.Fatalf("first PersistEvent: %v", err)
	}
	// Second call: same ingest_id → must be skipped.
	if err := PersistEvent(context.Background(), store, event, nil); err != nil {
		t.Fatalf("second PersistEvent: %v", err)
	}

	if len(store.events) != 1 {
		t.Errorf("idempotency: want 1 event, got %d", len(store.events))
	}
	// Session upsert should still happen on the first call only.
	if len(store.sessions) != 1 {
		t.Errorf("idempotency: want 1 session upsert, got %d", len(store.sessions))
	}
}

// An event with no project ID can only fail the events.project_id foreign key,
// which SQLite reports as an unattributable "FOREIGN KEY constraint failed
// (787)". PersistEvent names the cause before the insert is attempted.
func TestPersistEvent_RejectsEventWithoutProject(t *testing.T) {
	store := &fakeEventStore{}
	event := domain.Event{
		ID:         "evt-1",
		SessionID:  "sess-1",
		Name:       "signup",
		IngestID:   "ingest-1",
		OccurredAt: time.Now(),
	}

	err := PersistEvent(context.Background(), store, event, nil)
	if err == nil {
		t.Fatal("expected an error for an event with no project ID")
	}
	if !errors.Is(err, ErrNoProject) {
		t.Errorf("expected ErrNoProject, got %v", err)
	}
	if !strings.Contains(err.Error(), "ingest-1") {
		t.Errorf("error should name the ingest ID so it is traceable, got %q", err)
	}
	if len(store.events) != 0 {
		t.Errorf("expected no insert attempt, got %d events", len(store.events))
	}
}

// The geo lookup used to land only on the session row, leaving
// events.country_code empty. The country widgets group events, so they read
// empty on every project until the event carries the code too.
func TestPersistEvent_CopiesGeoCountryOntoEvent(t *testing.T) {
	store := &fakeEventStore{}
	event := domain.Event{
		ID:         "evt-geo",
		ProjectID:  "proj-geo",
		SessionID:  "sess-geo",
		Name:       "pageview",
		IngestID:   "ingest-geo",
		OccurredAt: time.Now().UTC(),
	}

	err := PersistEvent(context.Background(), store, event, &geoip.GeoResult{CountryCode: "NL", City: "Nijmegen"})
	if err != nil {
		t.Fatalf("PersistEvent: %v", err)
	}
	if len(store.events) != 1 {
		t.Fatalf("want 1 event, got %d", len(store.events))
	}
	if store.events[0].CountryCode != "NL" {
		t.Errorf("event country_code: want NL, got %q", store.events[0].CountryCode)
	}
	if store.sessions[0].CountryCode != "NL" {
		t.Errorf("session country_code: want NL, got %q", store.sessions[0].CountryCode)
	}
}

// A lookup that resolved nothing must not blank a country the payload already
// carried.
func TestPersistEvent_EmptyGeoLookupKeepsExistingCountry(t *testing.T) {
	store := &fakeEventStore{}
	event := domain.Event{
		ID:          "evt-geo-keep",
		ProjectID:   "proj-geo",
		SessionID:   "sess-geo-keep",
		Name:        "pageview",
		IngestID:    "ingest-geo-keep",
		CountryCode: "DE",
		OccurredAt:  time.Now().UTC(),
	}

	if err := PersistEvent(context.Background(), store, event, &geoip.GeoResult{}); err != nil {
		t.Fatalf("PersistEvent: %v", err)
	}
	if store.events[0].CountryCode != "DE" {
		t.Errorf("event country_code: want DE, got %q", store.events[0].CountryCode)
	}
}

// No geo lookup at all (collection disabled) leaves the event untouched.
func TestPersistEvent_NilGeoLeavesCountryUnset(t *testing.T) {
	store := &fakeEventStore{}
	event := domain.Event{
		ID:         "evt-geo-nil",
		ProjectID:  "proj-geo",
		SessionID:  "sess-geo-nil",
		Name:       "pageview",
		IngestID:   "ingest-geo-nil",
		OccurredAt: time.Now().UTC(),
	}

	if err := PersistEvent(context.Background(), store, event, nil); err != nil {
		t.Fatalf("PersistEvent: %v", err)
	}
	if store.events[0].CountryCode != "" {
		t.Errorf("event country_code: want empty, got %q", store.events[0].CountryCode)
	}
}
