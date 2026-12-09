package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	// ErrSystemRoleProtected indicates a system role cannot be deleted or deactivated.
	ErrSystemRoleProtected = errors.New("system role cannot be deleted or deactivated")
	// ErrRoleInUse indicates a role still has assigned admin users.
	ErrRoleInUse = errors.New("role is still assigned to one or more admin users")
	// ErrLastSuperAdmin indicates an operation would leave the system with zero active super admins.
	ErrLastSuperAdmin = errors.New("cannot modify or remove the last active super admin")
)

// Permission represents a canonical permission row in the permissions table.
type Permission struct {
	ID          string    `json:"id"`
	Code        string    `json:"code"`
	Resource    string    `json:"resource"`
	Action      string    `json:"action"`
	Label       string    `json:"label"`
	Description *string   `json:"description"`
	SortOrder   int       `json:"sort_order"`
	CreatedAt   time.Time `json:"-"`
}

// RoleSummaryRow represents a role row along with permission and user counts.
type RoleSummaryRow struct {
	ID              string    `json:"id"`
	Code            string    `json:"code"`
	Name            string    `json:"name"`
	Description     *string   `json:"description"`
	IsSystem        bool      `json:"is_system"`
	IsActive        bool      `json:"is_active"`
	PermissionCount int       `json:"permission_count"`
	UserCount       int       `json:"user_count"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// RoleDetailRow extends RoleSummaryRow with assigned permission codes.
type RoleDetailRow struct {
	RoleSummaryRow
	PermissionCodes []string `json:"permission_codes"`
}

// AdminUserListFilter defines filter & pagination parameters for listing admin users.
type AdminUserListFilter struct {
	Search   string
	IsActive *bool
	Limit    int
	Offset   int
}

// AdminUserWithRoles pairs an AdminUser row with its assigned roles.
type AdminUserWithRoles struct {
	User  AdminUser
	Roles []RoleSummary
}

// AuditLogEntry records an RBAC or menu change in admin_audit_logs.
type AuditLogEntry struct {
	ActorUserID *string
	ActorName   string
	Action      string
	TargetType  string
	TargetID    *string
	Summary     string
	IPAddress   *string
}

// RBACRepository performs parameterized SQL operations for permissions, roles, admin users, and audit logs.
type RBACRepository struct {
	pool *pgxpool.Pool
}

// NewRBACRepository constructs an RBACRepository backed by a pgxpool.Pool.
func NewRBACRepository(pool *pgxpool.Pool) *RBACRepository {
	return &RBACRepository{pool: pool}
}

// ListPermissions returns paginated canonical permissions ordered by sort_order and code.
func (r *RBACRepository) ListPermissions(ctx context.Context, limit, offset int) ([]Permission, int, error) {
	const countQuery = `SELECT COUNT(*) FROM permissions`
	var total int
	if err := r.pool.QueryRow(ctx, countQuery).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count permissions: %w", err)
	}

	const listQuery = `
		SELECT id::text, code, resource, action, label, description, sort_order, created_at
		FROM permissions
		ORDER BY sort_order ASC, code ASC
		LIMIT $1 OFFSET $2
	`
	rows, err := r.pool.Query(ctx, listQuery, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list permissions: %w", err)
	}
	defer rows.Close()

	items := make([]Permission, 0)
	for rows.Next() {
		var p Permission
		if err := rows.Scan(&p.ID, &p.Code, &p.Resource, &p.Action, &p.Label, &p.Description, &p.SortOrder, &p.CreatedAt); err != nil {
			return nil, 0, fmt.Errorf("scan permission: %w", err)
		}
		items = append(items, p)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate permissions: %w", err)
	}
	return items, total, nil
}

// ResolvePermissionIDsByCodes resolves canonical permission codes to their UUIDs.
func (r *RBACRepository) ResolvePermissionIDsByCodes(ctx context.Context, codes []string) (map[string]string, error) {
	resolved := make(map[string]string, len(codes))
	if len(codes) == 0 {
		return resolved, nil
	}

	const query = `
		SELECT code, id::text
		FROM permissions
		WHERE code = ANY($1::text[])
	`
	rows, err := r.pool.Query(ctx, query, codes)
	if err != nil {
		return nil, fmt.Errorf("resolve permission codes: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var code, id string
		if err := rows.Scan(&code, &id); err != nil {
			return nil, fmt.Errorf("scan resolved permission code: %w", err)
		}
		resolved[code] = id
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate resolved permission codes: %w", err)
	}
	return resolved, nil
}

// PermissionCodeExists reports whether a single permission code exists in permissions.
func (r *RBACRepository) PermissionCodeExists(ctx context.Context, code string) (bool, error) {
	const query = `SELECT EXISTS(SELECT 1 FROM permissions WHERE code = $1)`
	var exists bool
	if err := r.pool.QueryRow(ctx, query, code).Scan(&exists); err != nil {
		return false, fmt.Errorf("check permission code exists: %w", err)
	}
	return exists, nil
}

// ListRoles returns paginated roles with permission and user counts.
func (r *RBACRepository) ListRoles(ctx context.Context, limit, offset int) ([]RoleSummaryRow, int, error) {
	const countQuery = `SELECT COUNT(*) FROM roles`
	var total int
	if err := r.pool.QueryRow(ctx, countQuery).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count roles: %w", err)
	}

	const listQuery = `
		SELECT
			r.id::text,
			r.code,
			r.name,
			r.description,
			r.is_system,
			r.is_active,
			(SELECT COUNT(*) FROM role_permissions rp WHERE rp.role_id = r.id)::int AS permission_count,
			(SELECT COUNT(*) FROM admin_user_roles aur WHERE aur.role_id = r.id)::int AS user_count,
			r.created_at,
			r.updated_at
		FROM roles r
		ORDER BY r.is_system DESC, r.created_at ASC
		LIMIT $1 OFFSET $2
	`
	rows, err := r.pool.Query(ctx, listQuery, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list roles: %w", err)
	}
	defer rows.Close()

	items := make([]RoleSummaryRow, 0)
	for rows.Next() {
		row, err := scanRoleSummaryRow(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scan role summary: %w", err)
		}
		items = append(items, row)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate roles: %w", err)
	}
	return items, total, nil
}

// GetRoleByID retrieves a single role with its permission_codes list.
func (r *RBACRepository) GetRoleByID(ctx context.Context, id string) (RoleDetailRow, error) {
	const roleQuery = `
		SELECT
			r.id::text,
			r.code,
			r.name,
			r.description,
			r.is_system,
			r.is_active,
			(SELECT COUNT(*) FROM role_permissions rp WHERE rp.role_id = r.id)::int AS permission_count,
			(SELECT COUNT(*) FROM admin_user_roles aur WHERE aur.role_id = r.id)::int AS user_count,
			r.created_at,
			r.updated_at
		FROM roles r
		WHERE r.id = $1::uuid
	`

	summary, err := scanRoleSummaryRow(r.pool.QueryRow(ctx, roleQuery, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return RoleDetailRow{}, ErrNotFound
		}
		return RoleDetailRow{}, fmt.Errorf("get role by id: %w", err)
	}

	const permsQuery = `
		SELECT p.code
		FROM role_permissions rp
		JOIN permissions p ON p.id = rp.permission_id
		WHERE rp.role_id = $1::uuid
		ORDER BY p.sort_order ASC, p.code ASC
	`
	rows, err := r.pool.Query(ctx, permsQuery, id)
	if err != nil {
		return RoleDetailRow{}, fmt.Errorf("list role permission codes: %w", err)
	}
	defer rows.Close()

	codes := make([]string, 0)
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return RoleDetailRow{}, fmt.Errorf("scan role permission code: %w", err)
		}
		codes = append(codes, code)
	}
	if err := rows.Err(); err != nil {
		return RoleDetailRow{}, fmt.Errorf("iterate role permission codes: %w", err)
	}

	return RoleDetailRow{
		RoleSummaryRow:  summary,
		PermissionCodes: codes,
	}, nil
}

// CreateRole inserts a role and its initial permission mappings inside a transaction.
func (r *RBACRepository) CreateRole(ctx context.Context, role RoleSummaryRow, permissionIDs []string) (RoleDetailRow, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return RoleDetailRow{}, fmt.Errorf("begin create role tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	const insertQuery = `
		INSERT INTO roles (code, name, description, is_system, is_active)
		VALUES ($1, $2, $3, FALSE, $4)
		RETURNING id::text
	`
	var roleID string
	if err := tx.QueryRow(ctx, insertQuery, role.Code, role.Name, role.Description, role.IsActive).Scan(&roleID); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return RoleDetailRow{}, ErrConflict
		}
		return RoleDetailRow{}, fmt.Errorf("insert role: %w", err)
	}

	if err := replaceRolePermissionsTx(ctx, tx, roleID, permissionIDs); err != nil {
		return RoleDetailRow{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return RoleDetailRow{}, fmt.Errorf("commit create role tx: %w", err)
	}

	return r.GetRoleByID(ctx, roleID)
}

// UpdateRole modifies a role's metadata and optionally replaces its permissions inside a transaction.
func (r *RBACRepository) UpdateRole(ctx context.Context, role RoleSummaryRow, replacePerms bool, permissionIDs []string) (RoleDetailRow, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return RoleDetailRow{}, fmt.Errorf("begin update role tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	const updateQuery = `
		UPDATE roles
		SET name = $2,
		    description = $3,
		    is_active = $4
		WHERE id = $1::uuid
		RETURNING id::text
	`
	var updatedID string
	if err := tx.QueryRow(ctx, updateQuery, role.ID, role.Name, role.Description, role.IsActive).Scan(&updatedID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return RoleDetailRow{}, ErrNotFound
		}
		return RoleDetailRow{}, fmt.Errorf("update role: %w", err)
	}

	if replacePerms {
		if err := replaceRolePermissionsTx(ctx, tx, updatedID, permissionIDs); err != nil {
			return RoleDetailRow{}, err
		}
		if err := bumpTokenVersionForRoleTx(ctx, tx, updatedID); err != nil {
			return RoleDetailRow{}, err
		}
	} else if !role.IsActive {
		if err := bumpTokenVersionForRoleTx(ctx, tx, updatedID); err != nil {
			return RoleDetailRow{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return RoleDetailRow{}, fmt.Errorf("commit update role tx: %w", err)
	}

	return r.GetRoleByID(ctx, updatedID)
}

// ReplaceRolePermissions atomically replaces all permission mappings on a role and bumps affected users' token_version.
func (r *RBACRepository) ReplaceRolePermissions(ctx context.Context, roleID string, permissionIDs []string) (RoleDetailRow, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return RoleDetailRow{}, fmt.Errorf("begin replace role permissions tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM roles WHERE id = $1::uuid)`, roleID).Scan(&exists); err != nil {
		return RoleDetailRow{}, fmt.Errorf("check role exists: %w", err)
	}
	if !exists {
		return RoleDetailRow{}, ErrNotFound
	}

	if err := replaceRolePermissionsTx(ctx, tx, roleID, permissionIDs); err != nil {
		return RoleDetailRow{}, err
	}
	if err := bumpTokenVersionForRoleTx(ctx, tx, roleID); err != nil {
		return RoleDetailRow{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return RoleDetailRow{}, fmt.Errorf("commit replace role permissions tx: %w", err)
	}

	return r.GetRoleByID(ctx, roleID)
}

