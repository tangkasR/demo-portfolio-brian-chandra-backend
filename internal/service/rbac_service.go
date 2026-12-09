package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"portfolio-brian-backend/internal/repository"
)

var (
	roleCodeRegex = regexp.MustCompile(`^[a-z][a-z0-9_]{1,62}$`)
	usernameRegex = regexp.MustCompile(`^[a-zA-Z0-9._-]{3,80}$`)
)

// RBACRepository defines persistence operations needed by RBACService.
type RBACRepository interface {
	ListPermissions(ctx context.Context, limit, offset int) ([]repository.Permission, int, error)
	ResolvePermissionIDsByCodes(ctx context.Context, codes []string) (map[string]string, error)
	ListRoles(ctx context.Context, limit, offset int) ([]repository.RoleSummaryRow, int, error)
	GetRoleByID(ctx context.Context, id string) (repository.RoleDetailRow, error)
	CreateRole(ctx context.Context, role repository.RoleSummaryRow, permissionIDs []string) (repository.RoleDetailRow, error)
	UpdateRole(ctx context.Context, role repository.RoleSummaryRow, replacePerms bool, permissionIDs []string) (repository.RoleDetailRow, error)
	ReplaceRolePermissions(ctx context.Context, roleID string, permissionIDs []string) (repository.RoleDetailRow, error)
	DeleteRole(ctx context.Context, id string) error
	ValidateRoleIDsExist(ctx context.Context, roleIDs []string) ([]repository.RoleSummary, error)
	ListAdminUsers(ctx context.Context, filter repository.AdminUserListFilter) ([]repository.AdminUserWithRoles, int, error)
	GetAdminUserByID(ctx context.Context, id string) (repository.AdminUserWithRoles, error)
	CreateAdminUser(ctx context.Context, user repository.AdminUser, roleIDs []string, assignedBy string) (repository.AdminUserWithRoles, error)
	UpdateAdminUser(ctx context.Context, user repository.AdminUser, replaceRoles bool, roleIDs []string, assignedBy string, bumpTokenVersion bool, targetBecomesSuperAdmin bool) (repository.AdminUserWithRoles, error)
	ResetAdminPassword(ctx context.Context, userID, passwordHash string) error
	DeleteAdminUser(ctx context.Context, id string) error
	CreateAuditLog(ctx context.Context, entry repository.AuditLogEntry) error
}

// CreateRoleInput holds validated inputs for creating a role.
type CreateRoleInput struct {
	Code            string   `json:"code"`
	Name            string   `json:"name"`
	Description     *string  `json:"description"`
	IsActive        *bool    `json:"is_active"`
	PermissionCodes []string `json:"permission_codes"`
}

// UpdateRoleInput holds inputs for updating a role and optionally its permission codes.
type UpdateRoleInput struct {
	Name            string    `json:"name"`
	Description     *string   `json:"description"`
	IsActive        *bool     `json:"is_active"`
	PermissionCodes *[]string `json:"permission_codes"`
}

// UpdateRolePermissionsInput holds the full replacement list of permission codes for a role.
type UpdateRolePermissionsInput struct {
	PermissionCodes []string `json:"permission_codes"`
}

// AdminUserResponse is the JSON DTO returned by admin user management endpoints.
type AdminUserResponse struct {
	ID           string             `json:"id"`
	Username     string             `json:"username"`
	FullName     *string            `json:"full_name"`
	Email        *string            `json:"email"`
	IsActive     bool               `json:"is_active"`
	IsSuperAdmin bool               `json:"is_super_admin"`
	Roles        []AdminRoleSummary `json:"roles"`
	LastLoginAt  *time.Time         `json:"last_login_at"`
	CreatedAt    time.Time          `json:"created_at"`
	UpdatedAt    time.Time          `json:"updated_at"`
}

// AdminUserFilter defines query parameters for listing admin users.
type AdminUserFilter struct {
	Search   string
	IsActive *bool
	Limit    int
	Offset   int
}

// CreateAdminUserInput holds inputs for POST /api/admin/users.
type CreateAdminUserInput struct {
	Username     string   `json:"username"`
	Password     string   `json:"password"`
	FullName     *string  `json:"full_name"`
	Email        *string  `json:"email"`
	IsActive     *bool    `json:"is_active"`
	IsSuperAdmin *bool    `json:"is_super_admin"`
	RoleIDs      []string `json:"role_ids"`
}

