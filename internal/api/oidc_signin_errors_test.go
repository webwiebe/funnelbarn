package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/wiebe-xyz/funnelbarn/internal/domain"
)

// browserGet is a navigation: it sends the Accept header a browser sends.
func browserGet(path string, cookies ...*http.Cookie) *http.Request {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	return req
}

func serve(srv *Server, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func redirectTarget(t *testing.T, rec *httptest.ResponseRecorder) *url.URL {
	t.Helper()
	if rec.Code != http.StatusFound {
		t.Fatalf("status %d, want 302 (body %q)", rec.Code, rec.Body.String())
	}
	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func cookieNamed(cookies []*http.Cookie, name string) *http.Cookie {
	for _, c := range cookies {
		if c.Name == name && c.MaxAge >= 0 && c.Value != "" {
			return c
		}
	}
	return nil
}

// startedFlow begins a sign-in and returns the state and the cookies the browser holds.
func startedFlow(t *testing.T, srv *Server, query string) (state string, cookies []*http.Cookie) {
	t.Helper()
	rec := serve(srv, browserGet("/api/v1/oidc/login"+query))
	loc := redirectTarget(t, rec)
	for _, c := range rec.Result().Cookies() {
		cookies = append(cookies, &http.Cookie{Name: c.Name, Value: c.Value})
	}
	return loc.Query().Get("state"), cookies
}

func TestStaleCallbackRestartsSignInOnce(t *testing.T) {
	srv, _ := oidcFlowServer(t, newFakeIdP(t), nil)
	_, cookies := startedFlow(t, srv, "?return_to=%2Ffunnels%3Fx%3D1")

	first := serve(srv, browserGet("/api/v1/oidc/callback?code=c&state=stale", cookies...))
	loc := redirectTarget(t, first)
	if loc.Path != "/api/v1/oidc/login" || loc.Query().Get("return_to") != "/funnels?x=1" {
		t.Fatalf("first failure -> %s, want a restart that keeps the page", loc)
	}
	retry := cookieNamed(first.Result().Cookies(), oidcConfRetryCookie)
	if retry == nil {
		t.Fatal("no retry cookie set")
	}

	again := append([]*http.Cookie{{Name: oidcConfRetryCookie, Value: retry.Value}}, cookies...)
	second := serve(srv, browserGet("/api/v1/oidc/callback?code=c&state=stale", again...))
	loc = redirectTarget(t, second)
	if loc.Path != "/login" || loc.Query().Get("error") != "expired" {
		t.Fatalf("second failure -> %s, want /login?error=expired and no restart", loc)
	}
	if cookieNamed(second.Result().Cookies(), oidcConfRetryCookie) != nil {
		t.Error("retry cookie must be cleared on the final failure")
	}
}

func TestStaleCallbackWithoutAnyCookiesRestartsOnce(t *testing.T) {
	srv, _ := oidcFlowServer(t, newFakeIdP(t), nil)
	loc := redirectTarget(t, serve(srv, browserGet("/api/v1/oidc/callback?code=c&state=x")))
	if loc.Path != "/api/v1/oidc/login" || loc.RawQuery != "" {
		t.Fatalf("-> %s, want a plain restart", loc)
	}
}

func TestStaleCallbackWithSessionGoesToTheWantedPage(t *testing.T) {
	srv, _ := oidcFlowServer(t, newFakeIdP(t), nil)
	session, _ := insertOIDCSession(t, srv, domain.WebSession{Username: "alice"})
	_, cookies := startedFlow(t, srv, "?return_to=%2Ffunnels")
	rec := serve(srv, browserGet("/api/v1/oidc/callback?code=c&state=stale", append(cookies, session)...))
	if got := redirectTarget(t, rec).String(); got != "/funnels" {
		t.Fatalf("-> %s, want /funnels without an error", got)
	}
}

func TestStaleCallbackKeepsJSONForAPIClients(t *testing.T) {
	srv, _ := oidcFlowServer(t, newFakeIdP(t), nil)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/oidc/callback?code=c&state=stale", nil)
	req.Header.Set("Accept", "application/json")
	rec := serve(srv, req)
	if rec.Code != http.StatusBadRequest || rec.Header().Get("Location") != "" {
		t.Fatalf("API client got %d %q, want a plain 400", rec.Code, rec.Header().Get("Location"))
	}
}

func TestBrowserCallbackFailuresEndOnTheSignInPage(t *testing.T) {
	f := newFakeIdP(t)
	srv, _ := oidcFlowServer(t, f, nil)

	t.Run("missing code", func(t *testing.T) {
		state, cookies := startedFlow(t, srv, "")
		loc := redirectTarget(t, serve(srv, browserGet("/api/v1/oidc/callback?state="+url.QueryEscape(state), cookies...)))
		if loc.Path != "/login" || loc.Query().Get("error") != "failed" {
			t.Fatalf("-> %s, want /login?error=failed", loc)
		}
	})
	t.Run("failed exchange", func(t *testing.T) {
		state, cookies := startedFlow(t, srv, "")
		f.setTokenHandler(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "nope", http.StatusBadRequest) })
		loc := redirectTarget(t, serve(srv, browserGet("/api/v1/oidc/callback?code=bad&state="+url.QueryEscape(state), cookies...)))
		if loc.Path != "/login" || loc.Query().Get("error") != "failed" {
			t.Fatalf("-> %s, want /login?error=failed", loc)
		}
	})
	t.Run("provider codes map to fixed codes", func(t *testing.T) {
		for providerErr, want := range map[string]string{
			"access_denied":           "access_denied",
			"temporarily_unavailable": "unavailable",
			"server_error":            "unavailable",
			"<script>":                "failed",
		} {
			state, cookies := startedFlow(t, srv, "")
			path := "/api/v1/oidc/callback?error_description=evil&error=" + url.QueryEscape(providerErr) + "&state=" + url.QueryEscape(state)
			loc := redirectTarget(t, serve(srv, browserGet(path, cookies...)))
			if loc.Path != "/login" || loc.Query().Get("error") != want || loc.Query().Get("error_description") != "" {
				t.Fatalf("%q -> %s, want only error=%s", providerErr, loc, want)
			}
		}
	})
	t.Run("account without access", func(t *testing.T) {
		rec := oidcCallbackAs(t, true, map[string]any{"organization_id": "org-other"})
		loc := redirectTarget(t, rec)
		if loc.Path != "/login" || loc.Query().Get("error") != "access_denied" {
			t.Fatalf("-> %s, want /login?error=access_denied", loc)
		}
	})
}

