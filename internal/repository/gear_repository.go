package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Gear represents a parent gear category row in the gears table.
type Gear struct {
	ID          string
	Title       string
	Description *string
	SortOrder   int
	IsActive    bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// GearItem represents a child equipment row in the gear_items table.
type GearItem struct {
	ID             string
	GearID         string
	Name           string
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

const (
	gearSelectColumns     = `id::text, title, description, sort_order, is_active, created_at, updated_at`
	gearItemSelectColumns = `id::text, gear_id::text, name, description, image_object_key, image_width, image_height, has_watermark, sort_order, is_active, created_at, updated_at`
)

// GearRepository performs parameterized SQL operations on gears and gear_items.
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
		&g.SortOrder,
		&g.IsActive,
		&g.CreatedAt,
		&g.UpdatedAt,
	)
	return g, err
}

func scanGearItem(scanner interface{ Scan(dest ...any) error }) (GearItem, error) {
	var item GearItem
	err := scanner.Scan(
		&item.ID,
		&item.GearID,
		&item.Name,
		&item.Description,
		&item.ImageObjectKey,
		&item.ImageWidth,
		&item.ImageHeight,
		&item.HasWatermark,
		&item.SortOrder,
		&item.IsActive,
		&item.CreatedAt,
		&item.UpdatedAt,
	)
	return item, err
}

// List returns paginated gear categories ordered by sort_order, optionally filtered to active rows.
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

	listQuery := fmt.Sprintf(`
		SELECT %s
		FROM gears
		WHERE ($1::boolean = FALSE OR is_active = TRUE)
		ORDER BY sort_order ASC, created_at ASC
		LIMIT $2 OFFSET $3
	`, gearSelectColumns)

	rows, err := r.pool.Query(ctx, listQuery, activeOnly, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list gears: %w", err)
	}
	defer rows.Close()

	gears := make([]Gear, 0)
	for rows.Next() {
		g, err := scanGear(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scan gear: %w", err)
		}
		gears = append(gears, g)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate gears: %w", err)
	}

	return gears, total, nil
}

// GetByID retrieves a single gear category row by UUID.
func (r *GearRepository) GetByID(ctx context.Context, id string) (Gear, error) {
	query := fmt.Sprintf(`
		SELECT %s
		FROM gears
		WHERE id = $1::uuid
	`, gearSelectColumns)

	g, err := scanGear(r.pool.QueryRow(ctx, query, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Gear{}, ErrNotFound
		}
		return Gear{}, fmt.Errorf("get gear by id: %w", err)
	}

	return g, nil
}

// Create inserts a new gear category row.
func (r *GearRepository) Create(ctx context.Context, g Gear) (Gear, error) {
	query := fmt.Sprintf(`
		INSERT INTO gears (
			title, description, sort_order, is_active
		)
		VALUES ($1, $2, $3, $4)
		RETURNING %s
	`, gearSelectColumns)

	created, err := scanGear(r.pool.QueryRow(
		ctx,
		query,
		g.Title,
		g.Description,
		g.SortOrder,
		g.IsActive,
	))
	if err != nil {
		return Gear{}, fmt.Errorf("create gear: %w", err)
	}

	return created, nil
}

