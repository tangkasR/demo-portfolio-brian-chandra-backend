package service_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"portfolio-brian-backend/internal/repository"
	"portfolio-brian-backend/internal/service"
)

type stubMenuRepo struct {
	menus     map[string]repository.AdminMenu
	rolesMap  map[string][]repository.AdminMenuRoleRef
	reordered []repository.MenuReorderItem
}

func newStubMenuRepo() *stubMenuRepo {
	now := time.Now().UTC()
	grpID := "11111111-1111-4111-8111-111111111111"
	dashID := "22222222-2222-4222-8222-222222222222"
	projID := "33333333-3333-4333-8333-333333333333"
	usersID := "44444444-4444-4444-8444-444444444444"
	extID := "55555555-5555-4555-8555-555555555555"

	dashPerm := "dashboard:read"
	projPerm := "projects:read"
	usersPerm := "users:read"

	dashPath := "/dashboard"
	projPath := "/dashboard/projects"
	usersPath := "/dashboard/users"
	extURL := "https://drive.google.com/drive/folders/1"

	return &stubMenuRepo{
		menus: map[string]repository.AdminMenu{
			dashID: {
				ID:                     dashID,
				MenuKey:                "dashboard",
				Label:                  "Ringkasan",
				IconKey:                "layout-dashboard",
				MenuType:               "item",
				RoutePath:              &dashPath,
				RequiredPermissionCode: &dashPerm,
				SortOrder:              10,
				IsVisible:              true,
				IsSystem:               true,
				CreatedAt:              now,
			},
			projID: {
				ID:                     projID,
				MenuKey:                "projects",
				Label:                  "Proyek & Media",
				IconKey:                "folder-kanban",
				MenuType:               "item",
				RoutePath:              &projPath,
				RequiredPermissionCode: &projPerm,
				SortOrder:              20,
				IsVisible:              true,
				IsSystem:               true,
				CreatedAt:              now,
			},
			grpID: {
				ID:        grpID,
				MenuKey:   "access_control",
				Label:     "Akses & Pengaturan",
				IconKey:   "sliders-horizontal",
				MenuType:  "group",
				SortOrder: 90,
				IsVisible: true,
				IsSystem:  true,
				CreatedAt: now,
			},
			usersID: {
				ID:                     usersID,
				ParentID:               &grpID,
				MenuKey:                "rbac_users",
				Label:                  "Pengguna Admin",
				IconKey:                "users",
				MenuType:               "item",
				RoutePath:              &usersPath,
				RequiredPermissionCode: &usersPerm,
				SortOrder:              10,
				IsVisible:              true,
				IsSystem:               true,
				CreatedAt:              now,
			},
			extID: {
				ID:           extID,
				MenuKey:      "drive_raw",
				Label:        "Arsip RAW",
				IconKey:      "external-link",
				MenuType:     "external",
				RoutePath:    &extURL,
				OpenInNewTab: true,
				SortOrder:    85,
				IsVisible:    true,
				IsSystem:     false,
				CreatedAt:    now,
			},
		},
		rolesMap: map[string][]repository.AdminMenuRoleRef{
			extID: {{ID: "role-editor", Code: "content_editor", Name: "Editor Konten"}},
		},
	}
}

func (r *stubMenuRepo) ListAllMenus(ctx context.Context, visibleOnly bool) ([]repository.AdminMenu, error) {
	out := make([]repository.AdminMenu, 0, len(r.menus))
	for _, m := range r.menus {
		if visibleOnly && !m.IsVisible {
			continue
		}
		out = append(out, m)
	}
	return out, nil
}

func (r *stubMenuRepo) ListMenuRolesMap(ctx context.Context) (map[string][]repository.AdminMenuRoleRef, error) {
	return r.rolesMap, nil
}

func (r *stubMenuRepo) GetMenuByID(ctx context.Context, id string) (repository.AdminMenu, []repository.AdminMenuRoleRef, error) {
	m, ok := r.menus[id]
	if !ok {
		return repository.AdminMenu{}, nil, repository.ErrNotFound
	}
	return m, r.rolesMap[id], nil
}

func (r *stubMenuRepo) CreateMenu(ctx context.Context, m repository.AdminMenu, roleIDs []string) (repository.AdminMenu, []repository.AdminMenuRoleRef, error) {
	m.ID = "66666666-6666-4666-8666-666666666666"
	r.menus[m.ID] = m
	return m, nil, nil
}

func (r *stubMenuRepo) UpdateMenu(ctx context.Context, m repository.AdminMenu, replaceRoles bool, roleIDs []string) (repository.AdminMenu, []repository.AdminMenuRoleRef, error) {
	cur, ok := r.menus[m.ID]
	if !ok {
		return repository.AdminMenu{}, nil, repository.ErrNotFound
	}
	cur.ParentID = m.ParentID
	cur.Label = m.Label
	cur.IconKey = m.IconKey
	cur.SortOrder = m.SortOrder
	cur.IsVisible = m.IsVisible
	r.menus[m.ID] = cur
	return cur, nil, nil
}

func (r *stubMenuRepo) ReorderMenus(ctx context.Context, items []repository.MenuReorderItem) error {
	r.reordered = items
	return nil
}

func (r *stubMenuRepo) DeleteMenu(ctx context.Context, id string) error {
	m, ok := r.menus[id]
	if !ok {
		return repository.ErrNotFound
	}
	if m.IsSystem {
		return repository.ErrSystemMenuProtected
	}
	delete(r.menus, id)
	return nil
}

func (r *stubMenuRepo) ResetSystemMenuDefaults(ctx context.Context) error {
	return nil
}