func TestProviderUnreachableAtStartRedirectsToTheSignInPage(t *testing.T) {
	srv := oidcConfServer(t)
	loc := redirectTarget(t, serve(srv, browserGet("/api/v1/oidc/login")))
	if loc.Path != "/login" || loc.Query().Get("error") != "unavailable" {
		t.Fatalf("-> %s, want /login?error=unavailable", loc)
	}
}

func TestReturnPathStaysOnTheSite(t *testing.T) {
	for _, raw := range []string{"https://evil.example/", "//evil.example", "/\\evil.example", "evil", "/a\r\nSet-Cookie: x=1", "/\t/evil.example", "/\n/evil.example"} {
		if got := sanitizeReturnTo(raw); got != oidcDefaultReturn {
			t.Errorf("sanitizeReturnTo(%q) = %q, want the dashboard", raw, got)
		}
	}
	srv, _ := oidcFlowServer(t, newFakeIdP(t), nil)
	_, cookies := startedFlow(t, srv, "?return_to=https%3A%2F%2Fevil.example%2F")
	rec := serve(srv, browserGet("/api/v1/oidc/callback?code=c&state=stale", cookies...))
	loc := redirectTarget(t, rec)
	if loc.Host != "" || loc.Query().Get("return_to") != "" {
		t.Fatalf("-> %s, want a local restart with no foreign return path", loc)
	}
}
