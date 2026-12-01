package handler_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"portfolio-brian-backend/internal/handler"
	"portfolio-brian-backend/internal/middleware"
	"portfolio-brian-backend/internal/service"
)

type stubAuthService struct {
	loginRes service.LoginResult
	loginErr error
	profile  service.AdminProfile
	profErr  error
}

func (s stubAuthService) Login(ctx context.Context, username, password string) (service.LoginResult, error) {
	return s.loginRes, s.loginErr
}

func (s stubAuthService) GetProfile(ctx context.Context, adminID string) (service.AdminProfile, error) {
	return s.profile, s.profErr
}

func TestAuthHandlerLogin(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	now := time.Now().UTC()

	validSvc := stubAuthService{
		loginRes: service.LoginResult{
			AccessToken: "header.payload.signature",
			TokenType:   "Bearer",
			ExpiresAt:   now.Add(24 * time.Hour),
			Admin: service.AdminProfile{
				ID:        "11111111-1111-1111-1111-111111111111",
				Username:  "brian",
				CreatedAt: now,
				UpdatedAt: now,
			},
		},
	}

	tests := []struct {
		name       string
		svc        handler.AuthService
		body       string
		wantStatus int
		wantErrMsg string
	}{
		{
			name:       "valid login returns token without password fields",
			svc:        validSvc,
			body:       `{"username":"brian","password":"StrongPassword#2026"}`,
			wantStatus: http.StatusOK,
		},
		{
			name:       "unknown JSON field rejected",
			svc:        validSvc,
			body:       `{"username":"brian","password":"StrongPassword#2026","role":"superadmin"}`,
			wantStatus: http.StatusBadRequest,
			wantErrMsg: "invalid request body",
		},
		{
			name:       "trailing JSON data rejected",
			svc:        validSvc,
			body:       `{"username":"brian","password":"StrongPassword#2026"}{"extra":1}`,
			wantStatus: http.StatusBadRequest,
			wantErrMsg: "invalid request body",
		},
		{
			name:       "missing password rejected",
			svc:        validSvc,
			body:       `{"username":"brian","password":""}`,
			wantStatus: http.StatusBadRequest,
			wantErrMsg: "invalid request body",
		},
		{
			name:       "oversized body returns 413",
			svc:        validSvc,
			body:       `{"username":"brian","password":"` + strings.Repeat("a", 5000) + `"}`,
			wantStatus: http.StatusRequestEntityTooLarge,
			wantErrMsg: "request body too large",
		},
		{
			name:       "invalid credentials returns generic 401",
			svc:        stubAuthService{loginErr: service.ErrInvalidCredentials},
			body:       `{"username":"brian","password":"wrong"}`,
			wantStatus: http.StatusUnauthorized,
			wantErrMsg: "invalid username or password",
		},
		{
			name:       "unexpected service error returns generic 500",
			svc:        stubAuthService{loginErr: errors.New("db connection reset")},
			body:       `{"username":"brian","password":"StrongPassword#2026"}`,
			wantStatus: http.StatusInternalServerError,
			wantErrMsg: "internal server error",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := handler.NewAuthHandler(tc.svc, logger)
			req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()

			h.Login(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tc.wantStatus, rec.Body.String())
			}

			raw := rec.Body.String()
			if strings.Contains(raw, "password_hash") || strings.Contains(raw, "db connection reset") {
				t.Fatalf("response leaked sensitive field: %s", raw)
			}

			if tc.wantStatus == http.StatusOK {
				if strings.Contains(raw, `"password"`) {
					t.Fatalf("response leaked password field: %s", raw)
				}
				var res service.LoginResult
				if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
					t.Fatalf("unmarshal login response: %v", err)
				}
				if res.AccessToken == "" || res.Admin.Username != "brian" {
					t.Errorf("unexpected login result: %+v", res)
				}
			} else if !strings.Contains(raw, tc.wantErrMsg) {
				t.Errorf("error body = %s, want substring %q", raw, tc.wantErrMsg)
			}
		})
	}
}

func TestAuthHandlerMe(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	now := time.Now().UTC()
	adminID := "11111111-1111-1111-1111-111111111111"

	tests := []struct {
		name       string
		svc        handler.AuthService
		ctxAdminID string
		wantStatus int
	}{
		{
			name: "authenticated admin returns profile",
			svc: stubAuthService{
				profile: service.AdminProfile{
					ID:        adminID,
					Username:  "brian",
					CreatedAt: now,
					UpdatedAt: now,
				},
			},
			ctxAdminID: adminID,
			wantStatus: http.StatusOK,
		},
		{
			name:       "missing admin context returns 401",
			svc:        stubAuthService{},
			ctxAdminID: "",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "deleted admin returns 401",
			svc:        stubAuthService{profErr: service.ErrAdminNotFound},
			ctxAdminID: adminID,
			wantStatus: http.StatusUnauthorized,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := handler.NewAuthHandler(tc.svc, logger)
			req := httptest.NewRequest(http.MethodGet, "/api/admin/me", nil)
			if tc.ctxAdminID != "" {
				req = req.WithContext(middleware.WithAdminID(req.Context(), tc.ctxAdminID))
			}
			rec := httptest.NewRecorder()

			h.Me(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if strings.Contains(rec.Body.String(), "password_hash") {
				t.Fatalf("response leaked password_hash: %s", rec.Body.String())
			}
			if tc.wantStatus == http.StatusOK {
				var resp struct {
					Admin service.AdminProfile `json:"admin"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
					t.Fatalf("unmarshal response: %v", err)
				}
				if resp.Admin.ID != adminID || resp.Admin.Username != "brian" {
					t.Errorf("unexpected admin profile: %+v", resp.Admin)
				}
			}
		})
	}
}