// DeleteRole removes a non-system role with zero assigned users atomically.
func (r *RBACRepository) DeleteRole(ctx context.Context, id string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin delete role tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var isSystem bool
	if err := tx.QueryRow(ctx, `SELECT is_system FROM roles WHERE id = $1::uuid FOR UPDATE`, id).Scan(&isSystem); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("lock role for delete: %w", err)
	}
	if isSystem {
		return ErrSystemRoleProtected
	}

	var userCount int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM admin_user_roles WHERE role_id = $1::uuid`, id).Scan(&userCount); err != nil {
		return fmt.Errorf("count users on role delete: %w", err)
	}
	if userCount > 0 {
		return ErrRoleInUse
	}

	if _, err := tx.Exec(ctx, `DELETE FROM roles WHERE id = $1::uuid`, id); err != nil {
		return fmt.Errorf("delete role: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit delete role tx: %w", err)
	}
	return nil
}

// ValidateRoleIDsExist fetches active/existing roles matching roleIDs so services can validate foreign keys and system role rules.
func (r *RBACRepository) ValidateRoleIDsExist(ctx context.Context, roleIDs []string) ([]RoleSummary, error) {
	if len(roleIDs) == 0 {
		return make([]RoleSummary, 0), nil
	}
	const query = `
		SELECT id::text, code, name, is_system, is_active
		FROM roles
		WHERE id = ANY($1::uuid[])
	`
	rows, err := r.pool.Query(ctx, query, roleIDs)
	if err != nil {
		return nil, fmt.Errorf("lookup role ids: %w", err)
	}
	defer rows.Close()

	roles := make([]RoleSummary, 0, len(roleIDs))
	for rows.Next() {
		var rs RoleSummary
		if err := rows.Scan(&rs.ID, &rs.Code, &rs.Name, &rs.IsSystem, &rs.IsActive); err != nil {
			return nil, fmt.Errorf("scan role summary: %w", err)
		}
		roles = append(roles, rs)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate role ids: %w", err)
	}
	return roles, nil
}

// ListAdminUsers returns paginated admin users with their assigned roles, filtered by search and is_active.
func (r *RBACRepository) ListAdminUsers(ctx context.Context, filter AdminUserListFilter) ([]AdminUserWithRoles, int, error) {
	searchPattern := ""
	if strings.TrimSpace(filter.Search) != "" {
		searchPattern = "%" + strings.TrimSpace(filter.Search) + "%"
	}

	const countQuery = `
		SELECT COUNT(*)
		FROM admin_users u
		WHERE ($1::text = '' OR u.username ILIKE $1 OR COALESCE(u.full_name, '') ILIKE $1 OR COALESCE(u.email, '') ILIKE $1)
		  AND ($2::boolean IS NULL OR u.is_active = $2::boolean)
	`
	var total int
	if err := r.pool.QueryRow(ctx, countQuery, searchPattern, filter.IsActive).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count admin users: %w", err)
	}

	listQuery := fmt.Sprintf(`
		SELECT %s
		FROM admin_users u
		WHERE ($1::text = '' OR u.username ILIKE $1 OR COALESCE(u.full_name, '') ILIKE $1 OR COALESCE(u.email, '') ILIKE $1)
		  AND ($2::boolean IS NULL OR u.is_active = $2::boolean)
		ORDER BY u.is_super_admin DESC, u.created_at ASC
		LIMIT $3 OFFSET $4
	`, adminUserSelectColumns)

	rows, err := r.pool.Query(ctx, listQuery, searchPattern, filter.IsActive, filter.Limit, filter.Offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list admin users: %w", err)
	}
	defer rows.Close()

	users := make([]AdminUser, 0)
	userIDs := make([]string, 0)
	for rows.Next() {
		u, err := scanAdminUser(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scan admin user: %w", err)
		}
		users = append(users, u)
		userIDs = append(userIDs, u.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate admin users: %w", err)
	}

	rolesByUser, err := r.listRolesByUserIDs(ctx, userIDs)
	if err != nil {
		return nil, 0, err
	}

	out := make([]AdminUserWithRoles, 0, len(users))
	for _, u := range users {
		roles := rolesByUser[u.ID]
		if roles == nil {
			roles = make([]RoleSummary, 0)
		}
		out = append(out, AdminUserWithRoles{
			User:  u,
			Roles: roles,
		})
	}
	return out, total, nil
}

// GetAdminUserByID retrieves a single admin user with assigned roles.
func (r *RBACRepository) GetAdminUserByID(ctx context.Context, id string) (AdminUserWithRoles, error) {
	query := fmt.Sprintf(`
		SELECT %s
		FROM admin_users
		WHERE id = $1::uuid
	`, adminUserSelectColumns)

	user, err := scanAdminUser(r.pool.QueryRow(ctx, query, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AdminUserWithRoles{}, ErrNotFound
		}
		return AdminUserWithRoles{}, fmt.Errorf("get admin user by id: %w", err)
	}

	rolesByUser, err := r.listRolesByUserIDs(ctx, []string{user.ID})
	if err != nil {
		return AdminUserWithRoles{}, err
	}

	roles := rolesByUser[user.ID]
	if roles == nil {
		roles = make([]RoleSummary, 0)
	}
	return AdminUserWithRoles{
		User:  user,
		Roles: roles,
	}, nil
}

// CreateAdminUser inserts a new admin user and assigns role_ids inside a transaction.
func (r *RBACRepository) CreateAdminUser(ctx context.Context, user AdminUser, roleIDs []string, assignedBy string) (AdminUserWithRoles, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return AdminUserWithRoles{}, fmt.Errorf("begin create admin user tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	const insertQuery = `
		INSERT INTO admin_users (username, password_hash, full_name, email, is_active, is_super_admin, token_version)
		VALUES ($1, $2, $3, $4, $5, $6, 1)
		RETURNING id::text
	`
	var userID string
	if err := tx.QueryRow(ctx, insertQuery, user.Username, user.PasswordHash, user.FullName, user.Email, user.IsActive, user.IsSuperAdmin).Scan(&userID); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return AdminUserWithRoles{}, ErrConflict
		}
		return AdminUserWithRoles{}, fmt.Errorf("insert admin user: %w", err)
	}

	if err := replaceUserRolesTx(ctx, tx, userID, roleIDs, assignedBy); err != nil {
		return AdminUserWithRoles{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return AdminUserWithRoles{}, fmt.Errorf("commit create admin user tx: %w", err)
	}

	return r.GetAdminUserByID(ctx, userID)
}

// UpdateAdminUser updates an admin user and optionally replaces roles atomically while protecting the last active super admin.
func (r *RBACRepository) UpdateAdminUser(ctx context.Context, user AdminUser, replaceRoles bool, roleIDs []string, assignedBy string, bumpTokenVersion bool, targetBecomesSuperAdmin bool) (AdminUserWithRoles, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return AdminUserWithRoles{}, fmt.Errorf("begin update admin user tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	const lockQuery = `
		SELECT is_active, is_super_admin
		FROM admin_users
		WHERE id = $1::uuid
		FOR UPDATE
	`
	var curActive, curSuper bool
	if err := tx.QueryRow(ctx, lockQuery, user.ID).Scan(&curActive, &curSuper); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AdminUserWithRoles{}, ErrNotFound
		}
		return AdminUserWithRoles{}, fmt.Errorf("lock admin user for update: %w", err)
	}

	// Ensure we never remove the last active super admin inside the transaction.
	if !user.IsActive || !targetBecomesSuperAdmin {
		otherSupers, err := countOtherActiveSuperAdminsTx(ctx, tx, user.ID)
		if err != nil {
			return AdminUserWithRoles{}, err
		}
		currentlyEffectiveSuper, err := isUserEffectiveSuperAdminTx(ctx, tx, user.ID, curActive, curSuper)
		if err != nil {
			return AdminUserWithRoles{}, err
		}
		if currentlyEffectiveSuper && otherSupers == 0 {
			return AdminUserWithRoles{}, ErrLastSuperAdmin
		}
	}

	const updateQuery = `
		UPDATE admin_users
		SET full_name = $2,
		    email = $3,
		    is_active = $4,
		    is_super_admin = $5,
		    token_version = CASE WHEN $6::boolean THEN token_version + 1 ELSE token_version END
		WHERE id = $1::uuid
	`
	if _, err := tx.Exec(ctx, updateQuery, user.ID, user.FullName, user.Email, user.IsActive, user.IsSuperAdmin, bumpTokenVersion); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return AdminUserWithRoles{}, ErrConflict
		}
		return AdminUserWithRoles{}, fmt.Errorf("update admin user: %w", err)
	}

	if replaceRoles {
		if err := replaceUserRolesTx(ctx, tx, user.ID, roleIDs, assignedBy); err != nil {
			return AdminUserWithRoles{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return AdminUserWithRoles{}, fmt.Errorf("commit update admin user tx: %w", err)
	}

	return r.GetAdminUserByID(ctx, user.ID)
}

// ResetAdminPassword sets a new password hash and increments token_version to revoke existing sessions.
func (r *RBACRepository) ResetAdminPassword(ctx context.Context, userID, passwordHash string) error {
	const query = `
		UPDATE admin_users
		SET password_hash = $2,
		    token_version = token_version + 1
		WHERE id = $1::uuid
	`
	tag, err := r.pool.Exec(ctx, query, userID, passwordHash)
	if err != nil {
		return fmt.Errorf("reset admin password: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteAdminUser removes an admin user atomically after checking it is not the last active super admin.
func (r *RBACRepository) DeleteAdminUser(ctx context.Context, id string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin delete admin user tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var curActive, curSuper bool
	if err := tx.QueryRow(ctx, `SELECT is_active, is_super_admin FROM admin_users WHERE id = $1::uuid FOR UPDATE`, id).Scan(&curActive, &curSuper); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("lock admin user for delete: %w", err)
	}

	currentlyEffectiveSuper, err := isUserEffectiveSuperAdminTx(ctx, tx, id, curActive, curSuper)
	if err != nil {
		return err
	}
	if currentlyEffectiveSuper {
		otherSupers, err := countOtherActiveSuperAdminsTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if otherSupers == 0 {
			return ErrLastSuperAdmin
		}
	}

	if _, err := tx.Exec(ctx, `DELETE FROM admin_users WHERE id = $1::uuid`, id); err != nil {
		return fmt.Errorf("delete admin user: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit delete admin user tx: %w", err)
	}
	return nil
}

// CreateAuditLog inserts an audit log row into admin_audit_logs.
func (r *RBACRepository) CreateAuditLog(ctx context.Context, entry AuditLogEntry) error {
	const query = `
		INSERT INTO admin_audit_logs (actor_user_id, actor_name, action, target_type, target_id, summary, ip_address)
		VALUES ($1::uuid, $2, $3, $4, $5::uuid, $6, $7)
	`
	if _, err := r.pool.Exec(ctx, query, entry.ActorUserID, entry.ActorName, entry.Action, entry.TargetType, entry.TargetID, entry.Summary, entry.IPAddress); err != nil {
		return fmt.Errorf("insert admin audit log: %w", err)
	}
	return nil
}

func (r *RBACRepository) listRolesByUserIDs(ctx context.Context, userIDs []string) (map[string][]RoleSummary, error) {
	grouped := make(map[string][]RoleSummary, len(userIDs))
	if len(userIDs) == 0 {
		return grouped, nil
	}

	const query = `
		SELECT aur.admin_user_id::text, r.id::text, r.code, r.name, r.is_system, r.is_active
		FROM admin_user_roles aur
		JOIN roles r ON r.id = aur.role_id
		WHERE aur.admin_user_id = ANY($1::uuid[])
		ORDER BY r.is_system DESC, r.code ASC
	`
	rows, err := r.pool.Query(ctx, query, userIDs)
	if err != nil {
		return nil, fmt.Errorf("list roles for admin users: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var userID string
		var rs RoleSummary
		if err := rows.Scan(&userID, &rs.ID, &rs.Code, &rs.Name, &rs.IsSystem, &rs.IsActive); err != nil {
			return nil, fmt.Errorf("scan user role: %w", err)
		}
		grouped[userID] = append(grouped[userID], rs)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate user roles: %w", err)
	}
	return grouped, nil
}

func scanRoleSummaryRow(scanner interface{ Scan(dest ...any) error }) (RoleSummaryRow, error) {
	var row RoleSummaryRow
	err := scanner.Scan(
		&row.ID,
		&row.Code,
		&row.Name,
		&row.Description,
		&row.IsSystem,
		&row.IsActive,
		&row.PermissionCount,
		&row.UserCount,
		&row.CreatedAt,
		&row.UpdatedAt,
	)
	return row, err
}

func replaceRolePermissionsTx(ctx context.Context, tx pgx.Tx, roleID string, permissionIDs []string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM role_permissions WHERE role_id = $1::uuid`, roleID); err != nil {
		return fmt.Errorf("clear role permissions: %w", err)
	}
	if len(permissionIDs) == 0 {
		return nil
	}
	batch := &pgx.Batch{}
	for _, permID := range permissionIDs {
		batch.Queue(`INSERT INTO role_permissions (role_id, permission_id) VALUES ($1::uuid, $2::uuid) ON CONFLICT DO NOTHING`, roleID, permID)
	}
	br := tx.SendBatch(ctx, batch)
	if err := br.Close(); err != nil {
		return fmt.Errorf("insert role permissions: %w", err)
	}
	return nil
}

