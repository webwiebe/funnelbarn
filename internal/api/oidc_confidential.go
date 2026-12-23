package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"golang.org/x/oauth2"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/wiebe-xyz/funnelbarn/internal/auth"
	"github.com/wiebe-xyz/funnelbarn/internal/domain"
	"github.com/wiebe-xyz/funnelbarn/internal/tracing"
)

const (
	oidcConfStateCookie = "funnelbarn_oidc_state"
	oidcConfNonceCookie = "funnelbarn_oidc_nonce"
	oidcConfCookieTTL   = 10 * time.Minute
)

// handleOIDCConfidentialLogin starts the OIDC authorization-code + PKCE flow
// by redirecting the browser to the issuer's authorize endpoint. State (with
// the PKCE verifier, "state|verifier") and nonce are stored in short-lived
// HttpOnly cookies and checked on the callback.
func (s *Server) handleOIDCConfidentialLogin(w http.ResponseWriter, r *http.Request) {
	if s.oidc == nil {
		jsonError(w, "oidc not configured", http.StatusNotFound)
		return
	}
	ctx, span := tracing.StartSpan(r.Context(), "oidc.login_start")
	defer span.End()
	r = r.WithContext(ctx)

	state := oidcConfRandomToken()
	nonce := oidcConfRandomToken()
	verifier := oauth2.GenerateVerifier()
	authURL, err := s.oidc.AuthorizeURL(state, nonce, verifier)
	if err != nil {
		tracing.RecordError(span, err)
		s.oidcFailure(w, r, oidcCodeUnavailable, "build authorize url: "+err.Error(), "oidc unavailable", http.StatusServiceUnavailable)
		return
	}
	secure := s.isSecureRequest(r)
	if returnTo := sanitizeReturnTo(r.URL.Query().Get("return_to")); returnTo != oidcDefaultReturn {
		http.SetCookie(w, oidcConfShortLivedCookie(oidcConfReturnCookie, returnTo, secure))
	}
	http.SetCookie(w, oidcConfShortLivedCookie(oidcConfStateCookie, state+"|"+verifier, secure))
	http.SetCookie(w, oidcConfShortLivedCookie(oidcConfNonceCookie, nonce, secure))
	http.Redirect(w, r, authURL, http.StatusFound)
}

// oidcCallbackInput is what the callback needs from the request once the
// state, nonce and code have been checked.
type oidcCallbackInput struct{ code, nonce, verifier string }

// readOIDCCallbackInput checks the state cookie against the state query value
// and reads the nonce cookie and the authorization code. ok is false when the
// request has been answered.
func (s *Server) readOIDCCallbackInput(w http.ResponseWriter, r *http.Request, span trace.Span) (oidcCallbackInput, bool) {
	stateCookie, err := r.Cookie(oidcConfStateCookie)
	if err != nil || stateCookie.Value == "" {
		tracing.RecordError(span, errors.New("oidc: state cookie missing"))
		s.oidcStaleFlow(w, r, "state cookie missing")
		return oidcCallbackInput{}, false
	}
	state, verifier, ok := parseStateCookie(stateCookie.Value)
	if !ok || state != r.URL.Query().Get("state") {
		tracing.RecordError(span, errors.New("oidc: state mismatch"))
		s.oidcStaleFlow(w, r, "state mismatch")
		return oidcCallbackInput{}, false
	}
	if providerErr := r.URL.Query().Get("error"); providerErr != "" {
		tracing.RecordError(span, errors.New("oidc: provider error"))
		s.oidcFailure(w, r, oidcProviderCode(providerErr), "provider returned "+providerErr, "oidc provider error", http.StatusBadRequest)
		return oidcCallbackInput{}, false
	}
	nonceCookie, err := r.Cookie(oidcConfNonceCookie)
	if err != nil || nonceCookie.Value == "" {
		tracing.RecordError(span, errors.New("oidc: nonce cookie missing"))
		s.oidcStaleFlow(w, r, "nonce cookie missing")
		return oidcCallbackInput{}, false
	}
	code := r.URL.Query().Get("code")
	if code == "" {
		tracing.RecordError(span, errors.New("oidc: code missing"))
		s.oidcFailure(w, r, oidcCodeFailed, "code missing", "oidc code missing", http.StatusBadRequest)
		return oidcCallbackInput{}, false
	}
	return oidcCallbackInput{code: code, nonce: nonceCookie.Value, verifier: verifier}, true
}

