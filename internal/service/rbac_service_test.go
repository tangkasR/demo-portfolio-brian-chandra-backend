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

type stubRBACRepo struct {
	permissions []repository.Permission
	roles       map[string]repository.RoleDetailRow
	users       map[string]repository.AdminUserWithRoles
	auditLogs   []repository.AuditLogEntry

	deleteRoleErr error
	updateUserErr error
	deleteUserErr error
	lastBumpTV    bool
}

func newStubRBACRepo() *stubRBACRepo {
	now := time.Now().UTC()
	return &stubRBACRepo{
		permissions: []repository.Permission{
			{ID: "p1", Code: "projects:read", Resource: "projects", Action: "read", Label: "Read Projects"},
			{ID: "p2", Code: "projects:update", Resource: "projects", Action: "update", Label: "Update Projects"},
			{ID: "p3", Code: "roles:update", Resource: "roles", Action: "update", Label: "Update Roles"},
		},
		roles: map[string]repository.RoleDetailRow{
			"11111111-1111-4111-8111-111111111111": {
				RoleSummaryRow: repository.RoleSummaryRow{
					ID:        "11111111-1111-4111-8111-111111111111",
					Code:      "super_admin",
					Name:      "Super Admin",
					IsSystem:  true,
					IsActive:  true,
					CreatedAt: now,
					UpdatedAt: now,
				},
				PermissionCodes: []string{"projects:read", "projects:update", "roles:update"},
			},
			"22222222-2222-4222-8222-222222222222": {
				RoleSummaryRow: repository.RoleSummaryRow{
					ID:        "22222222-2222-4222-8222-222222222222",
					Code:      "content_editor",
					Name:      "Editor Konten",
					IsSystem:  false,
					IsActive:  true,
					CreatedAt: now,
					UpdatedAt: now,
				},
				PermissionCodes: []string{"projects:read", "roles:update"},
			},
		},
		users: map[string]repository.AdminUserWithRoles{
			"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa": {
				User: repository.AdminUser{
					ID:           "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
					Username:     "brian",
					IsActive:     true,
					IsSuperAdmin: true,
					TokenVersion: 1,
					CreatedAt:    now,
					UpdatedAt:    now,
				},
				Roles: []repository.RoleSummary{
					{ID: "11111111-1111-4111-8111-111111111111", Code: "super_admin", Name: "Super Admin", IsSystem: true, IsActive: true},
				},
			},
			"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb": {
				User: repository.AdminUser{
					ID:           "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
					Username:     "editor1",
					IsActive:     true,
					IsSuperAdmin: false,
					TokenVersion: 1,
					CreatedAt:    now,
					UpdatedAt:    now,
				},
				Roles: []repository.RoleSummary{
					{ID: "22222222-2222-4222-8222-222222222222", Code: "content_editor", Name: "Editor Konten", IsSystem: false, IsActive: true},
				},
			},
		},
	}
}

func (r *stubRBACRepo) ListPermissions(ctx context.Context, limit, offset int) ([]repository.Permission, int, error) {
	return r.permissions, len(r.permissions), nil
}

func (r *stubRBACRepo) ResolvePermissionIDsByCodes(ctx context.Context, codes []string) (map[string]string, error) {
	out := make(map[string]string)
	for _, p := range r.permissions {
		for _, c := range codes {
			if p.Code == c {
				out[c] = p.ID
			}
		}
	}
	return out, nil
}

func (r *stubRBACRepo) ListRoles(ctx context.Context, limit, offset int) ([]repository.RoleSummaryRow, int, error) {
	out := make([]repository.RoleSummaryRow, 0, len(r.roles))
	for _, role := range r.roles {
		out = append(out, role.RoleSummaryRow)
	}
	return out, len(out), nil
}

func (r *stubRBACRepo) GetRoleByID(ctx context.Context, id string) (repository.RoleDetailRow, error) {
	role, ok := r.roles[id]
	if !ok {
		return repository.RoleDetailRow{}, repository.ErrNotFound
	}
	return role, nil
}

func (r *stubRBACRepo) CreateRole(ctx context.Context, role repository.RoleSummaryRow, permissionIDs []string) (repository.RoleDetailRow, error) {
	for _, existing := range r.roles {
		if existing.Code == role.Code {
			return repository.RoleDetailRow{}, repository.ErrConflict
		}
	}
	id := "33333333-3333-4333-8333-333333333333"
	role.ID = id
	role.PermissionCount = len(permissionIDs)
	detail := repository.RoleDetailRow{RoleSummaryRow: role, PermissionCodes: make([]string, 0)}
	r.roles[id] = detail
	return detail, nil
}