// UpdateAdminUserInput holds inputs for PUT /api/admin/users/{id}.
type UpdateAdminUserInput struct {
	FullName     *string   `json:"full_name"`
	Email        *string   `json:"email"`
	IsActive     *bool     `json:"is_active"`
	IsSuperAdmin *bool     `json:"is_super_admin"`
	RoleIDs      *[]string `json:"role_ids"`
}

// ResetAdminPasswordInput holds inputs for PATCH /api/admin/users/{id}/password.
type ResetAdminPasswordInput struct {
	NewPassword string `json:"new_password"`
}

// RBACService enforces role, permission, user lifecycle, and anti-lockout invariants.
type RBACService struct {
	repo   RBACRepository
	logger *slog.Logger
}

// NewRBACService constructs an RBACService.
func NewRBACService(repo RBACRepository, logger *slog.Logger) (*RBACService, error) {
	if repo == nil {
		return nil, errors.New("rbac service: repository is required")
	}
	return &RBACService{repo: repo, logger: logger}, nil
}

// ListPermissions returns paginated canonical permissions.
func (s *RBACService) ListPermissions(ctx context.Context, limit, offset int) ([]repository.Permission, int, error) {
	limit, offset = normalizePagination(limit, offset)
	items, total, err := s.repo.ListPermissions(ctx, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list permissions: %w", err)
	}
	return items, total, nil
}

// ListRoles returns paginated roles with permission and user counts.
func (s *RBACService) ListRoles(ctx context.Context, limit, offset int) ([]repository.RoleSummaryRow, int, error) {
	limit, offset = normalizePagination(limit, offset)
	items, total, err := s.repo.ListRoles(ctx, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list roles: %w", err)
	}
	return items, total, nil
}

// GetRole retrieves role details and permission codes by UUID.
func (s *RBACService) GetRole(ctx context.Context, id string) (repository.RoleDetailRow, error) {
	cleanID := strings.TrimSpace(id)
	if !isValidUUID(cleanID) {
		return repository.RoleDetailRow{}, ErrNotFound
	}
	role, err := s.repo.GetRoleByID(ctx, cleanID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return repository.RoleDetailRow{}, ErrNotFound
		}
		return repository.RoleDetailRow{}, fmt.Errorf("get role: %w", err)
	}
	return role, nil
}

// CreateRole validates inputs and creates a new custom role.
func (s *RBACService) CreateRole(ctx context.Context, actor AuthContext, clientIP string, input CreateRoleInput) (repository.RoleDetailRow, error) {
	code := strings.ToLower(strings.TrimSpace(input.Code))
	if !roleCodeRegex.MatchString(code) {
		return repository.RoleDetailRow{}, ValidationError{Message: "code must be lowercase snake_case (2-63 chars, starting with a-z)"}
	}
	if code == "super_admin" {
		return repository.RoleDetailRow{}, ConflictError{Message: "role code already exists"}
	}

	name, desc, err := validateRoleMetadata(input.Name, input.Description)
	if err != nil {
		return repository.RoleDetailRow{}, err
	}

	permIDs, err := s.resolveUniquePermissionIDs(ctx, input.PermissionCodes)
	if err != nil {
		return repository.RoleDetailRow{}, err
	}

	created, err := s.repo.CreateRole(ctx, repository.RoleSummaryRow{
		Code:        code,
		Name:        name,
		Description: desc,
		IsActive:    boolOrDefault(input.IsActive, true),
	}, permIDs)
	if err != nil {
		if errors.Is(err, repository.ErrConflict) {
			return repository.RoleDetailRow{}, ConflictError{Message: "role code already exists"}
		}
		return repository.RoleDetailRow{}, fmt.Errorf("create role: %w", err)
	}

	s.logAudit(ctx, actor, clientIP, "role.created", "role", &created.ID, fmt.Sprintf("created role %s", created.Code))
	return created, nil
}

