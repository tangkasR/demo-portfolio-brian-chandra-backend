package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PhotographyService represents a row in the services table.
type PhotographyService struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	SortOrder   int       `json:"sort_order"`
	IsActive    bool      `json:"is_active"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// ServiceRepository performs parameterized SQL operations on services.
type ServiceRepository struct {
	pool *pgxpool.Pool
}

// NewServiceRepository constructs a ServiceRepository backed by a pgxpool.Pool.
func NewServiceRepository(pool *pgxpool.Pool) *ServiceRepository {
	return &ServiceRepository{pool: pool}
}

func scanPhotographyService(scanner interface{ Scan(dest ...any) error }) (PhotographyService, error) {
	var s PhotographyService
	err := scanner.Scan(
		&s.ID,
		&s.Title,
		&s.Description,
		&s.SortOrder,
		&s.IsActive,
		&s.CreatedAt,
		&s.UpdatedAt,
	)
	return s, err
}

// List returns paginated photography services ordered by sort_order, optionally filtered to active rows.
func (r *ServiceRepository) List(ctx context.Context, activeOnly bool, limit, offset int) ([]PhotographyService, int, error) {
	const countQuery = `
		SELECT COUNT(*)
		FROM services
		WHERE ($1::boolean = FALSE OR is_active = TRUE)
	`

	var total int
	if err := r.pool.QueryRow(ctx, countQuery, activeOnly).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count services: %w", err)
	}

	const listQuery = `
		SELECT id::text, title, description, sort_order, is_active, created_at, updated_at
		FROM services
		WHERE ($1::boolean = FALSE OR is_active = TRUE)
		ORDER BY sort_order ASC, created_at ASC
		LIMIT $2 OFFSET $3
	`

	rows, err := r.pool.Query(ctx, listQuery, activeOnly, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list services: %w", err)
	}
	defer rows.Close()

	items := make([]PhotographyService, 0)
	for rows.Next() {
		s, err := scanPhotographyService(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scan service: %w", err)
		}
		items = append(items, s)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate services: %w", err)
	}

	return items, total, nil
}

// Create inserts a new photography service row.
func (r *ServiceRepository) Create(ctx context.Context, s PhotographyService) (PhotographyService, error) {
	const query = `
		INSERT INTO services (title, description, sort_order, is_active)
		VALUES ($1, $2, $3, $4)
		RETURNING id::text, title, description, sort_order, is_active, created_at, updated_at
	`

	created, err := scanPhotographyService(r.pool.QueryRow(ctx, query, s.Title, s.Description, s.SortOrder, s.IsActive))
	if err != nil {
		return PhotographyService{}, fmt.Errorf("create service: %w", err)
	}

	return created, nil
}

// Update updates an existing photography service row by UUID.
func (r *ServiceRepository) Update(ctx context.Context, s PhotographyService) (PhotographyService, error) {
	const query = `
		UPDATE services
		SET title = $2,
		    description = $3,
		    sort_order = $4,
		    is_active = $5
		WHERE id = $1::uuid
		RETURNING id::text, title, description, sort_order, is_active, created_at, updated_at
	`

	updated, err := scanPhotographyService(r.pool.QueryRow(ctx, query, s.ID, s.Title, s.Description, s.SortOrder, s.IsActive))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PhotographyService{}, ErrNotFound
		}
		return PhotographyService{}, fmt.Errorf("update service: %w", err)
	}

	return updated, nil
}

// Delete removes a photography service row by UUID.
func (r *ServiceRepository) Delete(ctx context.Context, id string) error {
	const query = `DELETE FROM services WHERE id = $1::uuid`

	tag, err := r.pool.Exec(ctx, query, id)
	if err != nil {
		return fmt.Errorf("delete service: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}

	return nil
}
