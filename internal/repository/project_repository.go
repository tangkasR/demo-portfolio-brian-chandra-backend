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

// ErrConflict indicates a uniqueness constraint violation (such as duplicate project slug).
var ErrConflict = errors.New("resource conflict")

// Project represents a row in the projects table.
type Project struct {
	ID                  string
	Slug                string
	Title               string
	Description         *string
	EventDate           *time.Time
	Location            *string
	CoverImageObjectKey *string
	CoverImageWidth     *int
	CoverImageHeight    *int
	CoverHasWatermark   bool
	VideoObjectKey      *string
	VideoSizeBytes      *int64
	VideoMimeType       *string
	IsFeatured          bool
	IsPublished         bool
	SortOrder           int
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// ProjectImage represents a row in the project_images gallery table.
type ProjectImage struct {
	ID             string
	ProjectID      string
	Caption        *string
	ImageObjectKey string
	ImageWidth     *int
	ImageHeight    *int
	HasWatermark   bool
	SortOrder      int
	CreatedAt      time.Time
}

// ProjectListFilter filters and paginates project queries.
type ProjectListFilter struct {
	PublishedOnly bool
	FeaturedOnly  *bool
	Limit         int
	Offset        int
}

// DeletedProjectMedia collects all storage object keys associated with a deleted project.
type DeletedProjectMedia struct {
	CoverImageObjectKey    *string
	VideoObjectKey         *string
	GalleryImageObjectKeys []string
}

// ProjectRepository performs parameterized PostgreSQL operations on projects and project_images.
type ProjectRepository struct {
	pool *pgxpool.Pool
}

// NewProjectRepository constructs a ProjectRepository backed by a pgxpool.Pool.
func NewProjectRepository(pool *pgxpool.Pool) *ProjectRepository {
	return &ProjectRepository{pool: pool}
}

const projectSelectColumns = `
	id::text, slug, title, description, event_date, location,
	cover_image_object_key, cover_image_width, cover_image_height, cover_has_watermark,
	video_object_key, video_size_bytes, video_mime_type,
	is_featured, is_published, sort_order, created_at, updated_at
`

func scanProject(scanner interface{ Scan(dest ...any) error }) (Project, error) {
	var p Project
	err := scanner.Scan(
		&p.ID,
		&p.Slug,
		&p.Title,
		&p.Description,
		&p.EventDate,
		&p.Location,
		&p.CoverImageObjectKey,
		&p.CoverImageWidth,
		&p.CoverImageHeight,
		&p.CoverHasWatermark,
		&p.VideoObjectKey,
		&p.VideoSizeBytes,
		&p.VideoMimeType,
		&p.IsFeatured,
		&p.IsPublished,
		&p.SortOrder,
		&p.CreatedAt,
		&p.UpdatedAt,
	)
	return p, err
}

func scanProjectImage(scanner interface{ Scan(dest ...any) error }) (ProjectImage, error) {
	var img ProjectImage
	err := scanner.Scan(
		&img.ID,
		&img.ProjectID,
		&img.Caption,
		&img.ImageObjectKey,
		&img.ImageWidth,
		&img.ImageHeight,
		&img.HasWatermark,
		&img.SortOrder,
		&img.CreatedAt,
	)
	return img, err
}

// List returns paginated projects filtered by publication and featured flags.
func (r *ProjectRepository) List(ctx context.Context, filter ProjectListFilter) ([]Project, int, error) {
	const countQuery = `
		SELECT COUNT(*)
		FROM projects
		WHERE ($1::boolean = FALSE OR is_published = TRUE)
		  AND ($2::boolean IS NULL OR is_featured = $2)
	`

	var total int
	if err := r.pool.QueryRow(ctx, countQuery, filter.PublishedOnly, filter.FeaturedOnly).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count projects: %w", err)
	}

	listQuery := fmt.Sprintf(`
		SELECT %s
		FROM projects
		WHERE ($1::boolean = FALSE OR is_published = TRUE)
		  AND ($2::boolean IS NULL OR is_featured = $2)
		ORDER BY sort_order ASC, created_at DESC
		LIMIT $3 OFFSET $4
	`, projectSelectColumns)

	rows, err := r.pool.Query(ctx, listQuery, filter.PublishedOnly, filter.FeaturedOnly, filter.Limit, filter.Offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list projects: %w", err)
	}
	defer rows.Close()

	items := make([]Project, 0)
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scan project: %w", err)
		}
		items = append(items, p)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate projects: %w", err)
	}

	return items, total, nil
}

