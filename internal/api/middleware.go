package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wiebe-xyz/funnelbarn/internal/bblog"
	"github.com/wiebe-xyz/funnelbarn/internal/metrics"
)

// --------------------------------------------------------------------------
// Request ID context propagation
// --------------------------------------------------------------------------

type contextKey string

const requestIDKey contextKey = "request_id"

const failureKey contextKey = "request_failure"

// requestFailure holds the cause a handler gives for a 5xx it answers, so the
// "request failed" line says what failed and not only that something did.
type requestFailure struct {
	cause string
	// reported is set when the handler already logged the root cause at Error,
	// so the envelope line does not open a second BugBarn issue for it.
	reported bool
}

// noteFailureReported records that the handler logged the root cause of the
// 5xx it answers. The "request failed" line then goes out at Warn, still with
// its cause, and the Error line stays the one that carries the failure.
func noteFailureReported(ctx context.Context) {
	if f, ok := ctx.Value(failureKey).(*requestFailure); ok {
		f.reported = true
	}
}

// noteRequestFailure records why the request in ctx is about to fail. It does
// nothing outside the request logger.
func noteRequestFailure(ctx context.Context, err error) {
	if f, ok := ctx.Value(failureKey).(*requestFailure); ok && err != nil {
		f.cause = err.Error()
	}
}

// RequestIDFromContext retrieves the request ID from the context.
func RequestIDFromContext(ctx context.Context) string {
	if id, ok := ctx.Value(requestIDKey).(string); ok {
		return id
	}
	return ""
}

const sessionUserKey contextKey = "session_user"

// withSessionUser stores the authenticated session's username in the context.
// Set by requireSession once the session row has been validated.
func withSessionUser(ctx context.Context, username string) context.Context {
	return context.WithValue(ctx, sessionUserKey, username)
}

// sessionUser retrieves the authenticated username, or "" when the request
// was served without a session (dev pass-through).
func sessionUser(ctx context.Context) string {
	if u, ok := ctx.Value(sessionUserKey).(string); ok {
		return u
	}
	return ""
}

// --------------------------------------------------------------------------
// Security Headers Middleware
// --------------------------------------------------------------------------

// securityHeaders sets response security headers, including the CSP. When
// iambarnOrigin is non-empty (scheme://host of the IAMBarn issuer), it is added
// to script-src/connect-src/img-src so the hosted IAMBarn web components can
// load their bundle and make credentialed calls back to IAMBarn. Without it the
// CSP stays strictly 'self'.
func securityHeaders(iambarnOrigin string) func(http.Handler) http.Handler {
	csp := buildCSP(iambarnOrigin)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("X-Frame-Options", "DENY")
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("X-XSS-Protection", "0")
			h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
			h.Set("Content-Security-Policy", csp)
			next.ServeHTTP(w, r)
		})
	}
}

// buildCSP assembles the Content-Security-Policy. The IAMBarn origin, when
// provided, is whitelisted for scripts (the widget bundle), connections (the
// components' credentialed fetch to {issuer}/api/v1/me) and images (avatars).
func buildCSP(iambarnOrigin string) string {
	script := "'self'"
	connect := "'self'"
	img := "'self' data:"
	if iambarnOrigin != "" {
		script += " " + iambarnOrigin
		connect += " " + iambarnOrigin
		img += " " + iambarnOrigin
	}
	return "default-src 'self'; script-src " + script +
		"; style-src 'self' 'unsafe-inline'; img-src " + img +
		"; connect-src " + connect
}

// --------------------------------------------------------------------------
// Rate Limiting (token bucket, per IP, stdlib only)
// --------------------------------------------------------------------------

type bucket struct {
	tokens   float64
	lastSeen time.Time
}

type rateLimiter struct {
	mu       sync.Mutex
	buckets  map[string]*bucket
	rate     float64 // tokens per second
	capacity float64 // burst capacity
}

func newRateLimiter(perMinute, burst float64) *rateLimiter {
	return &rateLimiter{
		buckets:  make(map[string]*bucket),
		rate:     perMinute / 60.0,
		capacity: burst,
	}
}

