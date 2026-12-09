package middleware

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"portfolio-brian-backend/internal/service"
)

const maxAuthHeaderBytes = 8192

type (
	adminContextKey struct{}
	authContextKey  struct{}
)

// SessionAuthenticator validates a bearer JWT and resolves the active user's RBAC session context.
type SessionAuthenticator interface {
	AuthenticateToken(ctx context.Context, token string) (service.AuthContext, error)
}

// WithAdminID stores the authenticated admin ID on ctx.
func WithAdminID(ctx context.Context, adminID string) context.Context {
	return context.WithValue(ctx, adminContextKey{}, adminID)
}

// AdminIDFromContext retrieves the authenticated admin ID from ctx.
func AdminIDFromContext(ctx context.Context) (string, bool) {
	if authCtx, ok := AuthContextFromContext(ctx); ok && strings.TrimSpace(authCtx.UserID) != "" {
		return authCtx.UserID, true
	}
	id, ok := ctx.Value(adminContextKey{}).(string)
	if !ok || strings.TrimSpace(id) == "" {
		return "", false
	}
	return id, true
}

// WithAuthContext stores the full authenticated RBAC context on ctx (along with adminID for backward compatibility).
func WithAuthContext(ctx context.Context, authCtx service.AuthContext) context.Context {
	ctx = WithAdminID(ctx, authCtx.UserID)
	return context.WithValue(ctx, authContextKey{}, authCtx)
}

// AuthContextFromContext retrieves the authenticated RBAC AuthContext from ctx.
func AuthContextFromContext(ctx context.Context) (service.AuthContext, bool) {
	authCtx, ok := ctx.Value(authContextKey{}).(service.AuthContext)
	if !ok || strings.TrimSpace(authCtx.UserID) == "" {
		return service.AuthContext{}, false
	}
	return authCtx, true
}

// RequireAdminAuth protects CMS admin routes by requiring an active session JWT verified against DB token_version & is_active.
func RequireAdminAuth(authenticator SessionAuthenticator, logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if authenticator == nil {
				if logger != nil {
					logger.ErrorContext(r.Context(), "admin auth middleware misconfigured: authenticator is nil")
				}
				writeUnauthorizedJSON(w, "session is invalid or has been revoked")
				return
			}

			token, ok := extractBearerToken(r.Header.Get("Authorization"))
			if !ok {
				writeUnauthorizedJSON(w, "session is invalid or has been revoked")
				return
			}

			authCtx, err := authenticator.AuthenticateToken(r.Context(), token)
			if err != nil {
				if logger != nil {
					logger.WarnContext(r.Context(), "unauthorized admin request", "method", r.Method, "path", r.URL.Path)
				}
				writeUnauthorizedJSON(w, "session is invalid or has been revoked")
				return
			}

			next.ServeHTTP(w, r.WithContext(WithAuthContext(r.Context(), authCtx)))
		})
	}
}

// RequirePermission enforces that the authenticated admin holds the given permission code (or is super admin).
func RequirePermission(code string) func(http.Handler) http.Handler {
	return RequireAnyPermission(code)
}

// RequireAnyPermission enforces that the authenticated admin holds at least one of codes (or is super admin).
func RequireAnyPermission(codes ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authCtx, ok := AuthContextFromContext(r.Context())
			if !ok {
				writeUnauthorizedJSON(w, "session is invalid or has been revoked")
				return
			}
			if !authCtx.HasAnyPermission(codes...) {
				writeForbiddenJSON(w)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func extractBearerToken(header string) (string, bool) {
	if len(header) == 0 || len(header) > maxAuthHeaderBytes {
		return "", false
	}
	parts := strings.Fields(header)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || parts[1] == "" {
		return "", false
	}
	return parts[1], true
}

func writeUnauthorizedJSON(w http.ResponseWriter, message string) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte(`{"error":"` + message + `"}`))
}

func writeForbiddenJSON(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusForbidden)
	_, _ = w.Write([]byte(`{"error":"forbidden: missing required permission"}`))
}

type rateLimitEntry struct {
	count   int
	resetAt time.Time
}

// LoginRateLimiter provides bounded per-instance in-memory rate limiting for login requests.
// Note: In serverless deployments (e.g., Vercel Serverless Functions), each instance maintains its own counter.
type LoginRateLimiter struct {
	mu          sync.Mutex
	maxAttempts int
	window      time.Duration
	entries     map[string]rateLimitEntry
	nowFunc     func() time.Time
}

// NewLoginRateLimiter creates a per-IP login rate limiter.
func NewLoginRateLimiter(maxAttempts int, window time.Duration) *LoginRateLimiter {
	if maxAttempts <= 0 {
		maxAttempts = 10
	}
	if window <= 0 {
		window = 5 * time.Minute
	}
	return &LoginRateLimiter{
		maxAttempts: maxAttempts,
		window:      window,
		entries:     make(map[string]rateLimitEntry),
		nowFunc:     time.Now,
	}
}

// Middleware enforces the login attempt budget per client IP and returns 429 with Retry-After when exceeded.
func (l *LoginRateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := ExtractClientIP(r)
		allowed, retryAfter := l.allow(ip)
		if !allowed {
			seconds := int(retryAfter.Seconds())
			if retryAfter%time.Second != 0 || seconds < 1 {
				seconds++
			}
			if seconds < 1 {
				seconds = 1
			}
			w.Header().Set("Retry-After", strconv.Itoa(seconds))
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"too many login attempts, please try again later"}`))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (l *LoginRateLimiter) allow(key string) (bool, time.Duration) {
	now := l.nowFunc()

	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.entries) > 512 {
		for k, entry := range l.entries {
			if !now.Before(entry.resetAt) {
				delete(l.entries, k)
			}
		}
	}

	entry, exists := l.entries[key]
	if !exists || !now.Before(entry.resetAt) {
		l.entries[key] = rateLimitEntry{
			count:   1,
			resetAt: now.Add(l.window),
		}
		return true, 0
	}

	if entry.count >= l.maxAttempts {
		return false, entry.resetAt.Sub(now)
	}

	entry.count++
	l.entries[key] = entry
	return true, 0
}

// ExtractClientIP extracts the client IP address safely for Vercel Serverless / reverse proxies
// by checking X-Real-IP first, then the first valid IP from X-Forwarded-For (via net.ParseIP),
// and falling back to RemoteAddr.
func ExtractClientIP(r *http.Request) string {
	if realIP := strings.TrimSpace(r.Header.Get("X-Real-IP")); realIP != "" {
		if ip := net.ParseIP(realIP); ip != nil {
			return ip.String()
		}
	}

	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		for _, part := range strings.Split(xff, ",") {
			candidate := strings.TrimSpace(part)
			if ip := net.ParseIP(candidate); ip != nil {
				return ip.String()
			}
		}
	}

	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		if ip := net.ParseIP(host); ip != nil {
			return ip.String()
		}
	}
	if ip := net.ParseIP(strings.TrimSpace(r.RemoteAddr)); ip != nil {
		return ip.String()
	}
	return "unknown"
}
