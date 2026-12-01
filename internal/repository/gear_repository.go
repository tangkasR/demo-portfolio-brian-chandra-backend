package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Gear represents a row in the gears table.
type Gear struct {
	ID             string
	Title          string
	Description    *string
	ImageObjectKey string
	ImageWidth     *int
	ImageHeight    *int
	HasWatermark   bool
	SortOrder      int
	IsActive       bool
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// GearRepository performs parameterized SQL operations on gears.
type GearRepository struct {
	pool *pgxpool.Pool
}

// NewGearRepository constructs a GearRepository backed by a pgxpool.Pool.
func NewGearRepository(pool *pgxpool.Pool) *GearRepository {
	return &GearRepository{pool: pool}
}

func scanGear(scanner interface{ Scan(dest ...any) error }) (Gear, error) {
	var g Gear
	err := scanner.Scan(
		&g.ID,
		&g.Title,
		&g.Description,
		&g.ImageObjectKey,
		&g.ImageWidth,
		&g.ImageHeight,
		&g.HasWatermark,
		&g.SortOrder,
		&g.IsActive,
		&g.CreatedAt,
		&g.UpdatedAt,
	)
	return g, err
}

// List returns paginated gears ordered by sort_order, optionally filtered to active rows.
func (r *GearRepository) List(ctx context.Context, activeOnly bool, limit, offset int) ([]Gear, int, error) {
	const countQuery = `
		SELECT COUNT(*)
		FROM gears
		WHERE ($1::boolean = FALSE OR is_active = TRUE)
	`

	var total int
	if err := r.pool.QueryRow(ctx, countQuery, activeOnly).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count gears: %w", err)
	}

	const listQuery = `
		SELECT id::text, title, description, image_object_key, image_width, image_height,
		       has_watermark, sort_order, is_active, created_at, updated_at
		FROM gears
		WHERE ($1::boolean = FALSE OR is_active = TRUE)
		ORDER BY sort_order ASC, created_at ASC
		LIMIT $2 OFFSET $3
	`

	rows, err := r.pool.Query(ctx, listQuery, activeOnly, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list gears: %w", err)
	}
	defer rows.Close()

	items := make([]Gear, 0)
	for rows.Next() {
		g, err := scanGear(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scan gear: %w", err)
		}
		items = append(items, g)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate gears: %w", err)
	}

	return items, total, nil
}

// GetByID retrieves a single gear row by UUID.
func (r *GearRepository) GetByID(ctx context.Context, id string) (Gear, error) {
	const query = `
		SELECT id::text, title, description, image_object_key, image_width, image_height,
		       has_watermark, sort_order, is_active, created_at, updated_at
		FROM gears
		WHERE id = $1::uuid
	`

	g, err := scanGear(r.pool.QueryRow(ctx, query, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Gear{}, ErrNotFound
		}
		return Gear{}, fmt.Errorf("get gear by id: %w", err)
	}

	return g, nil
}

// Create inserts a new gear row.
func (r *GearRepository) Create(ctx context.Context, g Gear) (Gear, error) {
	const query = `
		INSERT INTO gears (
			title, description, image_object_key, image_width, image_height,
			has_watermark, sort_order, is_active
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id::text, title, description, image_object_key, image_width, image_height,
		          has_watermark, sort_order, is_active, created_at, updated_at
	`

	created, err := scanGear(r.pool.QueryRow(
		ctx,
		query,
		g.Title,
		g.Description,
		g.ImageObjectKey,
		g.ImageWidth,
		g.ImageHeight,
		g.HasWatermark,
		g.SortOrder,
		g.IsActive,
	))
	if err != nil {
		return Gear{}, fmt.Errorf("create gear: %w", err)
	}

	return created, nil
}

// Update modifies an existing gear row by UUID.
func (r *GearRepository) Update(ctx context.Context, g Gear) (Gear, error) {
	const query = `
		UPDATE gears
		SET title = $2,
		    description = $3,
		    image_object_key = $4,
		    image_width = $5,
		    image_height = $6,
		    has_watermark = $7,
		    sort_order = $8,
		    is_active = $9
		WHERE id = $1::uuid
		RETURNING id::text, title, description, image_object_key, image_width, image_height,
		          has_watermark, sort_order, is_active, created_at, updated_at
	`

	updated, err := scanGear(r.pool.QueryRow(
		ctx,
		query,
		g.ID,
		g.Title,
		g.Description,
		g.ImageObjectKey,
		g.ImageWidth,
		g.ImageHeight,
		g.HasWatermark,
		g.SortOrder,
		g.IsActive,
	))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Gear{}, ErrNotFound
		}
		return Gear{}, fmt.Errorf("update gear: %w", err)
	}

	return updated, nil
}

// Delete removes a gear row by UUID and returns its image_object_key for storage cleanup.
func (r *GearRepository) Delete(ctx context.Context, id string) (string, error) {
	const query = `
		DELETE FROM gears
		WHERE id = $1::uuid
		RETURNING image_object_key
	`

	var objectKey string
	err := r.pool.QueryRow(ctx, query, id).Scan(&objectKey)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("delete gear: %w", err)
	}

	return objectKey, nil
}