func (r *stubRBACRepo) UpdateRole(ctx context.Context, role repository.RoleSummaryRow, replacePerms bool, permissionIDs []string) (repository.RoleDetailRow, error) {
	existing, ok := r.roles[role.ID]
	if !ok {
		return repository.RoleDetailRow{}, repository.ErrNotFound
	}
	existing.Name = role.Name
	existing.Description = role.Description
	existing.IsActive = role.IsActive
	if replacePerms {
		existing.PermissionCount = len(permissionIDs)
	}
	r.roles[role.ID] = existing
	return existing, nil
}

func (r *stubRBACRepo) ReplaceRolePermissions(ctx context.Context, roleID string, permissionIDs []string) (repository.RoleDetailRow, error) {
	existing, ok := r.roles[roleID]
	if !ok {
		return repository.RoleDetailRow{}, repository.ErrNotFound
	}
	existing.PermissionCount = len(permissionIDs)
	r.roles[roleID] = existing
	return existing, nil
}

func (r *stubRBACRepo) DeleteRole(ctx context.Context, id string) error {
	if r.deleteRoleErr != nil {
		return r.deleteRoleErr
	}
	existing, ok := r.roles[id]
	if !ok {
		return repository.ErrNotFound
	}
	if existing.IsSystem {
		return repository.ErrSystemRoleProtected
	}
	delete(r.roles, id)
	return nil
}

func (r *stubRBACRepo) ValidateRoleIDsExist(ctx context.Context, roleIDs []string) ([]repository.RoleSummary, error) {
	out := make([]repository.RoleSummary, 0, len(roleIDs))
	for _, id := range roleIDs {
		role, ok := r.roles[id]
		if ok {
			out = append(out, repository.RoleSummary{
				ID:       role.ID,
				Code:     role.Code,
				Name:     role.Name,
				IsSystem: role.IsSystem,
				IsActive: role.IsActive,
			})
		}
	}
	return out, nil
}

func (r *stubRBACRepo) ListAdminUsers(ctx context.Context, filter repository.AdminUserListFilter) ([]repository.AdminUserWithRoles, int, error) {
	out := make([]repository.AdminUserWithRoles, 0, len(r.users))
	for _, u := range r.users {
		out = append(out, u)
	}
	return out, len(out), nil
}

func (r *stubRBACRepo) GetAdminUserByID(ctx context.Context, id string) (repository.AdminUserWithRoles, error) {
	u, ok := r.users[id]
	if !ok {
		return repository.AdminUserWithRoles{}, repository.ErrNotFound
	}
	return u, nil
}

func (r *stubRBACRepo) CreateAdminUser(ctx context.Context, user repository.AdminUser, roleIDs []string, assignedBy string) (repository.AdminUserWithRoles, error) {
	user.ID = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	row := repository.AdminUserWithRoles{User: user, Roles: make([]repository.RoleSummary, 0)}
	r.users[user.ID] = row
	return row, nil
}

func (r *stubRBACRepo) UpdateAdminUser(ctx context.Context, user repository.AdminUser, replaceRoles bool, roleIDs []string, assignedBy string, bumpTokenVersion bool, targetBecomesSuperAdmin bool) (repository.AdminUserWithRoles, error) {
	r.lastBumpTV = bumpTokenVersion
	if r.updateUserErr != nil {
		return repository.AdminUserWithRoles{}, r.updateUserErr
	}
	cur, ok := r.users[user.ID]
	if !ok {
		return repository.AdminUserWithRoles{}, repository.ErrNotFound
	}
	cur.User.FullName = user.FullName
	cur.User.Email = user.Email
	cur.User.IsActive = user.IsActive
	cur.User.IsSuperAdmin = user.IsSuperAdmin
	r.users[user.ID] = cur
	return cur, nil
}

func (r *stubRBACRepo) ResetAdminPassword(ctx context.Context, userID, passwordHash string) error {
	cur, ok := r.users[userID]
	if !ok {
		return repository.ErrNotFound
	}
	cur.User.PasswordHash = passwordHash
	cur.User.TokenVersion++
	r.users[userID] = cur
	return nil
}

func (r *stubRBACRepo) DeleteAdminUser(ctx context.Context, id string) error {
	if r.deleteUserErr != nil {
		return r.deleteUserErr
	}
	if _, ok := r.users[id]; !ok {
		return repository.ErrNotFound
	}
	delete(r.users, id)
	return nil
}

func (r *stubRBACRepo) CreateAuditLog(ctx context.Context, entry repository.AuditLogEntry) error {
	r.auditLogs = append(r.auditLogs, entry)
	return nil
}