// UpdateRole modifies role metadata and optionally replaces assigned permissions.
func (s *RBACService) UpdateRole(ctx context.Context, actor AuthContext, clientIP, id string, input UpdateRoleInput) (repository.RoleDetailRow, error) {
	cleanID := strings.TrimSpace(id)
	if !isValidUUID(cleanID) {
		return repository.RoleDetailRow{}, ErrNotFound
	}

	existing, err := s.repo.GetRoleByID(ctx, cleanID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return repository.RoleDetailRow{}, ErrNotFound
		}
		return repository.RoleDetailRow{}, fmt.Errorf("get existing role: %w", err)
	}

	name, desc, err := validateRoleMetadata(input.Name, input.Description)
	if err != nil {
		return repository.RoleDetailRow{}, err
	}

	isActive := boolOrDefault(input.IsActive, existing.IsActive)
	if existing.IsSystem && !isActive {
		return repository.RoleDetailRow{}, ConflictError{Message: "system role cannot be deactivated"}
	}

	var permIDs []string
	replacePerms := input.PermissionCodes != nil
	if replacePerms {
		if existing.Code == "super_admin" {
			return repository.RoleDetailRow{}, ConflictError{Message: "super_admin permissions cannot be modified"}
		}
		permIDs, err = s.resolveUniquePermissionIDs(ctx, *input.PermissionCodes)
		if err != nil {
			return repository.RoleDetailRow{}, err
		}
		if !actor.IsSuperAdmin && actor.HasRoleID(existing.ID) && !containsString(dedupeNonEmptyStrings(*input.PermissionCodes), "roles:update") {
			return repository.RoleDetailRow{}, ConflictError{Message: "cannot remove roles:update from your own active role"}
		}
	}

	updated, err := s.repo.UpdateRole(ctx, repository.RoleSummaryRow{
		ID:          cleanID,
		Name:        name,
		Description: desc,
		IsActive:    isActive,
	}, replacePerms, permIDs)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return repository.RoleDetailRow{}, ErrNotFound
		}
		return repository.RoleDetailRow{}, fmt.Errorf("update role: %w", err)
	}

	s.logAudit(ctx, actor, clientIP, "role.updated", "role", &updated.ID, fmt.Sprintf("updated role %s", updated.Code))
	return updated, nil
}

// UpdateRolePermissions atomically replaces all permissions bound to a role.
func (s *RBACService) UpdateRolePermissions(ctx context.Context, actor AuthContext, clientIP, id string, input UpdateRolePermissionsInput) (repository.RoleDetailRow, error) {
	cleanID := strings.TrimSpace(id)
	if !isValidUUID(cleanID) {
		return repository.RoleDetailRow{}, ErrNotFound
	}
	if input.PermissionCodes == nil {
		return repository.RoleDetailRow{}, ValidationError{Message: "permission_codes array is required"}
	}

	existing, err := s.repo.GetRoleByID(ctx, cleanID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return repository.RoleDetailRow{}, ErrNotFound
		}
		return repository.RoleDetailRow{}, fmt.Errorf("get existing role: %w", err)
	}
	if existing.Code == "super_admin" {
		return repository.RoleDetailRow{}, ConflictError{Message: "super_admin permissions cannot be modified"}
	}
	if !actor.IsSuperAdmin && actor.HasRoleID(existing.ID) && !containsString(dedupeNonEmptyStrings(input.PermissionCodes), "roles:update") {
		return repository.RoleDetailRow{}, ConflictError{Message: "cannot remove roles:update from your own active role"}
	}

	permIDs, err := s.resolveUniquePermissionIDs(ctx, input.PermissionCodes)
	if err != nil {
		return repository.RoleDetailRow{}, err
	}

	updated, err := s.repo.ReplaceRolePermissions(ctx, cleanID, permIDs)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return repository.RoleDetailRow{}, ErrNotFound
		}
		return repository.RoleDetailRow{}, fmt.Errorf("replace role permissions: %w", err)
	}

	s.logAudit(ctx, actor, clientIP, "role.permissions_updated", "role", &updated.ID, fmt.Sprintf("updated permissions on role %s", updated.Code))
	return updated, nil
}