// handleOIDCConfidentialCallback handles the redirect back from the issuer. On
// success it persists the iambarn token set in a server-side session row and
// hands the browser an opaque session handle.
func (s *Server) handleOIDCConfidentialCallback(w http.ResponseWriter, r *http.Request) {
	if s.oidc == nil {
		jsonError(w, "oidc not configured", http.StatusNotFound)
		return
	}
	ctx, span := tracing.StartSpan(r.Context(), "oidc.login_callback")
	defer span.End()
	r = r.WithContext(ctx)

	in, ok := s.readOIDCCallbackInput(w, r, span)
	if !ok {
		return
	}
	code, nonce, verifier := in.code, in.nonce, in.verifier
	result, err := s.oidc.ExchangeFull(r.Context(), code, nonce, verifier)
	if err != nil {
		tracing.RecordError(span, err)
		s.oidcFailure(w, r, oidcCodeFailed, "exchange failed: "+err.Error(), "oidc exchange failed", http.StatusUnauthorized)
		return
	}
	claims := result.Claims
	span.SetAttributes(attribute.String("oidc.sub", claims.Subject))
	if !s.oidc.Allowed(claims) {
		tracing.RecordError(span, errors.New("oidc: access denied"))
		slog.WarnContext(r.Context(), "oidc: access denied",
			"sub", claims.Subject, "organization_id", claims.OrganizationID, "groups", claims.Groups, "roles", claims.Roles)
		s.oidcFailure(w, r, oidcCodeDenied, "access denied", "access denied: this account has no access role in the organization it is signed in to. Switch to your home organization in IAMBarn and sign in again", http.StatusForbidden)
		return
	}
	if s.sessionManager == nil || s.webSessions == nil {
		// Misconfiguration: OIDC enabled but no session plumbing wired.
		err := errors.New("oidc: session store not configured")
		tracing.RecordError(span, err)
		slog.ErrorContext(r.Context(), "oidc: session store not configured",
			"handled", false, "sub", claims.Subject)
		s.oidcFailure(w, r, oidcCodeUnavailable, "session store not configured", "session unavailable", http.StatusServiceUnavailable)
		return
	}
	username := claims.PreferredName()
	if username == "" {
		username = "oidc-user"
	}

	// Upsert the user record, keyed by the stable sub claim. Non-fatal: the
	// session is issued regardless; the user record is best-effort.
	if s.iambarnUsers != nil {
		if _, upsertErr := s.iambarnUsers.CreateIAMBarnUser(r.Context(), claims.Subject, username); upsertErr != nil {
			slog.WarnContext(r.Context(), "oidc: upsert user", "sub", claims.Subject, "error", upsertErr)
		}
	}

	secure := s.isSecureRequest(r)
	expires, err := s.issueWebSession(r.Context(), w, secure, domain.WebSession{
		Username:        username,
		AuthMethod:      "oidc",
		IdpSub:          claims.Subject,
		IdpSid:          claims.SessionID,
		IDToken:         result.IDToken,
		AccessToken:     result.AccessToken,
		RefreshToken:    result.RefreshToken,
		AccessExpiresAt: unixOrZero(result.ExpiresAt),
		ClaimsJSON:      marshalClaims(claims),
	})
	if err != nil {
		tracing.RecordError(span, err)
		slog.ErrorContext(r.Context(), "oidc: failed to create session",
			"err", err, "handled", false, "sub", claims.Subject, "username", username)
		s.oidcFailure(w, r, oidcCodeUnavailable, "create session failed", "session unavailable", http.StatusServiceUnavailable)
		return
	}
	// Non-HttpOnly hint so the SPA can show OIDC-specific UI (e.g. the
	// IAMBarn profile link) only for sessions that actually came from
	// iambarn. Same expiry as the session.
	http.SetCookie(w, &http.Cookie{
		Name:     "funnelbarn_auth_method",
		Value:    "oidc",
		Path:     "/",
		Expires:  expires,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
	returnTo := readOIDCReturn(r)
	s.clearOIDCFlowCookies(w, r)

	slog.InfoContext(r.Context(), "oidc login", "sub", claims.Subject, "sid", claims.SessionID, "username", username)
	http.Redirect(w, r, returnTo, http.StatusFound)
}

// issueWebSession mints an opaque session handle, persists the session row,
// and sets the session + CSRF cookies. Returns the session's absolute expiry.
func (s *Server) issueWebSession(ctx context.Context, w http.ResponseWriter, secure bool, ws domain.WebSession) (time.Time, error) {
	token, expires, err := s.sessionManager.Create()
	if err != nil {
		return time.Time{}, err
	}
	ws.IDHash = auth.HashSessionToken(token)
	ws.CreatedAt = time.Now().UTC().Unix()
	ws.AbsoluteExpiresAt = expires.Unix()
	if err := s.webSessions.CreateWebSession(ctx, ws); err != nil {
		return time.Time{}, err
	}
	http.SetCookie(w, auth.SessionCookie(token, expires, secure))
	http.SetCookie(w, auth.CSRFCookie(s.sessionManager.CSRFToken(token), expires, secure))
	return expires, nil
}

// marshalClaims snapshots the ID-token claims for storage in claims_json.
func marshalClaims(claims auth.OIDCClaims) string {
	b, err := json.Marshal(claims)
	if err != nil {
		return ""
	}
	return string(b)
}

// unixOrZero converts a token expiry to unix seconds, mapping the zero time
// (token response without expires_in) to 0 = "no expiry known".
func unixOrZero(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

// parseStateCookie splits the "state|verifier" value of the OIDC state cookie.
func parseStateCookie(value string) (state, verifier string, ok bool) {
	idx := strings.Index(value, "|")
	if idx <= 0 || idx == len(value)-1 {
		return "", "", false
	}
	return value[:idx], value[idx+1:], true
}

func oidcConfShortLivedCookie(name, value string, secure bool) *http.Cookie {
	maxAge := int(oidcConfCookieTTL.Seconds())
	if value == "" {
		maxAge = -1
	}
	return &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
	}
}

func oidcConfRandomToken() string {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		// crypto/rand failure here would mean OIDC state/nonce tokens lose
		// entropy. Log loudly so it surfaces in BugBarn — the caller still
		// gets a token, but security relies on this not happening silently.
		slog.Error("oidc: crypto/rand failed generating state/nonce",
			"err", err, "handled", false)
	}
	return base64.RawURLEncoding.EncodeToString(buf)
}