// Update modifies an existing gear category row by UUID.
func (r *GearRepository) Update(ctx context.Context, g Gear) (Gear, error) {
	query := fmt.Sprintf(`
		UPDATE gears
		SET title = $2,
		    description = $3,
		    sort_order = $4,
		    is_active = $5
		WHERE id = $1::uuid
		RETURNING %s
	`, gearSelectColumns)

	updated, err := scanGear(r.pool.QueryRow(
		ctx,
		query,
		g.ID,
		g.Title,
		g.Description,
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

// DeleteWithMediaKeys atomically collects all child gear item image object keys,
// deletes the parent gear category (cascading gear_items), and returns all object keys for cleanup.
func (r *GearRepository) DeleteWithMediaKeys(ctx context.Context, id string) ([]string, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin delete gear tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	const listKeysQuery = `
		SELECT image_object_key
		FROM gear_items
		WHERE gear_id = $1::uuid
	`

	rows, err := tx.Query(ctx, listKeysQuery, id)
	if err != nil {
		return nil, fmt.Errorf("fetch gear item keys before delete: %w", err)
	}

	keys := make([]string, 0)
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan gear item object key: %w", err)
		}
		keys = append(keys, key)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("iterate gear item object keys: %w", err)
	}
	rows.Close()

	const deleteGearQuery = `
		DELETE FROM gears
		WHERE id = $1::uuid
		RETURNING id::text
	`

	var deletedID string
	if err := tx.QueryRow(ctx, deleteGearQuery, id).Scan(&deletedID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("delete gear: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit delete gear tx: %w", err)
	}

	return keys, nil
}

// ListItemsByGearIDs batch-fetches gear items for the given parent gear IDs, grouped by gear_id.
func (r *GearRepository) ListItemsByGearIDs(ctx context.Context, gearIDs []string, activeOnly bool) (map[string][]GearItem, error) {
	grouped := make(map[string][]GearItem, len(gearIDs))
	if len(gearIDs) == 0 {
		return grouped, nil
	}

	query := fmt.Sprintf(`
		SELECT %s
		FROM gear_items
		WHERE gear_id = ANY($1::uuid[])
		  AND ($2::boolean = FALSE OR is_active = TRUE)
		ORDER BY sort_order ASC, created_at ASC
	`, gearItemSelectColumns)

	rows, err := r.pool.Query(ctx, query, gearIDs, activeOnly)
	if err != nil {
		return nil, fmt.Errorf("list gear items: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		item, err := scanGearItem(rows)
		if err != nil {
			return nil, fmt.Errorf("scan gear item: %w", err)
		}
		grouped[item.GearID] = append(grouped[item.GearID], item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate gear items: %w", err)
	}

	return grouped, nil
}

// GetItemByID retrieves a single child gear item scoped to its parent gear category.
func (r *GearRepository) GetItemByID(ctx context.Context, gearID, itemID string) (GearItem, error) {
	query := fmt.Sprintf(`
		SELECT %s
		FROM gear_items
		WHERE id = $1::uuid AND gear_id = $2::uuid
	`, gearItemSelectColumns)

	item, err := scanGearItem(r.pool.QueryRow(ctx, query, itemID, gearID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return GearItem{}, ErrNotFound
		}
		return GearItem{}, fmt.Errorf("get gear item by id: %w", err)
	}

	return item, nil
}

// CreateItem inserts a new child gear item row under gear_id.
func (r *GearRepository) CreateItem(ctx context.Context, item GearItem) (GearItem, error) {
	query := fmt.Sprintf(`
		INSERT INTO gear_items (
			gear_id, name, description, image_object_key, image_width, image_height,
			has_watermark, sort_order, is_active
		)
		VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING %s
	`, gearItemSelectColumns)

	created, err := scanGearItem(r.pool.QueryRow(
		ctx,
		query,
		item.GearID,
		item.Name,
		item.Description,
		item.ImageObjectKey,
		item.ImageWidth,
		item.ImageHeight,
		item.HasWatermark,
		item.SortOrder,
		item.IsActive,
	))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return GearItem{}, ErrNotFound
		}
		return GearItem{}, fmt.Errorf("create gear item: %w", err)
	}

	return created, nil
}

// UpdateItem modifies an existing child gear item scoped to its parent gear category.
func (r *GearRepository) UpdateItem(ctx context.Context, item GearItem) (GearItem, error) {
	query := fmt.Sprintf(`
		UPDATE gear_items
		SET name = $3,
		    description = $4,
		    image_object_key = $5,
		    image_width = $6,
		    image_height = $7,
		    has_watermark = $8,
		    sort_order = $9,
		    is_active = $10
		WHERE id = $1::uuid AND gear_id = $2::uuid
		RETURNING %s
	`, gearItemSelectColumns)

	updated, err := scanGearItem(r.pool.QueryRow(
		ctx,
		query,
		item.ID,
		item.GearID,
		item.Name,
		item.Description,
		item.ImageObjectKey,
		item.ImageWidth,
		item.ImageHeight,
		item.HasWatermark,
		item.SortOrder,
		item.IsActive,
	))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return GearItem{}, ErrNotFound
		}
		return GearItem{}, fmt.Errorf("update gear item: %w", err)
	}

	return updated, nil
}

// DeleteItem removes a child gear item and returns its image_object_key for storage cleanup.
func (r *GearRepository) DeleteItem(ctx context.Context, gearID, itemID string) (string, error) {
	const query = `
		DELETE FROM gear_items
		WHERE id = $1::uuid AND gear_id = $2::uuid
		RETURNING image_object_key
	`

	var objectKey string
	if err := r.pool.QueryRow(ctx, query, itemID, gearID).Scan(&objectKey); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("delete gear item: %w", err)
	}

	return objectKey, nil
}