// DeleteRole removes a non-system role that has no assigned users.
func (s *RBACService) DeleteRole(ctx context.Context, actor AuthContext, clientIP, id string) error {
	cleanID := strings.TrimSpace(id)
	if !isValidUUID(cleanID) {
		return ErrNotFound
	}

	if err := s.repo.DeleteRole(ctx, cleanID); err != nil {
		switch {
		case errors.Is(err, repository.ErrNotFound):
			return ErrNotFound
		case errors.Is(err, repository.ErrSystemRoleProtected):
			return ConflictError{Message: "system role cannot be deleted"}
		case errors.Is(err, repository.ErrRoleInUse):
			return ConflictError{Message: "role is still assigned to one or more admin users"}
		default:
			return fmt.Errorf("delete role: %w", err)
		}
	}

	s.logAudit(ctx, actor, clientIP, "role.deleted", "role", &cleanID, fmt.Sprintf("deleted role %s", cleanID))
	return nil
}

// ListUsers returns paginated admin users with their assigned roles.
func (s *RBACService) ListUsers(ctx context.Context, filter AdminUserFilter) ([]AdminUserResponse, int, error) {
	limit, offset := normalizePagination(filter.Limit, filter.Offset)
	rows, total, err := s.repo.ListAdminUsers(ctx, repository.AdminUserListFilter{
		Search:   strings.TrimSpace(filter.Search),
		IsActive: filter.IsActive,
		Limit:    limit,
		Offset:   offset,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list admin users: %w", err)
	}

	out := make([]AdminUserResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, toAdminUserResponse(row))
	}
	return out, total, nil
}

// GetUser retrieves a single admin user with roles by UUID.
func (s *RBACService) GetUser(ctx context.Context, id string) (AdminUserResponse, error) {
	cleanID := strings.TrimSpace(id)
	if !isValidUUID(cleanID) {
		return AdminUserResponse{}, ErrNotFound
	}
	row, err := s.repo.GetAdminUserByID(ctx, cleanID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return AdminUserResponse{}, ErrNotFound
		}
		return AdminUserResponse{}, fmt.Errorf("get admin user: %w", err)
	}
	return toAdminUserResponse(row), nil
}

// CreateUser validates inputs, hashes the password, checks role escalation rules, and creates an admin user.
func (s *RBACService) CreateUser(ctx context.Context, actor AuthContext, clientIP string, input CreateAdminUserInput) (AdminUserResponse, error) {
	username := strings.TrimSpace(input.Username)
	if !usernameRegex.MatchString(username) {
		return AdminUserResponse{}, ValidationError{Message: "username must be 3-80 chars of letters, numbers, '.', '_' or '-'"}
	}
	if len(input.Password) < 8 || len(input.Password) > 128 {
		return AdminUserResponse{}, ValidationError{Message: "password must be between 8 and 128 characters"}
	}

	fullName, email, err := validateAdminUserProfileFields(input.FullName, input.Email)
	if err != nil {
		return AdminUserResponse{}, err
	}

	isActive := boolOrDefault(input.IsActive, true)
	isSuperAdmin := boolOrDefault(input.IsSuperAdmin, false)

	if !actor.IsSuperAdmin && isSuperAdmin {
		return AdminUserResponse{}, ErrForbidden
	}

	cleanRoleIDs, roles, err := s.resolveAndCheckRoleIDs(ctx, actor, input.RoleIDs)
	if err != nil {
		return AdminUserResponse{}, err
	}
	if !isSuperAdmin && len(cleanRoleIDs) == 0 {
		return AdminUserResponse{}, ValidationError{Message: "at least one role_id is required when is_super_admin is false"}
	}
	_ = roles

	passwordHash, err := HashPassword(input.Password)
	if err != nil {
		return AdminUserResponse{}, fmt.Errorf("hash user password: %w", err)
	}

	created, err := s.repo.CreateAdminUser(ctx, repository.AdminUser{
		Username:     username,
		PasswordHash: passwordHash,
		FullName:     fullName,
		Email:        email,
		IsActive:     isActive,
		IsSuperAdmin: isSuperAdmin,
	}, cleanRoleIDs, actor.UserID)
	if err != nil {
		if errors.Is(err, repository.ErrConflict) {
			return AdminUserResponse{}, ConflictError{Message: "username or email already exists"}
		}
		return AdminUserResponse{}, fmt.Errorf("create admin user: %w", err)
	}

	s.logAudit(ctx, actor, clientIP, "user.created", "user", &created.User.ID, fmt.Sprintf("created user %s", created.User.Username))
	return toAdminUserResponse(created), nil
}

