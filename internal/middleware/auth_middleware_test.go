package middleware_test

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"portfolio-brian-backend/internal/middleware"
	"portfolio-brian-backend/internal/service"
)

type stubTokenValidator struct {
	claims service.TokenClaims
	err    error
}

func (s stubTokenValidator) ValidateToken(token string) (service.TokenClaims, error) {
	if s.err != nil {
		return service.TokenClaims{}, s.err
	}
	return s.claims, nil
}

func TestRequireAdminAuth(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	expectedAdminID := "11111111-1111-1111-1111-111111111111"

	tests := []struct {
		name       string
		validator  middleware.TokenValidator
		authHeader string
		wantStatus int
		wantAdmin  string
	}{
		{
			name:       "valid bearer token attaches admin_id",
			validator:  stubTokenValidator{claims: service.TokenClaims{AdminID: expectedAdminID, Username: "brian"}},
			authHeader: "Bearer valid.jwt.token",
			wantStatus: http.StatusOK,
			wantAdmin:  expectedAdminID,
		},
		{
			name:       "case-insensitive bearer scheme accepted",
			validator:  stubTokenValidator{claims: service.TokenClaims{AdminID: expectedAdminID, Username: "brian"}},
			authHeader: "bearer valid.jwt.token",
			wantStatus: http.StatusOK,
			wantAdmin:  expectedAdminID,
		},
		{
			name:       "missing authorization header",
			validator:  stubTokenValidator{claims: service.TokenClaims{AdminID: expectedAdminID}},
			authHeader: "",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "non-bearer scheme rejected",
			validator:  stubTokenValidator{claims: service.TokenClaims{AdminID: expectedAdminID}},
			authHeader: "Basic dXNlcjpwYXNz",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "extra spaces in header rejected",
			validator:  stubTokenValidator{claims: service.TokenClaims{AdminID: expectedAdminID}},
			authHeader: "Bearer token extra",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "oversized authorization header rejected",
			validator:  stubTokenValidator{claims: service.TokenClaims{AdminID: expectedAdminID}},
			authHeader: "Bearer " + strings.Repeat("a", 8200),
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "invalid token rejected",
			validator:  stubTokenValidator{err: errors.New("invalid token")},
			authHeader: "Bearer bad.jwt.token",
			wantStatus: http.StatusUnauthorized,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var gotAdminID string
			var called bool

			protected := middleware.RequireAdminAuth(tc.validator, logger)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				gotAdminID, _ = middleware.AdminIDFromContext(r.Context())
				w.WriteHeader(http.StatusOK)
			}))

			req := httptest.NewRequest(http.MethodGet, "/api/admin/me", nil)
			if tc.authHeader != "" {
				req.Header.Set("Authorization", tc.authHeader)
			}
			rec := httptest.NewRecorder()
			protected.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if tc.wantStatus == http.StatusOK {
				if !called || gotAdminID != tc.wantAdmin {
					t.Errorf("called=%v adminID=%q, want called=true adminID=%q", called, gotAdminID, tc.wantAdmin)
				}
			} else {
				if called {
					t.Error("downstream handler should not be called on unauthorized request")
				}
				if got := rec.Header().Get("WWW-Authenticate"); got != "Bearer" {
					t.Errorf("WWW-Authenticate = %q, want Bearer", got)
				}
			}
		})
	}
}

func TestLoginRateLimiter(t *testing.T) {
	limiter := middleware.NewLoginRateLimiter(2, time.Minute)
	handler := limiter.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	for i := 1; i <= 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
		req.RemoteAddr = "203.0.113.10:12345"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("attempt %d status = %d, want 200", i, rec.Code)
		}
	}

	// 3rd attempt from same IP should be rate-limited
	reqBlocked := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	reqBlocked.RemoteAddr = "203.0.113.10:12346"
	recBlocked := httptest.NewRecorder()
	handler.ServeHTTP(recBlocked, reqBlocked)
	if recBlocked.Code != http.StatusTooManyRequests {
		t.Fatalf("3rd attempt status = %d, want 429", recBlocked.Code)
	}
	retryAfter, err := strconv.Atoi(recBlocked.Header().Get("Retry-After"))
	if err != nil || retryAfter < 1 {
		t.Errorf("invalid Retry-After header: %q", recBlocked.Header().Get("Retry-After"))
	}

	// Separate IP remains allowed
	reqOther := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	reqOther.RemoteAddr = "203.0.113.11:54321"
	recOther := httptest.NewRecorder()
	handler.ServeHTTP(recOther, reqOther)
	if recOther.Code != http.StatusOK {
		t.Fatalf("other IP status = %d, want 200", recOther.Code)
	}
}

func TestExtractClientIP(t *testing.T) {
	tests := []struct {
		name       string
		realIP     string
		xff        string
		remoteAddr string
		want       string
	}{
		{
			name:       "prefers valid X-Real-IP over X-Forwarded-For",
			realIP:     "198.51.100.77",
			xff:        "203.0.113.50, 10.0.0.1",
			remoteAddr: "127.0.0.1:8080",
			want:       "198.51.100.77",
		},
		{
			name:       "supports IPv6 in X-Real-IP",
			realIP:     "2001:db8::42",
			xff:        "",
			remoteAddr: "127.0.0.1:8080",
			want:       "2001:db8::42",
		},
		{
			name:       "falls back to X-Forwarded-For when X-Real-IP is malformed",
			realIP:     "bad-real-ip",
			xff:        "203.0.113.50, 10.0.0.1",
			remoteAddr: "127.0.0.1:8080",
			want:       "203.0.113.50",
		},
		{
			name:       "first valid IP from X-Forwarded-For",
			xff:        "203.0.113.50, 10.0.0.1",
			remoteAddr: "127.0.0.1:8080",
			want:       "203.0.113.50",
		},
		{
			name:       "skips malformed XFF prefix to first valid IPv6",
			xff:        "bad-value, 2001:db8::1, 10.0.0.1",
			remoteAddr: "127.0.0.1:8080",
			want:       "2001:db8::1",
		},
		{
			name:       "falls back to RemoteAddr host",
			xff:        "",
			remoteAddr: "198.51.100.22:5555",
			want:       "198.51.100.22",
		},
		{
			name:       "unknown when both invalid",
			xff:        "not-an-ip",
			remoteAddr: "invalid",
			want:       "unknown",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/share/token", nil)
			if tc.realIP != "" {
				req.Header.Set("X-Real-IP", tc.realIP)
			}
			if tc.xff != "" {
				req.Header.Set("X-Forwarded-For", tc.xff)
			}
			req.RemoteAddr = tc.remoteAddr
			if got := middleware.ExtractClientIP(req); got != tc.want {
				t.Errorf("ExtractClientIP() = %q, want %q", got, tc.want)
			}
		})
	}
}
