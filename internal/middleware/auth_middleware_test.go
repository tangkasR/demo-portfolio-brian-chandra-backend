package middleware_test

import (
	"context"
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

type stubSessionAuthenticator struct {
	authCtx service.AuthContext
	err     error
}

func (s stubSessionAuthenticator) AuthenticateToken(ctx context.Context, token string) (service.AuthContext, error) {
	if s.err != nil {
		return service.AuthContext{}, s.err
	}
	return s.authCtx, nil
}

func TestRequireAdminAuth(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	expectedAdminID := "11111111-1111-1111-1111-111111111111"
	validCtx := service.AuthContext{
		UserID:   expectedAdminID,
		Username: "brian",
		PermissionSet: map[string]struct{}{
			"projects:read": {},
		},
	}

	tests := []struct {
		name       string
		auth       middleware.SessionAuthenticator
		authHeader string
		wantStatus int
		wantAdmin  string
	}{
		{
			name:       "valid bearer token attaches admin auth context",
			auth:       stubSessionAuthenticator{authCtx: validCtx},
			authHeader: "Bearer valid.jwt.token",
			wantStatus: http.StatusOK,
			wantAdmin:  expectedAdminID,
		},
		{
			name:       "case-insensitive bearer scheme accepted",
			auth:       stubSessionAuthenticator{authCtx: validCtx},
			authHeader: "bearer valid.jwt.token",
			wantStatus: http.StatusOK,
			wantAdmin:  expectedAdminID,
		},
		{
			name:       "missing authorization header",
			auth:       stubSessionAuthenticator{authCtx: validCtx},
			authHeader: "",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "non-bearer scheme rejected",
			auth:       stubSessionAuthenticator{authCtx: validCtx},
			authHeader: "Basic dXNlcjpwYXNz",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "extra spaces in header rejected",
			auth:       stubSessionAuthenticator{authCtx: validCtx},
			authHeader: "Bearer token extra",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "oversized authorization header rejected",
			auth:       stubSessionAuthenticator{authCtx: validCtx},
			authHeader: "Bearer " + strings.Repeat("a", 8200),
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "revoked or invalid session rejected",
			auth:       stubSessionAuthenticator{err: errors.New("revoked")},
			authHeader: "Bearer bad.jwt.token",
			wantStatus: http.StatusUnauthorized,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var gotAdminID string
			var called bool

			protected := middleware.RequireAdminAuth(tc.auth, logger)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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

func TestRequirePermissionAndAnyPermission(t *testing.T) {
	nextOK := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	editorCtx := service.AuthContext{
		UserID:   "22222222-2222-4222-8222-222222222222",
		Username: "editor",
		PermissionSet: map[string]struct{}{
			"projects:read":   {},
			"projects:update": {},
		},
	}

	superCtx := service.AuthContext{
		UserID:       "11111111-1111-4111-8111-111111111111",
		Username:     "brian",
		IsSuperAdmin: true,
	}

	t.Run("missing auth context returns 401", func(t *testing.T) {
		rec := httptest.NewRecorder()
		middleware.RequirePermission("projects:read")(nextOK).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/admin/projects", nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", rec.Code)
		}
	})

	t.Run("missing permission returns 403", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodDelete, "/api/admin/projects/1", nil)
		req = req.WithContext(middleware.WithAuthContext(req.Context(), editorCtx))
		rec := httptest.NewRecorder()
		middleware.RequirePermission("projects:delete")(nextOK).ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "forbidden") {
			t.Errorf("expected forbidden error JSON, got %s", rec.Body.String())
		}
	})

	t.Run("matching permission passes", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/admin/projects", nil)
		req = req.WithContext(middleware.WithAuthContext(req.Context(), editorCtx))
		rec := httptest.NewRecorder()
		middleware.RequireAnyPermission("projects:create", "projects:update")(nextOK).ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
	})

	t.Run("super admin bypasses all permission checks", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodDelete, "/api/admin/roles/1", nil)
		req = req.WithContext(middleware.WithAuthContext(req.Context(), superCtx))
		rec := httptest.NewRecorder()
		middleware.RequirePermission("roles:delete")(nextOK).ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
	})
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