// UpdateUser updates profile, status, super-admin flag, and role assignments with anti-lockout protection.
func (s *RBACService) UpdateUser(ctx context.Context, actor AuthContext, clientIP, id string, input UpdateAdminUserInput) (AdminUserResponse, error) {
	cleanID := strings.TrimSpace(id)
	if !isValidUUID(cleanID) {
		return AdminUserResponse{}, ErrNotFound
	}

	existing, err := s.repo.GetAdminUserByID(ctx, cleanID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return AdminUserResponse{}, ErrNotFound
		}
		return AdminUserResponse{}, fmt.Errorf("get existing admin user: %w", err)
	}

	if !actor.IsSuperAdmin && hasEffectiveSuperAdmin(existing.User, existing.Roles) {
		return AdminUserResponse{}, ErrForbidden
	}

	if actor.UserID == existing.User.ID && input.IsActive != nil && !*input.IsActive {
		return AdminUserResponse{}, ConflictError{Message: "cannot deactivate your own account"}
	}

	fullName := existing.User.FullName
	if input.FullName != nil {
		fullName, err = normalizeOptionalString(input.FullName, 150, "full_name")
		if err != nil {
			return AdminUserResponse{}, err
		}
	}

	email := existing.User.Email
	if input.Email != nil {
		email, err = validateOptionalEmail(input.Email)
		if err != nil {
			return AdminUserResponse{}, err
		}
	}

	newActive := boolOrDefault(input.IsActive, existing.User.IsActive)
	newSuper := boolOrDefault(input.IsSuperAdmin, existing.User.IsSuperAdmin)
	if !actor.IsSuperAdmin && newSuper {
		return AdminUserResponse{}, ErrForbidden
	}

	replaceRoles := input.RoleIDs != nil
	var cleanRoleIDs []string
	var nextRoles []repository.RoleSummary
	if replaceRoles {
		cleanRoleIDs, nextRoles, err = s.resolveAndCheckRoleIDs(ctx, actor, *input.RoleIDs)
		if err != nil {
			return AdminUserResponse{}, err
		}
		if !newSuper && len(cleanRoleIDs) == 0 {
			return AdminUserResponse{}, ValidationError{Message: "at least one role_id is required when is_super_admin is false"}
		}
		if !actor.IsSuperAdmin && actor.UserID == existing.User.ID {
			if !newSuper && len(cleanRoleIDs) == 0 {
				return AdminUserResponse{}, ConflictError{Message: "cannot remove all roles from your own account"}
			}
		}
	} else {
		nextRoles = existing.Roles
	}

	targetBecomesSuperAdmin := newActive && (newSuper || hasActiveSuperAdminRole(nextRoles))
	bumpTokenVersion := (newActive != existing.User.IsActive && !newActive) ||
		(newSuper != existing.User.IsSuperAdmin) ||
		replaceRoles

	updated, err := s.repo.UpdateAdminUser(ctx, repository.AdminUser{
		ID:           cleanID,
		FullName:     fullName,
		Email:        email,
		IsActive:     newActive,
		IsSuperAdmin: newSuper,
	}, replaceRoles, cleanRoleIDs, actor.UserID, bumpTokenVersion, targetBecomesSuperAdmin)
	if err != nil {
		switch {
		case errors.Is(err, repository.ErrNotFound):
			return AdminUserResponse{}, ErrNotFound
		case errors.Is(err, repository.ErrLastSuperAdmin):
			return AdminUserResponse{}, ConflictError{Message: "cannot modify or remove the last active super admin"}
		case errors.Is(err, repository.ErrConflict):
			return AdminUserResponse{}, ConflictError{Message: "email already exists"}
		default:
			return AdminUserResponse{}, fmt.Errorf("update admin user: %w", err)
		}
	}

	s.logAudit(ctx, actor, clientIP, "user.updated", "user", &updated.User.ID, fmt.Sprintf("updated user %s", updated.User.Username))
	return toAdminUserResponse(updated), nil
}

