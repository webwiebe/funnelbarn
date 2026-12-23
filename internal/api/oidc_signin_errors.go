package api

import (
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/wiebe-xyz/funnelbarn/internal/auth"
)

const (
	oidcConfReturnCookie = "funnelbarn_oidc_return"
	oidcConfRetryCookie  = "funnelbarn_oidc_retry"
	oidcConfRetryTTL     = 2 * time.Minute
	oidcDefaultReturn    = "/dashboard"
)

// Fixed codes the sign-in page maps to a message. Nothing from the provider or
// the URL is ever shown.
const (
	oidcCodeExpired     = "expired"
	oidcCodeFailed      = "failed"
	oidcCodeUnavailable = "unavailable"
	oidcCodeDenied      = "access_denied"
)

// oidcFlowCookies are every short-lived cookie a sign-in attempt sets.
var oidcFlowCookies = []string{oidcConfStateCookie, oidcConfNonceCookie, oidcConfReturnCookie, oidcConfRetryCookie}

// wantsHTML reports whether the request is a browser navigation. API clients
// keep their plain status answers.
func wantsHTML(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept"), "text/html")
}

// sanitizeReturnTo limits a caller-supplied post-login path to a same-site
// path, so it cannot become an open redirect or a header injection. Anything
// else becomes the dashboard.
func sanitizeReturnTo(raw string) string {
	if raw == "" || raw[0] != '/' || strings.HasPrefix(raw, "//") || strings.ContainsAny(raw, "\\\r\n\t") {
		return oidcDefaultReturn
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "" || u.Host != "" {
		return oidcDefaultReturn
	}
	return raw
}

func (s *Server) clearOIDCFlowCookies(w http.ResponseWriter, r *http.Request) {
	secure := s.isSecureRequest(r)
	for _, name := range oidcFlowCookies {
		http.SetCookie(w, oidcConfShortLivedCookie(name, "", secure))
	}
}

func readOIDCReturn(r *http.Request) string {
	if c, err := r.Cookie(oidcConfReturnCookie); err == nil {
		return sanitizeReturnTo(c.Value)
	}
	return oidcDefaultReturn
}

// oidcFailure ends a failed sign-in step. A browser lands on the sign-in page
// with a fixed error code; any other client gets the plain JSON answer. The
// reason stays in the log.
func (s *Server) oidcFailure(w http.ResponseWriter, r *http.Request, code, reason, plain string, status int) {
	slog.WarnContext(r.Context(), "oidc: sign-in failed", "code", code, "reason", reason)
	if !wantsHTML(r) {
		jsonError(w, plain, status)
		return
	}
	returnTo := readOIDCReturn(r)
	s.clearOIDCFlowCookies(w, r)
	q := url.Values{"error": {code}}
	if returnTo != oidcDefaultReturn {
		q.Set("return_to", returnTo)
	}
	http.Redirect(w, r, "/login?"+q.Encode(), http.StatusFound)
}

// oidcStaleFlow answers a callback whose state or nonce no longer matches (an
// expired flow, a second tab, the back button). A browser with a live session
// goes to the page it wanted. Otherwise sign-in restarts once, keeping that
// page; a short-lived cookie stops a second restart, so a failing flow ends on
// the sign-in page with the "expired" code instead of looping.
func (s *Server) oidcStaleFlow(w http.ResponseWriter, r *http.Request, reason string) {
	const plain = "oidc state mismatch"
	if !wantsHTML(r) {
		s.oidcFailure(w, r, oidcCodeExpired, reason, plain, http.StatusBadRequest)
		return
	}
	returnTo := readOIDCReturn(r)
	if s.hasLiveSession(r) {
		slog.InfoContext(r.Context(), "oidc: stale callback with a live session", "reason", reason)
		s.clearOIDCFlowCookies(w, r)
		http.Redirect(w, r, returnTo, http.StatusFound)
		return
	}
	if _, err := r.Cookie(oidcConfRetryCookie); err == nil {
		s.oidcFailure(w, r, oidcCodeExpired, reason+" (after restart)", plain, http.StatusBadRequest)
		return
	}
	slog.WarnContext(r.Context(), "oidc: stale callback, restarting sign-in", "reason", reason)
	retry := oidcConfShortLivedCookie(oidcConfRetryCookie, "1", s.isSecureRequest(r))
	retry.MaxAge = int(oidcConfRetryTTL.Seconds())
	http.SetCookie(w, retry)
	target := "/api/v1/oidc/login"
	if returnTo != oidcDefaultReturn {
		target += "?" + url.Values{"return_to": {returnTo}}.Encode()
	}
	http.Redirect(w, r, target, http.StatusFound)
}

// hasLiveSession reports whether the request carries a session that exists and
// has not passed its absolute expiry. It never writes, refreshes or answers.
func (s *Server) hasLiveSession(r *http.Request) bool {
	if s.sessionManager == nil || s.webSessions == nil {
		return false
	}
	cookie, err := r.Cookie("funnelbarn_session")
	if err != nil {
		return false
	}
	ws, err := s.webSessions.GetWebSession(r.Context(), auth.HashSessionToken(cookie.Value))
	return err == nil && ws.AbsoluteExpiresAt > time.Now().Unix()
}

// oidcProviderCode maps an error the provider returned to a fixed code.
func oidcProviderCode(providerErr string) string {
	switch providerErr {
	case "access_denied":
		return oidcCodeDenied
	case "server_error", "temporarily_unavailable":
		return oidcCodeUnavailable
	default:
		return oidcCodeFailed
	}
}
