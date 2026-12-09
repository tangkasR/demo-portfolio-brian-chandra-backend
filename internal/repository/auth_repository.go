package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound indicates the requested database record does not exist.
var ErrNotFound = errors.New("record not found")

// AdminUser represents a row in the admin_users table.
type AdminUser struct {
	ID           string
	Username     string
	PasswordHash string `json:"-"`
	FullName     *string
	Email        *string
	IsActive     bool
	IsSuperAdmin bool
	TokenVersion int
	LastLoginAt  *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// RoleSummary represents a lightweight active role assignment for an admin user.
type RoleSummary struct {
	ID       string `json:"id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	IsSystem bool   `json:"is_system"`
	IsActive bool   `json:"-"`
}

const adminUserSelectColumns = `
	id::text, username, password_hash, full_name, email,
	is_active, is_super_admin, token_version, last_login_at, created_at, updated_at
`

// AuthRepository performs parameterized SQL queries against admin_users and RBAC role/permission tables.
type AuthRepository struct {
	pool *pgxpool.Pool
}

// NewAuthRepository constructs an AuthRepository backed by a pgxpool.Pool.
func NewAuthRepository(pool *pgxpool.Pool) *AuthRepository {
	return &AuthRepository{pool: pool}
}

func scanAdminUser(scanner interface{ Scan(dest ...any) error }) (AdminUser, error) {
	var user AdminUser
	err := scanner.Scan(
		&user.ID,
		&user.Username,
		&user.PasswordHash,
		&user.FullName,
		&user.Email,
		&user.IsActive,
		&user.IsSuperAdmin,
		&user.TokenVersion,
		&user.LastLoginAt,
		&user.CreatedAt,
		&user.UpdatedAt,
	)
	return user, err
}

// FindByUsername retrieves an admin user by unique username.
func (r *AuthRepository) FindByUsername(ctx context.Context, username string) (AdminUser, error) {
	query := fmt.Sprintf(`
		SELECT %s
		FROM admin_users
		WHERE username = $1
	`, adminUserSelectColumns)

	user, err := scanAdminUser(r.pool.QueryRow(ctx, query, username))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AdminUser{}, ErrNotFound
		}
		return AdminUser{}, fmt.Errorf("find admin by username: %w", err)
	}

	return user, nil
}

// FindByID retrieves an admin user by UUID.
func (r *AuthRepository) FindByID(ctx context.Context, id string) (AdminUser, error) {
	query := fmt.Sprintf(`
		SELECT %s
		FROM admin_users
		WHERE id = $1::uuid
	`, adminUserSelectColumns)

	user, err := scanAdminUser(r.pool.QueryRow(ctx, query, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AdminUser{}, ErrNotFound
		}
		return AdminUser{}, fmt.Errorf("find admin by id: %w", err)
	}

	return user, nil
}

// GetActiveRolesAndPermissions retrieves active roles assigned to userID and their union of permission codes.
func (r *AuthRepository) GetActiveRolesAndPermissions(ctx context.Context, userID string) ([]RoleSummary, []string, error) {
	const rolesQuery = `
		SELECT r.id::text, r.code, r.name, r.is_system, r.is_active
		FROM admin_user_roles aur
		JOIN roles r ON r.id = aur.role_id
		WHERE aur.admin_user_id = $1::uuid
		  AND r.is_active = TRUE
		ORDER BY r.is_system DESC, r.code ASC
	`

	roleRows, err := r.pool.Query(ctx, rolesQuery, userID)
	if err != nil {
		return nil, nil, fmt.Errorf("list admin active roles: %w", err)
	}
	defer roleRows.Close()

	roles := make([]RoleSummary, 0)
	for roleRows.Next() {
		var rs RoleSummary
		if err := roleRows.Scan(&rs.ID, &rs.Code, &rs.Name, &rs.IsSystem, &rs.IsActive); err != nil {
			return nil, nil, fmt.Errorf("scan admin role: %w", err)
		}
		roles = append(roles, rs)
	}
	if err := roleRows.Err(); err != nil {
		return nil, nil, fmt.Errorf("iterate admin roles: %w", err)
	}

	const permsQuery = `
		SELECT DISTINCT p.code
		FROM admin_user_roles aur
		JOIN roles r ON r.id = aur.role_id
		JOIN role_permissions rp ON rp.role_id = r.id
		JOIN permissions p ON p.id = rp.permission_id
		WHERE aur.admin_user_id = $1::uuid
		  AND r.is_active = TRUE
		ORDER BY p.code ASC
	`

	permRows, err := r.pool.Query(ctx, permsQuery, userID)
	if err != nil {
		return nil, nil, fmt.Errorf("list admin permissions: %w", err)
	}
	defer permRows.Close()

	perms := make([]string, 0)
	for permRows.Next() {
		var code string
		if err := permRows.Scan(&code); err != nil {
			return nil, nil, fmt.Errorf("scan admin permission code: %w", err)
		}
		perms = append(perms, code)
	}
	if err := permRows.Err(); err != nil {
		return nil, nil, fmt.Errorf("iterate admin permission codes: %w", err)
	}

	return roles, perms, nil
}

// UpdateLastLoginAt records the timestamp of the latest successful login.
func (r *AuthRepository) UpdateLastLoginAt(ctx context.Context, userID string, at time.Time) error {
	const query = `
		UPDATE admin_users
		SET last_login_at = $2
		WHERE id = $1::uuid
	`
	if _, err := r.pool.Exec(ctx, query, userID, at); err != nil {
		return fmt.Errorf("update admin last_login_at: %w", err)
	}
	return nil
}

// IncrementTokenVersion invalidates all previously issued JWT tokens for userID.
func (r *AuthRepository) IncrementTokenVersion(ctx context.Context, userID string) error {
	const query = `
		UPDATE admin_users
		SET token_version = token_version + 1
		WHERE id = $1::uuid
	`
	tag, err := r.pool.Exec(ctx, query, userID)
	if err != nil {
		return fmt.Errorf("increment admin token_version: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// CreateIfNotExists inserts an initial super admin user idempotently using ON CONFLICT DO NOTHING.
// It returns true if a new row was inserted, or false if the username already existed.
func (r *AuthRepository) CreateIfNotExists(ctx context.Context, username, passwordHash string) (bool, error) {
	const query = `
		INSERT INTO admin_users (username, password_hash, is_active, is_super_admin, token_version)
		VALUES ($1, $2, TRUE, TRUE, 1)
		ON CONFLICT (username) DO NOTHING
	`

	tag, err := r.pool.Exec(ctx, query, username, passwordHash)
	if err != nil {
		return false, fmt.Errorf("create initial admin user: %w", err)
	}

	return tag.RowsAffected() == 1, nil
}