// ResetUserPassword validates a new password, hashes it, updates DB, and increments token_version.
func (s *RBACService) ResetUserPassword(ctx context.Context, actor AuthContext, clientIP, id string, input ResetAdminPasswordInput) error {
	cleanID := strings.TrimSpace(id)
	if !isValidUUID(cleanID) {
		return ErrNotFound
	}
	if len(input.NewPassword) < 8 || len(input.NewPassword) > 128 {
		return ValidationError{Message: "new_password must be between 8 and 128 characters"}
	}

	existing, err := s.repo.GetAdminUserByID(ctx, cleanID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return ErrNotFound
		}
		return fmt.Errorf("get existing admin user: %w", err)
	}
	if !actor.IsSuperAdmin && hasEffectiveSuperAdmin(existing.User, existing.Roles) {
		return ErrForbidden
	}

	hash, err := HashPassword(input.NewPassword)
	if err != nil {
		return fmt.Errorf("hash replacement password: %w", err)
	}

	if err := s.repo.ResetAdminPassword(ctx, cleanID, hash); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return ErrNotFound
		}
		return fmt.Errorf("reset admin password: %w", err)
	}

	s.logAudit(ctx, actor, clientIP, "user.password_reset", "user", &cleanID, fmt.Sprintf("reset password for user %s", existing.User.Username))
	return nil
}

// DeleteUser removes an admin user while enforcing self-delete and last-super-admin protection.
func (s *RBACService) DeleteUser(ctx context.Context, actor AuthContext, clientIP, id string) error {
	cleanID := strings.TrimSpace(id)
	if !isValidUUID(cleanID) {
		return ErrNotFound
	}
	if actor.UserID == cleanID {
		return ConflictError{Message: "cannot delete your own account"}
	}

	existing, err := s.repo.GetAdminUserByID(ctx, cleanID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return ErrNotFound
		}
		return fmt.Errorf("get existing admin user for delete: %w", err)
	}
	if !actor.IsSuperAdmin && hasEffectiveSuperAdmin(existing.User, existing.Roles) {
		return ErrForbidden
	}

	if err := s.repo.DeleteAdminUser(ctx, cleanID); err != nil {
		switch {
		case errors.Is(err, repository.ErrNotFound):
			return ErrNotFound
		case errors.Is(err, repository.ErrLastSuperAdmin):
			return ConflictError{Message: "cannot modify or remove the last active super admin"}
		default:
			return fmt.Errorf("delete admin user: %w", err)
		}
	}

	s.logAudit(ctx, actor, clientIP, "user.deleted", "user", &cleanID, fmt.Sprintf("deleted user %s", existing.User.Username))
	return nil
}

