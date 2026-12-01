package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/wiebe-xyz/funnelbarn/internal/domain"
	"github.com/wiebe-xyz/funnelbarn/internal/features/abtests"
	"github.com/wiebe-xyz/funnelbarn/internal/features/widgets"
)

// The funnel segment, A/B test analysis and widget reads take the same
// environment parameter as the other project reads: an unknown value is a 400
// that names the problem, a canonical one is accepted.
func TestFeatureReadsRejectUnknownEnvironment(t *testing.T) {
	srv, store := newTestServer(t)
	ctx := context.Background()
	p, _ := store.CreateProject(ctx, "FeatEnvSite", "feat-env-site")
	f, err := store.CreateFunnel(ctx, domain.Funnel{
		ProjectID: p.ID, Name: "F", Steps: []domain.FunnelStep{{EventName: "ev"}},
	})
	if err != nil {
		t.Fatalf("funnel: %v", err)
	}
	ab, err := abtests.NewStore(store.DB(), store.Reader().ReadDB()).CreateABTest(ctx, abtests.ABTest{
		ProjectID: p.ID, Name: "T", Status: "running", ConversionEvent: "purchase",
	})
	if err != nil {
		t.Fatalf("abtest: %v", err)
	}
	wd, err := widgets.NewStore(store.DB(), store.Reader().ReadDB()).CreateWidget(ctx, widgets.Widget{
		ProjectID: p.ID, EventName: "view", Title: "W",
	})
	if err != nil {
		t.Fatalf("widget: %v", err)
	}
	cookie := sessionCookieFor(t, srv, "admin")

	base := "/api/v1/projects/" + p.ID
	for _, path := range []string{
		"/funnels/" + f.ID + "/segments",
		"/abtests/" + ab.ID + "/analysis",
		"/widgets/" + wd.ID + "/breakdown",
		"/widgets/breakdowns",
	} {
		w := getJSON(t, srv, base+path+"?environment=nope", cookie)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: expected 400 for an unknown environment, got %d", path, w.Code)
		}
		if !strings.Contains(w.Body.String(), "unknown environment") {
			t.Errorf("%s: body should name the problem, got %s", path, w.Body.String())
		}
		ok := getJSON(t, srv, base+path+"?environment=staging", cookie)
		if ok.Code != http.StatusOK {
			t.Errorf("%s: expected 200 for a canonical environment, got %d (%s)", path, ok.Code, ok.Body.String())
		}
	}
}