type stubMenuCatalog struct{}

func (c stubMenuCatalog) PermissionCodeExists(ctx context.Context, code string) (bool, error) {
	return code == "projects:read" || code == "users:read" || code == "dashboard:read", nil
}
func (c stubMenuCatalog) ValidateRoleIDsExist(ctx context.Context, roleIDs []string) ([]repository.RoleSummary, error) {
	out := make([]repository.RoleSummary, 0, len(roleIDs))
	for _, id := range roleIDs {
		out = append(out, repository.RoleSummary{ID: id, Code: "custom", Name: "Custom"})
	}
	return out, nil
}
func (c stubMenuCatalog) CreateAuditLog(ctx context.Context, entry repository.AuditLogEntry) error {
	return nil
}

func TestMenuServiceNavigationFilteringAndHierarchyConstraints(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	repo := newStubMenuRepo()
	svc, err := service.NewMenuService(repo, stubMenuCatalog{}, logger)
	if err != nil {
		t.Fatalf("NewMenuService: %v", err)
	}

	t.Run("filters permissions and menu_roles and prunes empty group headers", func(t *testing.T) {
		editor := service.AuthContext{
			UserID:  "user-editor",
			RoleIDs: []string{"role-editor"},
			PermissionSet: map[string]struct{}{
				"dashboard:read": {},
				"projects:read":  {},
			},
		}

		nav, err := svc.GetNavigation(context.Background(), editor)
		if err != nil {
			t.Fatalf("GetNavigation() error: %v", err)
		}
		// Should include dashboard, projects, drive_raw (matched role-editor), and prune access_control (since rbac_users hidden).
		if len(nav) != 3 {
			t.Fatalf("expected 3 visible root nodes (group pruned), got %d: %+v", len(nav), nav)
		}
		for _, node := range nav {
			if node.MenuKey == "access_control" {
				t.Error("expected empty access_control group to be pruned")
			}
		}

		viewer := service.AuthContext{
			UserID:  "user-viewer",
			RoleIDs: []string{"role-viewer"},
			PermissionSet: map[string]struct{}{
				"dashboard:read": {},
			},
		}
		navViewer, err := svc.GetNavigation(context.Background(), viewer)
		if err != nil {
			t.Fatalf("GetNavigation(viewer) error: %v", err)
		}
		if len(navViewer) != 1 || navViewer[0].MenuKey != "dashboard" {
			t.Errorf("expected only dashboard for viewer, got %+v", navViewer)
		}
	})

	t.Run("rejects unknown icon_key and group under parent", func(t *testing.T) {
		actor := service.AuthContext{UserID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", IsSuperAdmin: true}
		var valErr service.ValidationError

		_, err := svc.CreateMenu(context.Background(), actor, "127.0.0.1", service.CreateAdminMenuInput{
			MenuKey:   "bad_icon",
			Label:     "Bad",
			IconKey:   "<script>",
			MenuType:  "item",
			RoutePath: ptrStr("/dashboard/bad"),
		})
		if !errors.As(err, &valErr) {
			t.Fatalf("expected ValidationError for unknown icon_key, got %v", err)
		}

		grpID := "11111111-1111-4111-8111-111111111111"
		_, err = svc.CreateMenu(context.Background(), actor, "127.0.0.1", service.CreateAdminMenuInput{
			MenuKey:  "nested_group",
			ParentID: &grpID,
			Label:    "Nested Group",
			IconKey:  "folder",
			MenuType: "group",
		})
		if !errors.As(err, &valErr) {
			t.Fatalf("expected ValidationError for group with parent_id, got %v", err)
		}
	})

	t.Run("rejects cycles and depth > 2 in ReorderMenus and protects system menu delete", func(t *testing.T) {
		actor := service.AuthContext{UserID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", IsSuperAdmin: true}
		grpID := "11111111-1111-4111-8111-111111111111"
		dashID := "22222222-2222-4222-8222-222222222222"
		projID := "33333333-3333-4333-8333-333333333333"
		usersID := "44444444-4444-4444-8444-444444444444"

		// Depth > 2: nesting projID under usersID (which is already child of grpID)
		var valErr service.ValidationError
		err := svc.ReorderMenus(context.Background(), actor, "127.0.0.1", []service.ReorderMenuItemInput{
			{ID: projID, ParentID: &usersID, SortOrder: 10},
		})
		if !errors.As(err, &valErr) {
			t.Fatalf("expected ValidationError for depth > 2 in reorder, got %v", err)
		}

		// Cycle: projID -> dashID and dashID -> projID
		err = svc.ReorderMenus(context.Background(), actor, "127.0.0.1", []service.ReorderMenuItemInput{
			{ID: projID, ParentID: &dashID, SortOrder: 10},
			{ID: dashID, ParentID: &projID, SortOrder: 20},
		})
		if !errors.As(err, &valErr) {
			t.Fatalf("expected ValidationError for cycle in reorder, got %v", err)
		}

		// Valid reorder: move projID under grpID
		if err := svc.ReorderMenus(context.Background(), actor, "127.0.0.1", []service.ReorderMenuItemInput{
			{ID: projID, ParentID: &grpID, SortOrder: 5},
		}); err != nil {
			t.Fatalf("expected valid reorder to succeed, got %v", err)
		}

		// Delete system menu blocked with 409 Conflict
		if err := svc.DeleteMenu(context.Background(), actor, "127.0.0.1", grpID); !errors.Is(err, service.ErrConflict) {
			t.Fatalf("expected ConflictError deleting system menu, got %v", err)
		}
	})
}