func (s *RBACService) resolveUniquePermissionIDs(ctx context.Context, codes []string) ([]string, error) {
	uniqueCodes := dedupeNonEmptyStrings(codes)
	if len(uniqueCodes) == 0 {
		return make([]string, 0), nil
	}

	resolved, err := s.repo.ResolvePermissionIDsByCodes(ctx, uniqueCodes)
	if err != nil {
		return nil, fmt.Errorf("resolve permissions: %w", err)
	}

	ids := make([]string, 0, len(uniqueCodes))
	for _, code := range uniqueCodes {
		id, ok := resolved[code]
		if !ok {
			return nil, ValidationError{Message: fmt.Sprintf("unknown permission code: %s", code)}
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func (s *RBACService) resolveAndCheckRoleIDs(ctx context.Context, actor AuthContext, rawIDs []string) ([]string, []repository.RoleSummary, error) {
	cleanIDs := dedupeNonEmptyStrings(rawIDs)
	for _, rid := range cleanIDs {
		if !isValidUUID(rid) {
			return nil, nil, ValidationError{Message: "role_ids must contain valid UUIDs"}
		}
	}
	if len(cleanIDs) == 0 {
		return make([]string, 0), make([]repository.RoleSummary, 0), nil
	}

	roles, err := s.repo.ValidateRoleIDsExist(ctx, cleanIDs)
	if err != nil {
		return nil, nil, fmt.Errorf("validate role_ids: %w", err)
	}
	if len(roles) != len(cleanIDs) {
		return nil, nil, ValidationError{Message: "one or more role_ids do not exist"}
	}

	for _, r := range roles {
		if !actor.IsSuperAdmin && r.Code == "super_admin" {
			return nil, nil, ErrForbidden
		}
	}
	return cleanIDs, roles, nil
}

func (s *RBACService) logAudit(ctx context.Context, actor AuthContext, clientIP, action, targetType string, targetID *string, summary string) {
	var actorID *string
	if isValidUUID(actor.UserID) {
		id := actor.UserID
		actorID = &id
	}
	var ipPtr *string
	if cleanIP := strings.TrimSpace(clientIP); cleanIP != "" && cleanIP != "unknown" {
		if len(cleanIP) > 64 {
			cleanIP = cleanIP[:64]
		}
		ipPtr = &cleanIP
	}
	entry := repository.AuditLogEntry{
		ActorUserID: actorID,
		ActorName:   actor.ActorDisplayName(),
		Action:      action,
		TargetType:  targetType,
		TargetID:    targetID,
		Summary:     summary,
		IPAddress:   ipPtr,
	}
	if err := s.repo.CreateAuditLog(ctx, entry); err != nil && s.logger != nil {
		s.logger.WarnContext(ctx, "failed to record rbac audit log", "action", action, "error", err)
	}
}

func validateRoleMetadata(rawName string, rawDesc *string) (string, *string, error) {
	name := strings.TrimSpace(rawName)
	if len(name) < 2 || len(name) > 100 {
		return "", nil, ValidationError{Message: "name must be between 2 and 100 characters"}
	}
	desc, err := normalizeOptionalString(rawDesc, 500, "description")
	if err != nil {
		return "", nil, err
	}
	return name, desc, nil
}

func validateAdminUserProfileFields(rawFullName, rawEmail *string) (*string, *string, error) {
	fullName, err := normalizeOptionalString(rawFullName, 150, "full_name")
	if err != nil {
		return nil, nil, err
	}
	email, err := validateOptionalEmail(rawEmail)
	if err != nil {
		return nil, nil, err
	}
	return fullName, email, nil
}

func validateOptionalEmail(raw *string) (*string, error) {
	clean, err := normalizeOptionalString(raw, 150, "email")
	if err != nil || clean == nil {
		return clean, err
	}
	addr, err := mail.ParseAddress(*clean)
	if err != nil || addr.Address != *clean || !strings.Contains(*clean, "@") {
		return nil, ValidationError{Message: "email must be a valid email address"}
	}
	return clean, nil
}

func toAdminUserResponse(row repository.AdminUserWithRoles) AdminUserResponse {
	roles := make([]AdminRoleSummary, 0, len(row.Roles))
	for _, r := range row.Roles {
		roles = append(roles, AdminRoleSummary{
			ID:       r.ID,
			Code:     r.Code,
			Name:     r.Name,
			IsSystem: r.IsSystem,
		})
	}
	return AdminUserResponse{
		ID:           row.User.ID,
		Username:     row.User.Username,
		FullName:     row.User.FullName,
		Email:        row.User.Email,
		IsActive:     row.User.IsActive,
		IsSuperAdmin: row.User.IsSuperAdmin,
		Roles:        roles,
		LastLoginAt:  row.User.LastLoginAt,
		CreatedAt:    row.User.CreatedAt,
		UpdatedAt:    row.User.UpdatedAt,
	}
}

func hasActiveSuperAdminRole(roles []repository.RoleSummary) bool {
	for _, r := range roles {
		if r.IsActive && r.Code == "super_admin" {
			return true
		}
	}
	return false
}

func hasEffectiveSuperAdmin(user repository.AdminUser, roles []repository.RoleSummary) bool {
	if !user.IsActive {
		return false
	}
	return user.IsSuperAdmin || hasActiveSuperAdminRole(roles)
}

func dedupeNonEmptyStrings(items []string) []string {
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, raw := range items {
		clean := strings.TrimSpace(raw)
		if clean == "" {
			continue
		}
		if _, ok := seen[clean]; !ok {
			seen[clean] = struct{}{}
			out = append(out, clean)
		}
	}
	return out
}