// allow returns true if the request is within the rate limit.
func (rl *rateLimiter) allow(ip string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()

	b, ok := rl.buckets[ip]
	if !ok {
		b = &bucket{tokens: rl.capacity, lastSeen: now}
		rl.buckets[ip] = b
	}

	elapsed := now.Sub(b.lastSeen).Seconds()
	b.tokens += elapsed * rl.rate
	if b.tokens > rl.capacity {
		b.tokens = rl.capacity
	}
	b.lastSeen = now

	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// cleanup removes stale buckets (idle > 10 min).
func (rl *rateLimiter) cleanup() {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	for k, b := range rl.buckets {
		if now.Sub(b.lastSeen) > 10*time.Minute {
			delete(rl.buckets, k)
		}
	}
}

// startCleanup runs periodic cleanup in a background goroutine until ctx is cancelled.
func (rl *rateLimiter) startCleanup(ctx context.Context) {
	bblog.Go("ratelimiter-cleanup", func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				rl.cleanup()
			}
		}
	})
}

// clientIP extracts the real client IP address from the request.
// When trustedProxies is configured, X-Forwarded-For is only respected if the
// direct connection comes from one of those IPs. When no trusted proxies are
// configured, X-Forwarded-For is trusted unconditionally (backwards compatible).
func (s *Server) clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" && s.trustsForwardedHeaders(r) {
		if hop := firstXFF(xff); hop != "" {
			return hop
		}
	}
	return remoteIP(r)
}

func (s *Server) isTrustedProxy(ip string) bool {
	for _, trusted := range s.trustedProxies {
		if trusted == ip {
			return true
		}
	}
	return false
}

// trustsForwardedHeaders reports whether X-Forwarded-* headers on r may be
// believed: unconditionally when no trusted proxies are configured (backwards
// compatible, mirrors clientIP), otherwise only when the direct peer is a
// configured trusted proxy. A request a reader forwarded to the writer is
// believed too: the reader resolved the headers under the same rule.
func (s *Server) trustsForwardedHeaders(r *http.Request) bool {
	if len(s.trustedProxies) == 0 || s.fromReader(r) {
		return true
	}
	return s.isTrustedProxy(remoteIP(r))
}

// isSecureRequest decides whether cookies set on this response get the Secure
// flag. Direct TLS always counts. X-Forwarded-Proto is honoured only when it
// can be trusted: unconditionally when no trusted proxies are configured
// (backwards compatible, mirrors clientIP), otherwise only when the direct
// peer is a configured trusted proxy — a client dialing the pod directly must
// not be able to strip Secure off the session cookie by omitting the header,
// nor force it in confusing ways by spoofing it.
//
// Outside development the flag additionally defaults to true: every deployed
// tier terminates TLS upstream, so a missing/untrusted XFP header must degrade
// to the safe value, not to an insecure cookie.
func (s *Server) isSecureRequest(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	if r.Header.Get("X-Forwarded-Proto") == "https" && s.trustsForwardedHeaders(r) {
		return true
	}
	switch s.environment {
	case "", "development":
		return false
	default:
		return true
	}
}

// middleware returns an http.Handler that enforces the rate limit.
// It falls back to RemoteAddr for IP extraction (used for routes not
// bound to a Server, e.g. in tests).
func (rl *rateLimiter) middleware(next http.Handler) http.Handler {
	return rl.middlewareWithIP(next, defaultClientIP)
}

// limit wraps next with the given rate limiter, keyed on the trusted-proxy-aware
// client IP (s.clientIP) rather than the raw X-Forwarded-For first hop. This is
// what the public endpoints (login, ingest, setup, evaluate, OIDC) must use so
// that, when FUNNELBARN_TRUSTED_PROXIES is configured, an attacker cannot mint a
// fresh token bucket per request by spoofing X-Forwarded-For. Without trusted
// proxies configured the behaviour is unchanged (XFF is still honoured) — set
// FUNNELBARN_TRUSTED_PROXIES to your ingress/CDN to activate the protection.
func (s *Server) limit(rl *rateLimiter, next http.Handler) http.Handler {
	return rl.middlewareWithIP(next, s.clientIP)
}

func (rl *rateLimiter) middlewareWithIP(next http.Handler, extractIP func(*http.Request) string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := extractIP(r)

		if !rl.allow(ip) {
			retryAfter := int(60.0 / rl.rate)
			w.Header().Set("Retry-After", fmt.Sprintf("%d", retryAfter))
			jsonError(w, "too many requests", http.StatusTooManyRequests)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// firstXFF returns the trimmed first hop from a raw X-Forwarded-For header value.
func firstXFF(xff string) string {
	if idx := strings.IndexByte(xff, ','); idx >= 0 {
		return strings.TrimSpace(xff[:idx])
	}
	return strings.TrimSpace(xff)
}

func defaultClientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if hop := firstXFF(xff); hop != "" {
			return hop
		}
	}
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return ip
}

// --------------------------------------------------------------------------
// Request Logging Middleware
// --------------------------------------------------------------------------

