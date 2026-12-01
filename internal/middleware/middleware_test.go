package middleware_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"portfolio-brian-backend/internal/middleware"
)

func TestCORS(t *testing.T) {
	allowed := []string{"https://brianchandra.com", "http://localhost:3000"}
	baseHandler := middleware.CORS(allowed)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	tests := []struct {
		name           string
		method         string
		origin         string
		wantStatus     int
		wantAllowOrig  string
		wantVaryHeader string
	}{
		{
			name:           "allowed origin GET",
			method:         http.MethodGet,
			origin:         "https://brianchandra.com",
			wantStatus:     http.StatusOK,
			wantAllowOrig:  "https://brianchandra.com",
			wantVaryHeader: "Origin",
		},
		{
			name:           "disallowed origin GET",
			method:         http.MethodGet,
			origin:         "https://evil.example",
			wantStatus:     http.StatusOK,
			wantAllowOrig:  "",
			wantVaryHeader: "Origin",
		},
		{
			name:           "allowed origin preflight OPTIONS",
			method:         http.MethodOptions,
			origin:         "http://localhost:3000",
			wantStatus:     http.StatusNoContent,
			wantAllowOrig:  "http://localhost:3000",
			wantVaryHeader: "Origin",
		},
		{
			name:           "disallowed origin preflight OPTIONS",
			method:         http.MethodOptions,
			origin:         "https://evil.example",
			wantStatus:     http.StatusForbidden,
			wantAllowOrig:  "",
			wantVaryHeader: "Origin",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "/health", nil)
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			rec := httptest.NewRecorder()
			baseHandler.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if got := rec.Header().Get("Access-Control-Allow-Origin"); got != tc.wantAllowOrig {
				t.Errorf("Access-Control-Allow-Origin = %q, want %q", got, tc.wantAllowOrig)
			}
			if got := rec.Header().Get("Vary"); got != tc.wantVaryHeader {
				t.Errorf("Vary = %q, want %q", got, tc.wantVaryHeader)
			}
		})
	}
}

func TestSecurityHeaders(t *testing.T) {
	handler := middleware.SecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	wantHeaders := map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
		"Referrer-Policy":        "strict-origin-when-cross-origin",
		"Cache-Control":          "no-store",
	}

	for k, want := range wantHeaders {
		if got := rec.Header().Get(k); got != want {
			t.Errorf("header %s = %q, want %q", k, got, want)
		}
	}
}

func TestRecoverDoesNotLeakPanicDetails(t *testing.T) {
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))

	handler := middleware.Recover(logger)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("sensitive internal stack detail")
	}))

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, "sensitive internal stack detail") {
		t.Fatalf("response leaked panic details: %s", body)
	}
	if !strings.Contains(body, `"error":"internal server error"`) {
		t.Fatalf("unexpected error body: %s", body)
	}
}

func TestTimeout(t *testing.T) {
	t.Run("sets bounded deadline on request context", func(t *testing.T) {
		var hasDeadline bool
		var remaining time.Duration

		handler := middleware.Timeout(2 * time.Second)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var deadline time.Time
			deadline, hasDeadline = r.Context().Deadline()
			if hasDeadline {
				remaining = time.Until(deadline)
			}
			w.WriteHeader(http.StatusOK)
		}))

		req := httptest.NewRequest(http.MethodGet, "/health", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if !hasDeadline {
			t.Fatal("expected request context to have a deadline")
		}
		if remaining <= 0 || remaining > 2*time.Second {
			t.Fatalf("remaining deadline = %v, want (0, 2s]", remaining)
		}
	})

	t.Run("non-positive timeout passes through without setting deadline", func(t *testing.T) {
		var hasDeadline bool

		handler := middleware.Timeout(0)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, hasDeadline = r.Context().Deadline()
			w.WriteHeader(http.StatusOK)
		}))

		req := httptest.NewRequest(http.MethodGet, "/health", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if hasDeadline {
			t.Fatal("expected request context to have no deadline when timeout <= 0")
		}
	})
}