// GetBySlug retrieves a project by its unique slug.
func (r *ProjectRepository) GetBySlug(ctx context.Context, slug string, publishedOnly bool) (Project, error) {
	query := fmt.Sprintf(`
		SELECT %s
		FROM projects
		WHERE slug = $1
		  AND ($2::boolean = FALSE OR is_published = TRUE)
	`, projectSelectColumns)

	p, err := scanProject(r.pool.QueryRow(ctx, query, slug, publishedOnly))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Project{}, ErrNotFound
		}
		return Project{}, fmt.Errorf("get project by slug: %w", err)
	}
	return p, nil
}

// GetByID retrieves a project by UUID.
func (r *ProjectRepository) GetByID(ctx context.Context, id string) (Project, error) {
	query := fmt.Sprintf(`
		SELECT %s
		FROM projects
		WHERE id = $1::uuid
	`, projectSelectColumns)

	p, err := scanProject(r.pool.QueryRow(ctx, query, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Project{}, ErrNotFound
		}
		return Project{}, fmt.Errorf("get project by id: %w", err)
	}
	return p, nil
}

// SlugExists reports whether slug is already used by a project other than excludeID.
func (r *ProjectRepository) SlugExists(ctx context.Context, slug, excludeID string) (bool, error) {
	const query = `
		SELECT EXISTS (
			SELECT 1
			FROM projects
			WHERE slug = $1
			  AND ($2 = '' OR id <> $2::uuid)
		)
	`

	var exists bool
	if err := r.pool.QueryRow(ctx, query, slug, excludeID).Scan(&exists); err != nil {
		return false, fmt.Errorf("check project slug existence: %w", err)
	}
	return exists, nil
}

// Create inserts a new project row with an explicit UUID.
func (r *ProjectRepository) Create(ctx context.Context, p Project) (Project, error) {
	query := fmt.Sprintf(`
		INSERT INTO projects (
			id, slug, title, description, event_date, location,
			cover_image_object_key, cover_image_width, cover_image_height, cover_has_watermark,
			video_object_key, video_size_bytes, video_mime_type,
			is_featured, is_published, sort_order
		)
		VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
		RETURNING %s
	`, projectSelectColumns)

	created, err := scanProject(r.pool.QueryRow(
		ctx,
		query,
		p.ID,
		p.Slug,
		p.Title,
		p.Description,
		p.EventDate,
		p.Location,
		p.CoverImageObjectKey,
		p.CoverImageWidth,
		p.CoverImageHeight,
		p.CoverHasWatermark,
		p.VideoObjectKey,
		p.VideoSizeBytes,
		p.VideoMimeType,
		p.IsFeatured,
		p.IsPublished,
		p.SortOrder,
	))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return Project{}, ErrConflict
		}
		return Project{}, fmt.Errorf("create project: %w", err)
	}
	return created, nil
}

// Update modifies an existing project row by UUID.
func (r *ProjectRepository) Update(ctx context.Context, p Project) (Project, error) {
	query := fmt.Sprintf(`
		UPDATE projects
		SET slug = $2,
		    title = $3,
		    description = $4,
		    event_date = $5,
		    location = $6,
		    cover_image_object_key = $7,
		    cover_image_width = $8,
		    cover_image_height = $9,
		    cover_has_watermark = $10,
		    video_object_key = $11,
		    video_size_bytes = $12,
		    video_mime_type = $13,
		    is_featured = $14,
		    is_published = $15,
		    sort_order = $16
		WHERE id = $1::uuid
		RETURNING %s
	`, projectSelectColumns)

	updated, err := scanProject(r.pool.QueryRow(
		ctx,
		query,
		p.ID,
		p.Slug,
		p.Title,
		p.Description,
		p.EventDate,
		p.Location,
		p.CoverImageObjectKey,
		p.CoverImageWidth,
		p.CoverImageHeight,
		p.CoverHasWatermark,
		p.VideoObjectKey,
		p.VideoSizeBytes,
		p.VideoMimeType,
		p.IsFeatured,
		p.IsPublished,
		p.SortOrder,
	))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Project{}, ErrNotFound
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return Project{}, ErrConflict
		}
		return Project{}, fmt.Errorf("update project: %w", err)
	}
	return updated, nil
}