func TestRBACServiceAntiLockoutAndValidation(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	repo := newStubRBACRepo()
	svc, err := service.NewRBACService(repo, logger)
	if err != nil {
		t.Fatalf("NewRBACService: %v", err)
	}

	superActor := service.AuthContext{
		UserID:       "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
		Username:     "brian",
		IsSuperAdmin: true,
	}
	editorActor := service.AuthContext{
		UserID:   "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
		Username: "editor1",
		RoleIDs:  []string{"22222222-2222-4222-8222-222222222222"},
		PermissionSet: map[string]struct{}{
			"roles:update": {},
			"users:create": {},
			"users:update": {},
			"users:delete": {},
		},
	}

	t.Run("rejects unknown permission code on role create", func(t *testing.T) {
		_, err := svc.CreateRole(context.Background(), superActor, "127.0.0.1", service.CreateRoleInput{
			Code:            "custom_role",
			Name:            "Custom Role",
			PermissionCodes: []string{"nonexistent:perm"},
		})
		var valErr service.ValidationError
		if !errors.As(err, &valErr) {
			t.Fatalf("expected ValidationError, got %v", err)
		}
	})

	t.Run("rejects deleting or deactivating system role", func(t *testing.T) {
		err := svc.DeleteRole(context.Background(), superActor, "127.0.0.1", "11111111-1111-4111-8111-111111111111")
		if !errors.Is(err, service.ErrConflict) {
			t.Fatalf("expected ConflictError on system role delete, got %v", err)
		}

		inactive := false
		_, err = svc.UpdateRole(context.Background(), superActor, "127.0.0.1", "11111111-1111-4111-8111-111111111111", service.UpdateRoleInput{
			Name:     "Super Admin",
			IsActive: &inactive,
		})
		if !errors.Is(err, service.ErrConflict) {
			t.Fatalf("expected ConflictError on system role deactivation, got %v", err)
		}
	})

	t.Run("prevents non-super-admin from stripping roles:update from their own active role", func(t *testing.T) {
		_, err := svc.UpdateRolePermissions(context.Background(), editorActor, "127.0.0.1", "22222222-2222-4222-8222-222222222222", service.UpdateRolePermissionsInput{
			PermissionCodes: []string{"projects:read"},
		})
		if !errors.Is(err, service.ErrConflict) {
			t.Fatalf("expected ConflictError when stripping own roles:update, got %v", err)
		}
	})

	t.Run("prevents self delete and self deactivation", func(t *testing.T) {
		if err := svc.DeleteUser(context.Background(), superActor, "127.0.0.1", superActor.UserID); !errors.Is(err, service.ErrConflict) {
			t.Fatalf("expected ConflictError on self delete, got %v", err)
		}

		inactive := false
		if _, err := svc.UpdateUser(context.Background(), superActor, "127.0.0.1", superActor.UserID, service.UpdateAdminUserInput{
			IsActive: &inactive,
		}); !errors.Is(err, service.ErrConflict) {
			t.Fatalf("expected ConflictError on self deactivation, got %v", err)
		}
	})

	t.Run("prevents non-super-admin privilege escalation", func(t *testing.T) {
		isSuper := true
		_, err := svc.CreateUser(context.Background(), editorActor, "127.0.0.1", service.CreateAdminUserInput{
			Username:     "escalate",
			Password:     "StrongPassword#2026",
			IsSuperAdmin: &isSuper,
		})
		if !errors.Is(err, service.ErrForbidden) {
			t.Fatalf("expected ErrForbidden creating super admin, got %v", err)
		}

		_, err = svc.UpdateUser(context.Background(), editorActor, "127.0.0.1", superActor.UserID, service.UpdateAdminUserInput{
			FullName: ptrStr("Hacked"),
		})
		if !errors.Is(err, service.ErrForbidden) {
			t.Fatalf("expected ErrForbidden modifying super admin, got %v", err)
		}
	})

	t.Run("updating user role bumps token_version and maps last-super-admin conflict", func(t *testing.T) {
		roles := []string{"22222222-2222-4222-8222-222222222222"}
		_, err := svc.UpdateUser(context.Background(), superActor, "127.0.0.1", editorActor.UserID, service.UpdateAdminUserInput{
			RoleIDs: &roles,
		})
		if err != nil {
			t.Fatalf("UpdateUser() unexpected error: %v", err)
		}
		if !repo.lastBumpTV {
			t.Error("expected token_version bump when replacing user roles")
		}

		repo.updateUserErr = repository.ErrLastSuperAdmin
		isSuper := false
		_, err = svc.UpdateUser(context.Background(), superActor, "127.0.0.1", superActor.UserID, service.UpdateAdminUserInput{
			IsSuperAdmin: &isSuper,
		})
		if !errors.Is(err, service.ErrConflict) {
			t.Fatalf("expected ConflictError for ErrLastSuperAdmin, got %v", err)
		}
	})
}

func ptrStr(s string) *string {
	return &s
}