// responseWriter wraps http.ResponseWriter to capture the status code. When
// start is set, the response carries "Server-Timing: app;dur=<ms>", the time
// from the request reaching the middleware to its headers being written. The
// testing probe gates on it, so the CI host's own load does not count against
// the server.
type responseWriter struct {
	http.ResponseWriter
	status int
	start  time.Time
}

func (rw *responseWriter) WriteHeader(status int) {
	if rw.status == 0 && !rw.start.IsZero() {
		ms := float64(time.Since(rw.start).Microseconds()) / 1000
		rw.Header().Set("Server-Timing", "app;dur="+strconv.FormatFloat(ms, 'f', 1, 64))
	}
	rw.status = status
	rw.ResponseWriter.WriteHeader(status)
}

func (rw *responseWriter) Write(b []byte) (int, error) {
	if rw.status == 0 {
		rw.WriteHeader(http.StatusOK)
	}
	return rw.ResponseWriter.Write(b)
}

func requestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		// Generate 8-byte hex request ID.
		var buf [8]byte
		_, _ = rand.Read(buf[:])
		requestID := hex.EncodeToString(buf[:])

		// Propagate request ID through context so downstream handlers can use it.
		failure := &requestFailure{}
		ctx := context.WithValue(r.Context(), requestIDKey, requestID)
		ctx = context.WithValue(ctx, failureKey, failure)
		r = r.WithContext(ctx)

		// Truncate user agent to 128 chars.
		ua := r.UserAgent()
		if len(ua) > 128 {
			ua = ua[:128]
		}

		rw := &responseWriter{ResponseWriter: w, start: start}
		next.ServeHTTP(rw, r)

		status := rw.status
		if status == 0 {
			status = http.StatusOK
		}

		elapsed := time.Since(start)
		// Level the access log by status so a 5xx reaches BugBarn through the
		// slog pipe with the request envelope attached. 4xx stays below that
		// bar: it describes what a caller did, not a fault here.
		attrs := []any{
			"request_id", requestID,
			"method", r.Method,
			"path", r.URL.Path,
			"query", r.URL.RawQuery,
			"status", status,
			"latency_ms", elapsed.Milliseconds(),
			"remote_addr", r.RemoteAddr,
			"user_agent", ua,
		}
		switch {
		case status >= 500 && isProbePath(r.URL.Path):
			// A 503 from the liveness or readiness probe says the pod is not
			// ready, which the prober acts on and the WorkloadUnavailable
			// alerts report when it lasts. One stalled probe lost nothing, so
			// it must not open an issue (FUN-60).
			attrs = append(attrs, "handled", true)
			slog.WarnContext(ctx, "probe failed", attrs...)
		case status >= 500:
			// handled=false: an unexpected server failure that should
			// trigger an alert. The per-handler slog.Error already gave
			// the root cause; this is the request envelope.
			attrs = append(attrs, "handled", false)
			if failure.cause != "" {
				attrs = append(attrs, "cause", failure.cause)
			}
			level := slog.LevelError
			if failure.reported {
				level = slog.LevelWarn
			}
			slog.Log(ctx, level, "request failed", attrs...)
		case status == http.StatusNotFound && strings.HasPrefix(r.URL.Path, "/api/"):
			// A 404 under /api/ is a client that cannot reach us at all, and
			// until this it was logged at Info and lost in the noise — an audit
			// found ~220 a week and could not attribute a single one. Warn, with
			// the headers that identify the caller.
			logMisroutedRequest(r, "")
			metrics.MisroutedRequests.WithLabelValues(canonicalMetricPath(r.URL.Path), "unmatched").Inc()
		case status == http.StatusRequestEntityTooLarge,
			status == http.StatusTooManyRequests:
			// 413/429 used to silently swallow real failures (the
			// recording-chunk MaxBytesReader bug), so they stay above Info in
			// the log. This envelope is not what carries a 413 to BugBarn:
			// both 413 paths (recordings.go, ingest/handler.go) already log
			// the truncation itself at Error with the sizes attached.
			attrs = append(attrs, "handled", true)
			slog.WarnContext(ctx, "request rejected", attrs...)
		default:
			slog.InfoContext(ctx, "request", attrs...)
		}

		statusStr := strconv.Itoa(status)
		metrics.HTTPRequests.WithLabelValues(r.Method, r.URL.Path, statusStr).Inc()
		metrics.HTTPLatency.WithLabelValues(r.Method, r.URL.Path).Observe(elapsed.Seconds())
	})
}

// isProbePath reports whether path is a liveness or readiness probe route.
func isProbePath(path string) bool {
	return path == "/api/v1/health" || path == "/api/v1/ready"
}
