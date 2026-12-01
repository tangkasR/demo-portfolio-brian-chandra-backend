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

type adminContextKey struct{}

// TokenValidator verifies bearer JWT tokens and returns admin claims.
type TokenValidator interface {
	ValidateToken(token string) (service.TokenClaims, error)
}

// WithAdminID stores the authenticated admin ID on ctx.
func WithAdminID(ctx context.Context, adminID string) context.Context {
	return context.WithValue(ctx, adminContextKey{}, adminID)
}

// AdminIDFromContext retrieves the authenticated admin ID from ctx.
func AdminIDFromContext(ctx context.Context) (string, bool) {
	id, ok := ctx.Value(adminContextKey{}).(string)
	if !ok || strings.TrimSpace(id) == "" {
		return "", false
	}
	return id, true
}

// RequireAdminAuth protects CMS admin routes by requiring a valid Authorization Bearer JWT.
func RequireAdminAuth(validator TokenValidator, logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if validator == nil {
				if logger != nil {
					logger.ErrorContext(r.Context(), "admin auth middleware misconfigured: validator is nil")
				}
				writeUnauthorizedJSON(w)
				return
			}

			token, ok := extractBearerToken(r.Header.Get("Authorization"))
			if !ok {
				writeUnauthorizedJSON(w)
				return
			}

			claims, err := validator.ValidateToken(token)
			if err != nil {
				if logger != nil {
					logger.WarnContext(r.Context(), "unauthorized admin request", "method", r.Method, "path", r.URL.Path)
				}
				writeUnauthorizedJSON(w)
				return
			}

			ctx := WithAdminID(r.Context(), claims.AdminID)
			next.ServeHTTP(w, r.WithContext(ctx))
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

func writeUnauthorizedJSON(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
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
