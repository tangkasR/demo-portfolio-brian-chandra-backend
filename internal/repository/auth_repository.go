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
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// AuthRepository performs parameterized SQL queries against admin_users.
type AuthRepository struct {
	pool *pgxpool.Pool
}

// NewAuthRepository constructs an AuthRepository backed by a pgxpool.Pool.
func NewAuthRepository(pool *pgxpool.Pool) *AuthRepository {
	return &AuthRepository{pool: pool}
}

// FindByUsername retrieves an admin user by unique username.
func (r *AuthRepository) FindByUsername(ctx context.Context, username string) (AdminUser, error) {
	const query = `
		SELECT id::text, username, password_hash, created_at, updated_at
		FROM admin_users
		WHERE username = $1
	`

	var user AdminUser
	err := r.pool.QueryRow(ctx, query, username).Scan(
		&user.ID,
		&user.Username,
		&user.PasswordHash,
		&user.CreatedAt,
		&user.UpdatedAt,
	)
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
	const query = `
		SELECT id::text, username, password_hash, created_at, updated_at
		FROM admin_users
		WHERE id = $1::uuid
	`

	var user AdminUser
	err := r.pool.QueryRow(ctx, query, id).Scan(
		&user.ID,
		&user.Username,
		&user.PasswordHash,
		&user.CreatedAt,
		&user.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AdminUser{}, ErrNotFound
		}
		return AdminUser{}, fmt.Errorf("find admin by id: %w", err)
	}

	return user, nil
}

// CreateIfNotExists inserts an initial admin user idempotently using ON CONFLICT DO NOTHING.
// It returns true if a new row was inserted, or false if the username already existed.
func (r *AuthRepository) CreateIfNotExists(ctx context.Context, username, passwordHash string) (bool, error) {
	const query = `
		INSERT INTO admin_users (username, password_hash)
		VALUES ($1, $2)
		ON CONFLICT (username) DO NOTHING
	`

	tag, err := r.pool.Exec(ctx, query, username, passwordHash)
	if err != nil {
		return false, fmt.Errorf("create initial admin user: %w", err)
	}

	return tag.RowsAffected() == 1, nil
}