// DeleteWithMediaKeys atomically collects all gallery image object keys, deletes the project
// (cascading project_images), and returns all associated storage object keys for cleanup.
func (r *ProjectRepository) DeleteWithMediaKeys(ctx context.Context, id string) (DeletedProjectMedia, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return DeletedProjectMedia{}, fmt.Errorf("begin delete project tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	const listGalleryKeysQuery = `
		SELECT image_object_key
		FROM project_images
		WHERE project_id = $1::uuid
	`

	rows, err := tx.Query(ctx, listGalleryKeysQuery, id)
	if err != nil {
		return DeletedProjectMedia{}, fmt.Errorf("fetch gallery keys before project delete: %w", err)
	}

	var galleryKeys []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			rows.Close()
			return DeletedProjectMedia{}, fmt.Errorf("scan gallery object key: %w", err)
		}
		galleryKeys = append(galleryKeys, key)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return DeletedProjectMedia{}, fmt.Errorf("iterate gallery object keys: %w", err)
	}
	rows.Close()

	const deleteProjectQuery = `
		DELETE FROM projects
		WHERE id = $1::uuid
		RETURNING cover_image_object_key, video_object_key
	`

	var res DeletedProjectMedia
	res.GalleryImageObjectKeys = galleryKeys

	if err := tx.QueryRow(ctx, deleteProjectQuery, id).Scan(&res.CoverImageObjectKey, &res.VideoObjectKey); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return DeletedProjectMedia{}, ErrNotFound
		}
		return DeletedProjectMedia{}, fmt.Errorf("delete project: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return DeletedProjectMedia{}, fmt.Errorf("commit delete project tx: %w", err)
	}

	return res, nil
}

// ListPublishedByIDs returns all published projects ordered by sort_order, or only those
// matching allowedIDs when non-empty.
func (r *ProjectRepository) ListPublishedByIDs(ctx context.Context, allowedIDs []string) ([]Project, error) {
	var (
		rows pgx.Rows
		err  error
	)
	if len(allowedIDs) == 0 {
		query := fmt.Sprintf(`
			SELECT %s
			FROM projects
			WHERE is_published = TRUE
			ORDER BY sort_order ASC, created_at DESC
		`, projectSelectColumns)
		rows, err = r.pool.Query(ctx, query)
	} else {
		query := fmt.Sprintf(`
			SELECT %s
			FROM projects
			WHERE is_published = TRUE
			  AND id = ANY($1::uuid[])
			ORDER BY sort_order ASC, created_at DESC
		`, projectSelectColumns)
		rows, err = r.pool.Query(ctx, query, allowedIDs)
	}
	if err != nil {
		return nil, fmt.Errorf("list published projects for share link: %w", err)
	}
	defer rows.Close()

	items := make([]Project, 0)
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, fmt.Errorf("scan shared project: %w", err)
		}
		items = append(items, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate shared projects: %w", err)
	}

	return items, nil
}

// ListImagesByProjectIDs batch-loads gallery images for multiple projects in a single query.
func (r *ProjectRepository) ListImagesByProjectIDs(ctx context.Context, projectIDs []string) (map[string][]ProjectImage, error) {
	out := make(map[string][]ProjectImage)
	if len(projectIDs) == 0 {
		return out, nil
	}

	const query = `
		SELECT id::text, project_id::text, caption, image_object_key, image_width, image_height,
		       has_watermark, sort_order, created_at
		FROM project_images
		WHERE project_id = ANY($1::uuid[])
		ORDER BY project_id, sort_order ASC, created_at ASC
	`

	rows, err := r.pool.Query(ctx, query, projectIDs)
	if err != nil {
		return nil, fmt.Errorf("batch list project images: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		img, err := scanProjectImage(rows)
		if err != nil {
			return nil, fmt.Errorf("scan batch project image: %w", err)
		}
		out[img.ProjectID] = append(out[img.ProjectID], img)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate batch project images: %w", err)
	}

	return out, nil
}

// ListImagesByProjectID returns gallery images for projectID ordered by sort_order ASC, created_at ASC.
func (r *ProjectRepository) ListImagesByProjectID(ctx context.Context, projectID string) ([]ProjectImage, error) {
	const query = `
		SELECT id::text, project_id::text, caption, image_object_key, image_width, image_height,
		       has_watermark, sort_order, created_at
		FROM project_images
		WHERE project_id = $1::uuid
		ORDER BY sort_order ASC, created_at ASC
	`

	rows, err := r.pool.Query(ctx, query, projectID)
	if err != nil {
		return nil, fmt.Errorf("list project images: %w", err)
	}
	defer rows.Close()

	images := make([]ProjectImage, 0)
	for rows.Next() {
		img, err := scanProjectImage(rows)
		if err != nil {
			return nil, fmt.Errorf("scan project image: %w", err)
		}
		images = append(images, img)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate project images: %w", err)
	}

	return images, nil
}

// GetImageByID retrieves a single gallery image scoped to projectID.
func (r *ProjectRepository) GetImageByID(ctx context.Context, projectID, imageID string) (ProjectImage, error) {
	const query = `
		SELECT id::text, project_id::text, caption, image_object_key, image_width, image_height,
		       has_watermark, sort_order, created_at
		FROM project_images
		WHERE id = $1::uuid AND project_id = $2::uuid
	`

	img, err := scanProjectImage(r.pool.QueryRow(ctx, query, imageID, projectID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ProjectImage{}, ErrNotFound
		}
		return ProjectImage{}, fmt.Errorf("get project image: %w", err)
	}
	return img, nil
}

// BatchCreateImages inserts multiple gallery images for one project inside a single transaction.
func (r *ProjectRepository) BatchCreateImages(ctx context.Context, projectID string, images []ProjectImage) ([]ProjectImage, error) {
	if len(images) == 0 {
		return []ProjectImage{}, nil
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin batch insert project images tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	const query = `
		INSERT INTO project_images (
			project_id, caption, image_object_key, image_width, image_height, has_watermark, sort_order
		)
		VALUES ($1::uuid, $2, $3, $4, $5, $6, $7)
		RETURNING id::text, project_id::text, caption, image_object_key, image_width, image_height,
		          has_watermark, sort_order, created_at
	`

	batch := &pgx.Batch{}
	for _, img := range images {
		batch.Queue(query, projectID, img.Caption, img.ImageObjectKey, img.ImageWidth, img.ImageHeight, img.HasWatermark, img.SortOrder)
	}

	br := tx.SendBatch(ctx, batch)
	created := make([]ProjectImage, 0, len(images))
	for range images {
		img, err := scanProjectImage(br.QueryRow())
		if err != nil {
			_ = br.Close()
			return nil, fmt.Errorf("batch insert project image: %w", err)
		}
		created = append(created, img)
	}
	if err := br.Close(); err != nil {
		return nil, fmt.Errorf("close batch project images: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit batch insert project images tx: %w", err)
	}

	return created, nil
}

// UpdateImage modifies caption, has_watermark, and sort_order for a gallery image scoped to projectID.
func (r *ProjectRepository) UpdateImage(ctx context.Context, img ProjectImage) (ProjectImage, error) {
	const query = `
		UPDATE project_images
		SET caption = $3,
		    has_watermark = $4,
		    sort_order = $5
		WHERE id = $1::uuid AND project_id = $2::uuid
		RETURNING id::text, project_id::text, caption, image_object_key, image_width, image_height,
		          has_watermark, sort_order, created_at
	`

	updated, err := scanProjectImage(r.pool.QueryRow(
		ctx,
		query,
		img.ID,
		img.ProjectID,
		img.Caption,
		img.HasWatermark,
		img.SortOrder,
	))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ProjectImage{}, ErrNotFound
		}
		return ProjectImage{}, fmt.Errorf("update project image: %w", err)
	}
	return updated, nil
}

// DeleteImage removes a single gallery image scoped to projectID and returns its image_object_key.
func (r *ProjectRepository) DeleteImage(ctx context.Context, projectID, imageID string) (string, error) {
	const query = `
		DELETE FROM project_images
		WHERE id = $1::uuid AND project_id = $2::uuid
		RETURNING image_object_key
	`

	var objectKey string
	if err := r.pool.QueryRow(ctx, query, imageID, projectID).Scan(&objectKey); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("delete project image: %w", err)
	}
	return objectKey, nil
}
