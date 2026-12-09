package handler_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"portfolio-brian-backend/internal/handler"
	"portfolio-brian-backend/internal/middleware"
	"portfolio-brian-backend/internal/repository"
	"portfolio-brian-backend/internal/service"
)

type stubRBACSvc struct {
	roleDetail repository.RoleDetailRow
	userResp   service.AdminUserResponse
	err        error
}

func (s *stubRBACSvc) ListPermissions(ctx context.Context, limit, offset int) ([]repository.Permission, int, error) {
	return []repository.Permission{{ID: "p1", Code: "projects:read"}}, 1, s.err
}
func (s *stubRBACSvc) ListRoles(ctx context.Context, limit, offset int) ([]repository.RoleSummaryRow, int, error) {
	return []repository.RoleSummaryRow{s.roleDetail.RoleSummaryRow}, 1, s.err
}
func (s *stubRBACSvc) GetRole(ctx context.Context, id string) (repository.RoleDetailRow, error) {
	return s.roleDetail, s.err
}
func (s *stubRBACSvc) CreateRole(ctx context.Context, actor service.AuthContext, clientIP string, input service.CreateRoleInput) (repository.RoleDetailRow, error) {
	return s.roleDetail, s.err
}
func (s *stubRBACSvc) UpdateRole(ctx context.Context, actor service.AuthContext, clientIP, id string, input service.UpdateRoleInput) (repository.RoleDetailRow, error) {
	return s.roleDetail, s.err
}
func (s *stubRBACSvc) UpdateRolePermissions(ctx context.Context, actor service.AuthContext, clientIP, id string, input service.UpdateRolePermissionsInput) (repository.RoleDetailRow, error) {
	return s.roleDetail, s.err
}
func (s *stubRBACSvc) DeleteRole(ctx context.Context, actor service.AuthContext, clientIP, id string) error {
	return s.err
}
func (s *stubRBACSvc) ListUsers(ctx context.Context, filter service.AdminUserFilter) ([]service.AdminUserResponse, int, error) {
	return []service.AdminUserResponse{s.userResp}, 1, s.err
}
func (s *stubRBACSvc) GetUser(ctx context.Context, id string) (service.AdminUserResponse, error) {
	return s.userResp, s.err
}
func (s *stubRBACSvc) CreateUser(ctx context.Context, actor service.AuthContext, clientIP string, input service.CreateAdminUserInput) (service.AdminUserResponse, error) {
	return s.userResp, s.err
}
func (s *stubRBACSvc) UpdateUser(ctx context.Context, actor service.AuthContext, clientIP, id string, input service.UpdateAdminUserInput) (service.AdminUserResponse, error) {
	return s.userResp, s.err
}
func (s *stubRBACSvc) ResetUserPassword(ctx context.Context, actor service.AuthContext, clientIP, id string, input service.ResetAdminPasswordInput) error {
	return s.err
}
func (s *stubRBACSvc) DeleteUser(ctx context.Context, actor service.AuthContext, clientIP, id string) error {
	return s.err
}

type stubMenuSvc struct {
	nav   []service.AdminNavigationNode
	nodes []service.AdminMenuConfigNode
	node  service.AdminMenuConfigNode
	err   error
}

func (s *stubMenuSvc) GetNavigation(ctx context.Context, authCtx service.AuthContext) ([]service.AdminNavigationNode, error) {
	return s.nav, s.err
}
func (s *stubMenuSvc) ListMenus(ctx context.Context) ([]service.AdminMenuConfigNode, int, error) {
	return s.nodes, len(s.nodes), s.err
}
func (s *stubMenuSvc) GetMenu(ctx context.Context, id string) (service.AdminMenuConfigNode, error) {
	return s.node, s.err
}
func (s *stubMenuSvc) CreateMenu(ctx context.Context, actor service.AuthContext, clientIP string, input service.CreateAdminMenuInput) (service.AdminMenuConfigNode, error) {
	return s.node, s.err
}
func (s *stubMenuSvc) UpdateMenu(ctx context.Context, actor service.AuthContext, clientIP, id string, input service.UpdateAdminMenuInput) (service.AdminMenuConfigNode, error) {
	return s.node, s.err
}
func (s *stubMenuSvc) ReorderMenus(ctx context.Context, actor service.AuthContext, clientIP string, inputs []service.ReorderMenuItemInput) error {
	return s.err
}
func (s *stubMenuSvc) DeleteMenu(ctx context.Context, actor service.AuthContext, clientIP, id string) error {
	return s.err
}
func (s *stubMenuSvc) ResetDefaults(ctx context.Context, actor service.AuthContext, clientIP string) ([]service.AdminMenuConfigNode, error) {
	return s.nodes, s.err
}

type stubOverviewSvc struct {
	counts repository.OverviewCounts
	err    error
}

func (s stubOverviewSvc) GetOverview(ctx context.Context, authCtx service.AuthContext) (repository.OverviewCounts, error) {
	return s.counts, s.err
}

func TestRBACMenuAndOverviewHandlers(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	actor := service.AuthContext{UserID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", Username: "brian", IsSuperAdmin: true}
	withActor := func(req *http.Request) *http.Request {
		return req.WithContext(middleware.WithAuthContext(req.Context(), actor))
	}

	rbacH := handler.NewRBACHandler(&stubRBACSvc{
		roleDetail: repository.RoleDetailRow{
			RoleSummaryRow:  repository.RoleSummaryRow{ID: "r1", Code: "editor", Name: "Editor"},
			PermissionCodes: []string{"projects:read"},
		},
	}, logger)

	t.Run("DisallowUnknownFields enforced on role create", func(t *testing.T) {
		req := withActor(httptest.NewRequest(http.MethodPost, "/api/admin/roles",
			strings.NewReader(`{"code":"editor","name":"Editor","is_system":true}`)))
		rec := httptest.NewRecorder()
		rbacH.CreateRole(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("ConflictError maps to 409", func(t *testing.T) {
		conflictH := handler.NewRBACHandler(&stubRBACSvc{
			err: service.ConflictError{Message: "cannot delete your own account"},
		}, logger)
		req := withActor(httptest.NewRequest(http.MethodDelete, "/api/admin/users/a", nil))
		rec := httptest.NewRecorder()
		conflictH.DeleteUser(rec, req)
		if rec.Code != http.StatusConflict {
			t.Fatalf("status = %d, want 409", rec.Code)
		}
	})

	menuH := handler.NewMenuHandler(&stubMenuSvc{
		nav: []service.AdminNavigationNode{{ID: "m1", MenuKey: "dashboard", Label: "Ringkasan"}},
	}, logger)

	t.Run("GetNavigation returns { data: { items: [...] } }", func(t *testing.T) {
		req := withActor(httptest.NewRequest(http.MethodGet, "/api/admin/navigation", nil))
		rec := httptest.NewRecorder()
		menuH.GetNavigation(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"items"`) {
			t.Fatalf("unexpected GetNavigation response (%d): %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("OverviewHandler returns scoped counts", func(t *testing.T) {
		val := 5
		ovH := handler.NewOverviewHandler(stubOverviewSvc{
			counts: repository.OverviewCounts{ProjectsTotal: &val},
		}, logger)
		req := withActor(httptest.NewRequest(http.MethodGet, "/api/admin/overview", nil))
		rec := httptest.NewRecorder()
		ovH.GetOverview(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"projects_total":5`) {
			t.Fatalf("unexpected GetOverview response (%d): %s", rec.Code, rec.Body.String())
		}
	})
}
