package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Advantage represents a row in the advantages table.
type Advantage struct {
	ID          string    `json:"id"`
	PointText   string    `json:"point_text"`
	Description *string   `json:"description"`
	SortOrder   int       `json:"sort_order"`
	IsActive    bool      `json:"is_active"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// AdvantageReorderItem maps an advantage ID to its new sort_order.
type AdvantageReorderItem struct {
	ID        string
	SortOrder int
}

// AdvantageRepository performs parameterized SQL operations on advantages.
type AdvantageRepository struct {
	pool *pgxpool.Pool
}

// NewAdvantageRepository constructs an AdvantageRepository backed by a pgxpool.Pool.
func NewAdvantageRepository(pool *pgxpool.Pool) *AdvantageRepository {
	return &AdvantageRepository{pool: pool}
}

func scanAdvantage(scanner interface{ Scan(dest ...any) error }) (Advantage, error) {
	var a Advantage
	err := scanner.Scan(
		&a.ID,
		&a.PointText,
		&a.Description,
		&a.SortOrder,
		&a.IsActive,
		&a.CreatedAt,
		&a.UpdatedAt,
	)
	return a, err
}

// List returns paginated advantages ordered by sort_order, optionally filtered to active rows.
func (r *AdvantageRepository) List(ctx context.Context, activeOnly bool, limit, offset int) ([]Advantage, int, error) {
	const countQuery = `
		SELECT COUNT(*)
		FROM advantages
		WHERE ($1::boolean = FALSE OR is_active = TRUE)
	`

	var total int
	if err := r.pool.QueryRow(ctx, countQuery, activeOnly).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count advantages: %w", err)
	}

	const listQuery = `
		SELECT id::text, point_text, description, sort_order, is_active, created_at, updated_at
		FROM advantages
		WHERE ($1::boolean = FALSE OR is_active = TRUE)
		ORDER BY sort_order ASC, created_at ASC
		LIMIT $2 OFFSET $3
	`

	rows, err := r.pool.Query(ctx, listQuery, activeOnly, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list advantages: %w", err)
	}
	defer rows.Close()

	items := make([]Advantage, 0)
	for rows.Next() {
		a, err := scanAdvantage(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scan advantage: %w", err)
		}
		items = append(items, a)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate advantages: %w", err)
	}

	return items, total, nil
}

// Create inserts a new advantage row.
func (r *AdvantageRepository) Create(ctx context.Context, a Advantage) (Advantage, error) {
	const query = `
		INSERT INTO advantages (point_text, description, sort_order, is_active)
		VALUES ($1, $2, $3, $4)
		RETURNING id::text, point_text, description, sort_order, is_active, created_at, updated_at
	`

	created, err := scanAdvantage(r.pool.QueryRow(ctx, query, a.PointText, a.Description, a.SortOrder, a.IsActive))
	if err != nil {
		return Advantage{}, fmt.Errorf("create advantage: %w", err)
	}

	return created, nil
}

// Update updates an existing advantage row by UUID.
func (r *AdvantageRepository) Update(ctx context.Context, a Advantage) (Advantage, error) {
	const query = `
		UPDATE advantages
		SET point_text = $2,
		    description = $3,
		    sort_order = $4,
		    is_active = $5
		WHERE id = $1::uuid
		RETURNING id::text, point_text, description, sort_order, is_active, created_at, updated_at
	`

	updated, err := scanAdvantage(r.pool.QueryRow(ctx, query, a.ID, a.PointText, a.Description, a.SortOrder, a.IsActive))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Advantage{}, ErrNotFound
		}
		return Advantage{}, fmt.Errorf("update advantage: %w", err)
	}

	return updated, nil
}

// Delete removes an advantage row by UUID.
func (r *AdvantageRepository) Delete(ctx context.Context, id string) error {
	const query = `DELETE FROM advantages WHERE id = $1::uuid`

	tag, err := r.pool.Exec(ctx, query, id)
	if err != nil {
		return fmt.Errorf("delete advantage: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}

	return nil
}

// Reorder atomically updates sort_order for multiple advantages inside a single transaction.
func (r *AdvantageRepository) Reorder(ctx context.Context, items []AdvantageReorderItem) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin reorder advantages tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	const query = `
		UPDATE advantages
		SET sort_order = $2
		WHERE id = $1::uuid
	`

	for _, item := range items {
		tag, err := tx.Exec(ctx, query, item.ID, item.SortOrder)
		if err != nil {
			return fmt.Errorf("update advantage sort_order: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit reorder advantages tx: %w", err)
	}

	return nil
}