func replaceUserRolesTx(ctx context.Context, tx pgx.Tx, userID string, roleIDs []string, assignedBy string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM admin_user_roles WHERE admin_user_id = $1::uuid`, userID); err != nil {
		return fmt.Errorf("clear admin user roles: %w", err)
	}
	if len(roleIDs) == 0 {
		return nil
	}
	var assignedByPtr *string
	if strings.TrimSpace(assignedBy) != "" {
		clean := strings.TrimSpace(assignedBy)
		assignedByPtr = &clean
	}
	batch := &pgx.Batch{}
	for _, roleID := range roleIDs {
		batch.Queue(`INSERT INTO admin_user_roles (admin_user_id, role_id, assigned_by) VALUES ($1::uuid, $2::uuid, $3::uuid) ON CONFLICT DO NOTHING`, userID, roleID, assignedByPtr)
	}
	br := tx.SendBatch(ctx, batch)
	if err := br.Close(); err != nil {
		return fmt.Errorf("insert admin user roles: %w", err)
	}
	return nil
}

func bumpTokenVersionForRoleTx(ctx context.Context, tx pgx.Tx, roleID string) error {
	const query = `
		UPDATE admin_users u
		SET token_version = u.token_version + 1
		FROM admin_user_roles aur
		WHERE aur.admin_user_id = u.id
		  AND aur.role_id = $1::uuid
	`
	if _, err := tx.Exec(ctx, query, roleID); err != nil {
		return fmt.Errorf("bump token_version for role users: %w", err)
	}
	return nil
}

func isUserEffectiveSuperAdminTx(ctx context.Context, tx pgx.Tx, userID string, isActive, isSuperAdmin bool) (bool, error) {
	if !isActive {
		return false, nil
	}
	if isSuperAdmin {
		return true, nil
	}
	const query = `
		SELECT EXISTS(
			SELECT 1
			FROM admin_user_roles aur
			JOIN roles r ON r.id = aur.role_id
			WHERE aur.admin_user_id = $1::uuid
			  AND r.code = 'super_admin'
			  AND r.is_active = TRUE
		)
	`
	var hasRole bool
	if err := tx.QueryRow(ctx, query, userID).Scan(&hasRole); err != nil {
		return false, fmt.Errorf("check super_admin role for user: %w", err)
	}
	return hasRole, nil
}

func countOtherActiveSuperAdminsTx(ctx context.Context, tx pgx.Tx, excludeUserID string) (int, error) {
	const query = `
		SELECT COUNT(DISTINCT u.id)
		FROM admin_users u
		LEFT JOIN admin_user_roles aur ON aur.admin_user_id = u.id
		LEFT JOIN roles r ON r.id = aur.role_id AND r.is_active = TRUE AND r.code = 'super_admin'
		WHERE u.id <> $1::uuid
		  AND u.is_active = TRUE
		  AND (u.is_super_admin = TRUE OR r.id IS NOT NULL)
	`
	var count int
	if err := tx.QueryRow(ctx, query, excludeUserID).Scan(&count); err != nil {
		return 0, fmt.Errorf("count other active super admins: %w", err)
	}
	return count, nil
}
