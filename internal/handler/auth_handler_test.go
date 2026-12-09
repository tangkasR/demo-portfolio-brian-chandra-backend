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
	loginRes  service.LoginResult
	loginErr  error
	profile   service.AdminProfile
	roles     []service.AdminRoleSummary
	perms     []string
	profErr   error
	logoutErr error
}

func (s stubAuthService) Login(ctx context.Context, username, password string) (service.LoginResult, error) {
	return s.loginRes, s.loginErr
}

func (s stubAuthService) GetProfile(ctx context.Context, adminID string) (service.AdminProfile, []service.AdminRoleSummary, []string, error) {
	return s.profile, s.roles, s.perms, s.profErr
}

func (s stubAuthService) Logout(ctx context.Context, adminID string) error {
	return s.logoutErr
}

type stubNavProvider struct {
	menus []service.AdminNavigationNode
	err   error
}

func (s stubNavProvider) GetNavigation(ctx context.Context, authCtx service.AuthContext) ([]service.AdminNavigationNode, error) {
	return s.menus, s.err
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
				ID:           "11111111-1111-1111-1111-111111111111",
				Username:     "brian",
				IsActive:     true,
				IsSuperAdmin: true,
				Role:         "super_admin",
				Roles:        []service.AdminRoleSummary{{ID: "r1", Code: "super_admin", Name: "Super Admin", IsSystem: true}},
				CreatedAt:    now,
				UpdatedAt:    now,
			},
			Roles:       []service.AdminRoleSummary{{ID: "r1", Code: "super_admin", Name: "Super Admin", IsSystem: true}},
			Permissions: []string{"*"},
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
			name:       "disabled account returns 401 account is disabled",
			svc:        stubAuthService{loginErr: service.ErrAccountDisabled},
			body:       `{"username":"brian","password":"StrongPassword#2026"}`,
			wantStatus: http.StatusUnauthorized,
			wantErrMsg: "account is disabled",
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
			h := handler.NewAuthHandler(tc.svc, stubNavProvider{}, logger)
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
				if res.AccessToken == "" || res.Admin.Username != "brian" || len(res.Permissions) != 1 || res.Permissions[0] != "*" {
					t.Errorf("unexpected login result: %+v", res)
				}
			} else if !strings.Contains(raw, tc.wantErrMsg) {
				t.Errorf("error body = %s, want substring %q", raw, tc.wantErrMsg)
			}
		})
	}
}

func TestAuthHandlerMeAndLogout(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	now := time.Now().UTC()
	adminID := "11111111-1111-1111-1111-111111111111"

	nav := stubNavProvider{
		menus: []service.AdminNavigationNode{
			{ID: "m1", MenuKey: "dashboard", Label: "Ringkasan", IconKey: "layout-dashboard", MenuType: "item", SortOrder: 10, Children: []service.AdminNavigationNode{}},
		},
	}

	tests := []struct {
		name       string
		svc        handler.AuthService
		ctxAdminID string
		wantStatus int
	}{
		{
			name: "authenticated admin returns profile, roles, permissions, and menus",
			svc: stubAuthService{
				profile: service.AdminProfile{
					ID:           adminID,
					Username:     "brian",
					IsActive:     true,
					IsSuperAdmin: true,
					Role:         "super_admin",
					Roles:        []service.AdminRoleSummary{{ID: "r1", Code: "super_admin", Name: "Super Admin", IsSystem: true}},
					CreatedAt:    now,
					UpdatedAt:    now,
				},
				roles: []service.AdminRoleSummary{{ID: "r1", Code: "super_admin", Name: "Super Admin", IsSystem: true}},
				perms: []string{"*"},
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
			name:       "deleted or disabled admin returns 401",
			svc:        stubAuthService{profErr: service.ErrSessionInvalid},
			ctxAdminID: adminID,
			wantStatus: http.StatusUnauthorized,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := handler.NewAuthHandler(tc.svc, nav, logger)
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
					Admin       service.AdminProfile          `json:"admin"`
					Roles       []service.AdminRoleSummary    `json:"roles"`
					Permissions []string                      `json:"permissions"`
					Menus       []service.AdminNavigationNode `json:"menus"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
					t.Fatalf("unmarshal response: %v", err)
				}
				if resp.Admin.ID != adminID || resp.Admin.Username != "brian" || len(resp.Menus) != 1 || len(resp.Permissions) != 1 {
					t.Errorf("unexpected /me response: %+v", resp)
				}
			}
		})
	}

	t.Run("logout returns 200 data.logged_out true", func(t *testing.T) {
		h := handler.NewAuthHandler(stubAuthService{}, nav, logger)
		req := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
		req = req.WithContext(middleware.WithAdminID(req.Context(), adminID))
		rec := httptest.NewRecorder()

		h.Logout(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"logged_out":true`) {
			t.Errorf("unexpected logout body: %s", rec.Body.String())
		}
	})
}
