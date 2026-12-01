package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"
	"unicode"

	"portfolio-brian-backend/internal/repository"
	"portfolio-brian-backend/internal/storage"
)

const (
	maxSlugLength       = 160
	maxProjectTitleLen  = 180
	maxLocationLen      = 150
	maxImageCaptionLen  = 255
	maxSlugDisambiguate = 50
)

// ProjectRepository defines persistence operations needed by ProjectService.
type ProjectRepository interface {
	List(ctx context.Context, filter repository.ProjectListFilter) ([]repository.Project, int, error)
	GetByID(ctx context.Context, id string) (repository.Project, error)
	SlugExists(ctx context.Context, slug, excludeID string) (bool, error)
	Create(ctx context.Context, p repository.Project) (repository.Project, error)
	Update(ctx context.Context, p repository.Project) (repository.Project, error)
	DeleteWithMediaKeys(ctx context.Context, id string) (repository.DeletedProjectMedia, error)
	ListImagesByProjectID(ctx context.Context, projectID string) ([]repository.ProjectImage, error)
	GetImageByID(ctx context.Context, projectID, imageID string) (repository.ProjectImage, error)
	BatchCreateImages(ctx context.Context, projectID string, images []repository.ProjectImage) ([]repository.ProjectImage, error)
	UpdateImage(ctx context.Context, img repository.ProjectImage) (repository.ProjectImage, error)
	DeleteImage(ctx context.Context, projectID, imageID string) (string, error)
}

// ProjectImageResponse is the JSON DTO for a gallery image with a presigned URL.
type ProjectImageResponse struct {
	ID           string    `json:"id"`
	ProjectID    string    `json:"project_id"`
	Caption      *string   `json:"caption"`
	ImageURL     string    `json:"image_url"`
	ImageWidth   *int      `json:"image_width"`
	ImageHeight  *int      `json:"image_height"`
	HasWatermark bool      `json:"has_watermark"`
	SortOrder    int       `json:"sort_order"`
	CreatedAt    time.Time `json:"created_at"`
}

// PublicProjectCardResponse is the restricted public-home DTO for projects.
// It intentionally omits video_url, video metadata, and project_images.
type PublicProjectCardResponse struct {
	ID                string    `json:"id"`
	Slug              string    `json:"slug"`
	Title             string    `json:"title"`
	Description       *string   `json:"description"`
	EventDate         *string   `json:"event_date"`
	Location          *string   `json:"location"`
	CoverImageURL     *string   `json:"cover_image_url"`
	CoverImageWidth   *int      `json:"cover_image_width"`
	CoverImageHeight  *int      `json:"cover_image_height"`
	CoverHasWatermark bool      `json:"cover_has_watermark"`
	IsFeatured        bool      `json:"is_featured"`
	SortOrder         int       `json:"sort_order"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// ProjectSummaryResponse is the JSON DTO for admin project list items with presigned cover/video URLs.
type ProjectSummaryResponse struct {
	ID                string    `json:"id"`
	Slug              string    `json:"slug"`
	Title             string    `json:"title"`
	Description       *string   `json:"description"`
	EventDate         *string   `json:"event_date"`
	Location          *string   `json:"location"`
	CoverImageURL     *string   `json:"cover_image_url"`
	CoverImageWidth   *int      `json:"cover_image_width"`
	CoverImageHeight  *int      `json:"cover_image_height"`
	CoverHasWatermark bool      `json:"cover_has_watermark"`
	VideoURL          *string   `json:"video_url"`
	VideoSizeBytes    *int64    `json:"video_size_bytes"`
	VideoMimeType     *string   `json:"video_mime_type"`
	IsFeatured        bool      `json:"is_featured"`
	IsPublished       bool      `json:"is_published"`
	SortOrder         int       `json:"sort_order"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// ProjectDetailResponse extends ProjectSummaryResponse with ordered gallery images.
type ProjectDetailResponse struct {
	ProjectSummaryResponse
	Images []ProjectImageResponse `json:"images"`
}

// CreateProjectInput holds metadata and optional cover/video uploads or pre-uploaded object keys for creating a project.
type CreateProjectInput struct {
	Slug                *string
	Title               string
	Description         *string
	EventDate           *string
	Location            *string
	CoverHasWatermark   *bool
	IsFeatured          *bool
	IsPublished         *bool
	SortOrder           int
	CoverImage          *ImageUpload
	Video               *VideoUpload
	CoverImageObjectKey *string
	CoverImageWidth     *int
	CoverImageHeight    *int
	VideoObjectKey      *string
	VideoSizeBytes      *int64
	VideoMimeType       *string
}

// UpdateProjectInput holds metadata and optional replacement/removal flags or pre-uploaded object keys for updating a project.
type UpdateProjectInput struct {
	Slug                *string
	Title               string
	Description         *string
	EventDate           *string
	Location            *string
	CoverHasWatermark   *bool
	IsFeatured          *bool
	IsPublished         *bool
	SortOrder           int
	RemoveCoverImage    bool
	RemoveVideo         bool
	CoverImage          *ImageUpload
	Video               *VideoUpload
	CoverImageObjectKey *string
	CoverImageWidth     *int
	CoverImageHeight    *int
	VideoObjectKey      *string
	VideoSizeBytes      *int64
	VideoMimeType       *string
}

// AddProjectImageInput holds one gallery image upload (or pre-uploaded image_object_key) and its metadata.
type AddProjectImageInput struct {
	Image          *ImageUpload
	ImageObjectKey *string
	ImageWidth     *int
	ImageHeight    *int
	Caption        *string
	HasWatermark   *bool
	SortOrder      int
}

// UpdateProjectImageInput holds editable fields for an existing gallery image.
type UpdateProjectImageInput struct {
	Caption      *string `json:"caption"`
	HasWatermark *bool   `json:"has_watermark"`
	SortOrder    *int    `json:"sort_order"`
}

// ProjectService manages projects, gallery images, media validation, presigned URLs, and cleanup.
type ProjectService struct {
	repo   ProjectRepository
	store  storage.ObjectStore
	logger *slog.Logger
}

// NewProjectService constructs a ProjectService.
func NewProjectService(repo ProjectRepository, store storage.ObjectStore, logger *slog.Logger) (*ProjectService, error) {
	if repo == nil {
		return nil, errors.New("project service: repository is required")
	}
	if store == nil {
		return nil, errors.New("project service: object store is required")
	}
	return &ProjectService{
		repo:   repo,
		store:  store,
		logger: logger,
	}, nil
}

// Slugify converts an arbitrary title or slug into a URL-safe lowercase hyphenated slug.
func Slugify(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	lastHyphen := true

	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastHyphen = false
			continue
		}
		if unicode.IsSpace(r) || r == '-' || r == '_' || r == '/' || r == '.' {
			if !lastHyphen {
				b.WriteByte('-')
				lastHyphen = true
			}
		}
	}

	out := strings.Trim(b.String(), "-")
	if len(out) > maxSlugLength {
		out = strings.TrimRight(out[:maxSlugLength], "-")
	}
	return out
}

// ListPublic returns paginated published projects for the public home page without exposing
// video URLs, video metadata, or project_images.
func (s *ProjectService) ListPublic(ctx context.Context, featuredOnly *bool, limit, offset int) ([]PublicProjectCardResponse, int, error) {
	limit, offset = normalizePagination(limit, offset)
	projects, total, err := s.repo.List(ctx, repository.ProjectListFilter{
		PublishedOnly: true,
		FeaturedOnly:  featuredOnly,
		Limit:         limit,
		Offset:        offset,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list public projects: %w", err)
	}

	out := make([]PublicProjectCardResponse, 0, len(projects))
	for _, p := range projects {
		var coverURL *string
		if p.CoverImageObjectKey != nil && strings.TrimSpace(*p.CoverImageObjectKey) != "" {
			signed, err := s.store.GenerateSignedURL(ctx, *p.CoverImageObjectKey)
			if err != nil {
				return nil, 0, fmt.Errorf("sign public project cover URL: %w", err)
			}
			coverURL = &signed
		}

		var eventDateStr *string
		if p.EventDate != nil {
			formatted := p.EventDate.UTC().Format("2006-01-02")
			eventDateStr = &formatted
		}

		out = append(out, PublicProjectCardResponse{
			ID:                p.ID,
			Slug:              p.Slug,
			Title:             p.Title,
			Description:       p.Description,
			EventDate:         eventDateStr,
			Location:          p.Location,
			CoverImageURL:     coverURL,
			CoverImageWidth:   p.CoverImageWidth,
			CoverImageHeight:  p.CoverImageHeight,
			CoverHasWatermark: p.CoverHasWatermark,
			IsFeatured:        p.IsFeatured,
			SortOrder:         p.SortOrder,
			CreatedAt:         p.CreatedAt,
			UpdatedAt:         p.UpdatedAt,
		})
	}
	return out, total, nil
}

// List returns paginated projects for admin CMS with fresh short-lived presigned cover and video URLs.
func (s *ProjectService) List(ctx context.Context, publishedOnly bool, featuredOnly *bool, limit, offset int) ([]ProjectSummaryResponse, int, error) {
	limit, offset = normalizePagination(limit, offset)
	projects, total, err := s.repo.List(ctx, repository.ProjectListFilter{
		PublishedOnly: publishedOnly,
		FeaturedOnly:  featuredOnly,
		Limit:         limit,
		Offset:        offset,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list projects: %w", err)
	}

	out := make([]ProjectSummaryResponse, 0, len(projects))
	for _, p := range projects {
		summary, err := s.toSummaryResponse(ctx, p)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, summary)
	}
	return out, total, nil
}

// GetAdminByID retrieves any project by UUID and its ordered gallery images with presigned URLs.
func (s *ProjectService) GetAdminByID(ctx context.Context, id string) (ProjectDetailResponse, error) {
	cleanID := strings.TrimSpace(id)
	if !isValidUUID(cleanID) {
		return ProjectDetailResponse{}, ErrNotFound
	}

	p, err := s.repo.GetByID(ctx, cleanID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return ProjectDetailResponse{}, ErrNotFound
		}
		return ProjectDetailResponse{}, fmt.Errorf("get admin project by id: %w", err)
	}

	return s.loadDetailResponse(ctx, p)
}

// Create validates metadata and media upfront, uploads to structured keys, and persists the project.
func (s *ProjectService) Create(ctx context.Context, input CreateProjectInput) (ProjectDetailResponse, error) {
	record, err := validateProjectFields(input.Title, input.Description, input.EventDate, input.Location)
	if err != nil {
		return ProjectDetailResponse{}, err
	}

	slug, err := s.resolveSlug(ctx, input.Slug, record.Title, "")
	if err != nil {
		return ProjectDetailResponse{}, err
	}
	record.Slug = slug
	record.CoverHasWatermark = boolOrDefault(input.CoverHasWatermark, true)
	record.IsFeatured = boolOrDefault(input.IsFeatured, false)
	record.IsPublished = boolOrDefault(input.IsPublished, true)
	record.SortOrder = input.SortOrder

	// Validate all uploads BEFORE generating keys or writing to storage.
	var validCover *ValidatedImage
	if input.CoverImage != nil {
		v, err := ValidateImageUpload(input.CoverImage.Reader, input.CoverImage.Filename, input.CoverImage.ContentType)
		if err != nil {
			return ProjectDetailResponse{}, err
		}
		validCover = &v
	} else if input.CoverImageObjectKey != nil && strings.TrimSpace(*input.CoverImageObjectKey) != "" {
		cleanKey, err := validatePreuploadedImageObjectKey(*input.CoverImageObjectKey, "projects")
		if err != nil {
			return ProjectDetailResponse{}, err
		}
		w, err := validateOptionalImageDimension(input.CoverImageWidth, "cover_image_width")
		if err != nil {
			return ProjectDetailResponse{}, err
		}
		h, err := validateOptionalImageDimension(input.CoverImageHeight, "cover_image_height")
		if err != nil {
			return ProjectDetailResponse{}, err
		}
		record.CoverImageObjectKey = &cleanKey
		record.CoverImageWidth = w
		record.CoverImageHeight = h
	}

	var validVideo *ValidatedVideo
	if input.Video != nil {
		v, err := ValidateVideoUpload(input.Video.Reader, input.Video.Filename, input.Video.ContentType)
		if err != nil {
			return ProjectDetailResponse{}, err
		}
		validVideo = &v
	} else if input.VideoObjectKey != nil && strings.TrimSpace(*input.VideoObjectKey) != "" {
		cleanKey, sz, mimeType, err := validatePreuploadedVideoObjectKey(*input.VideoObjectKey, "projects", input.VideoSizeBytes, input.VideoMimeType)
		if err != nil {
			return ProjectDetailResponse{}, err
		}
		record.VideoObjectKey = &cleanKey
		record.VideoSizeBytes = sz
		record.VideoMimeType = mimeType
	}

	projectID, err := GenerateUUIDv4()
	if err != nil {
		return ProjectDetailResponse{}, err
	}
	record.ID = projectID

	var uploadedKeys []string
	rollback := func() {
		for _, k := range uploadedKeys {
			deleteObjectQuietly(ctx, s.store, s.logger, k)
		}
	}

	if validCover != nil {
		key, err := GenerateProjectObjectKey(projectID, "cover", validCover.Extension)
		if err != nil {
			return ProjectDetailResponse{}, err
		}
		if err := s.store.Upload(ctx, key, validCover.ContentType, bytes.NewReader(validCover.Data), validCover.Size); err != nil {
			return ProjectDetailResponse{}, fmt.Errorf("upload project cover image: %w", err)
		}
		uploadedKeys = append(uploadedKeys, key)
		w, h := validCover.Width, validCover.Height
		record.CoverImageObjectKey = &key
		record.CoverImageWidth = &w
		record.CoverImageHeight = &h
	}

	if validVideo != nil {
		key, err := GenerateProjectObjectKey(projectID, "video", validVideo.Extension)
		if err != nil {
			rollback()
			return ProjectDetailResponse{}, err
		}
		if err := s.store.Upload(ctx, key, validVideo.ContentType, bytes.NewReader(validVideo.Data), validVideo.Size); err != nil {
			rollback()
			return ProjectDetailResponse{}, fmt.Errorf("upload project video: %w", err)
		}
		uploadedKeys = append(uploadedKeys, key)
		sz := validVideo.Size
		mimeType := validVideo.ContentType
		record.VideoObjectKey = &key
		record.VideoSizeBytes = &sz
		record.VideoMimeType = &mimeType
	}

	created, err := s.repo.Create(ctx, record)
	if err != nil {
		rollback()
		if errors.Is(err, repository.ErrConflict) {
			return ProjectDetailResponse{}, ErrConflict
		}
		return ProjectDetailResponse{}, fmt.Errorf("create project: %w", err)
	}

	summary, err := s.toSummaryResponse(ctx, created)
	if err != nil {
		return ProjectDetailResponse{}, err
	}
	return ProjectDetailResponse{
		ProjectSummaryResponse: summary,
		Images:                 []ProjectImageResponse{},
	}, nil
}

// Update modifies a project's metadata and optionally replaces or removes cover/video while cleaning old keys.
func (s *ProjectService) Update(ctx context.Context, id string, input UpdateProjectInput) (ProjectDetailResponse, error) {
	cleanID := strings.TrimSpace(id)
	if !isValidUUID(cleanID) {
		return ProjectDetailResponse{}, ErrNotFound
	}

	existing, err := s.repo.GetByID(ctx, cleanID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return ProjectDetailResponse{}, ErrNotFound
		}
		return ProjectDetailResponse{}, fmt.Errorf("get existing project: %w", err)
	}

	record, err := validateProjectFields(input.Title, input.Description, input.EventDate, input.Location)
	if err != nil {
		return ProjectDetailResponse{}, err
	}

	slugInput := input.Slug
	if slugInput == nil {
		curSlug := existing.Slug
		slugInput = &curSlug
	}
	slug, err := s.resolveSlug(ctx, slugInput, record.Title, cleanID)
	if err != nil {
		return ProjectDetailResponse{}, err
	}

	record.ID = cleanID
	record.Slug = slug
	record.CoverHasWatermark = boolOrDefault(input.CoverHasWatermark, existing.CoverHasWatermark)
	record.IsFeatured = boolOrDefault(input.IsFeatured, existing.IsFeatured)
	record.IsPublished = boolOrDefault(input.IsPublished, existing.IsPublished)
	record.SortOrder = input.SortOrder

	// Preserve existing media unless replaced or explicitly removed.
	record.CoverImageObjectKey = existing.CoverImageObjectKey
	record.CoverImageWidth = existing.CoverImageWidth
	record.CoverImageHeight = existing.CoverImageHeight
	record.VideoObjectKey = existing.VideoObjectKey
	record.VideoSizeBytes = existing.VideoSizeBytes
	record.VideoMimeType = existing.VideoMimeType

	var validCover *ValidatedImage
	var preuploadedCoverKey *string
	var preuploadedCoverW, preuploadedCoverH *int
	if input.CoverImage != nil {
		v, err := ValidateImageUpload(input.CoverImage.Reader, input.CoverImage.Filename, input.CoverImage.ContentType)
		if err != nil {
			return ProjectDetailResponse{}, err
		}
		validCover = &v
	} else if !input.RemoveCoverImage && input.CoverImageObjectKey != nil && strings.TrimSpace(*input.CoverImageObjectKey) != "" {
		cleanKey, err := validatePreuploadedImageObjectKey(*input.CoverImageObjectKey, "projects")
		if err != nil {
			return ProjectDetailResponse{}, err
		}
		w, err := validateOptionalImageDimension(input.CoverImageWidth, "cover_image_width")
		if err != nil {
			return ProjectDetailResponse{}, err
		}
		h, err := validateOptionalImageDimension(input.CoverImageHeight, "cover_image_height")
		if err != nil {
			return ProjectDetailResponse{}, err
		}
		preuploadedCoverKey = &cleanKey
		preuploadedCoverW = w
		preuploadedCoverH = h
	}

	var validVideo *ValidatedVideo
	var preuploadedVideoKey *string
	var preuploadedVideoSize *int64
	var preuploadedVideoMime *string
	if input.Video != nil {
		v, err := ValidateVideoUpload(input.Video.Reader, input.Video.Filename, input.Video.ContentType)
		if err != nil {
			return ProjectDetailResponse{}, err
		}
		validVideo = &v
	} else if !input.RemoveVideo && input.VideoObjectKey != nil && strings.TrimSpace(*input.VideoObjectKey) != "" {
		cleanKey, sz, mimeType, err := validatePreuploadedVideoObjectKey(*input.VideoObjectKey, "projects", input.VideoSizeBytes, input.VideoMimeType)
		if err != nil {
			return ProjectDetailResponse{}, err
		}
		preuploadedVideoKey = &cleanKey
		preuploadedVideoSize = sz
		preuploadedVideoMime = mimeType
	}

	var uploadedKeys []string
	var oldKeysToDelete []string
	rollback := func() {
		for _, k := range uploadedKeys {
			deleteObjectQuietly(ctx, s.store, s.logger, k)
		}
	}

	if validCover != nil {
		key, err := GenerateProjectObjectKey(cleanID, "cover", validCover.Extension)
		if err != nil {
			return ProjectDetailResponse{}, err
		}
		if err := s.store.Upload(ctx, key, validCover.ContentType, bytes.NewReader(validCover.Data), validCover.Size); err != nil {
			return ProjectDetailResponse{}, fmt.Errorf("upload replacement cover image: %w", err)
		}
		uploadedKeys = append(uploadedKeys, key)
		w, h := validCover.Width, validCover.Height
		record.CoverImageObjectKey = &key
		record.CoverImageWidth = &w
		record.CoverImageHeight = &h
		if existing.CoverImageObjectKey != nil {
			oldKeysToDelete = append(oldKeysToDelete, *existing.CoverImageObjectKey)
		}
	} else if preuploadedCoverKey != nil {
		record.CoverImageObjectKey = preuploadedCoverKey
		record.CoverImageWidth = preuploadedCoverW
		record.CoverImageHeight = preuploadedCoverH
		if existing.CoverImageObjectKey != nil && *existing.CoverImageObjectKey != *preuploadedCoverKey {
			oldKeysToDelete = append(oldKeysToDelete, *existing.CoverImageObjectKey)
		}
	} else if input.RemoveCoverImage {
		record.CoverImageObjectKey = nil
		record.CoverImageWidth = nil
		record.CoverImageHeight = nil
		if existing.CoverImageObjectKey != nil {
			oldKeysToDelete = append(oldKeysToDelete, *existing.CoverImageObjectKey)
		}
	}

	if validVideo != nil {
		key, err := GenerateProjectObjectKey(cleanID, "video", validVideo.Extension)
		if err != nil {
			rollback()
			return ProjectDetailResponse{}, err
		}
		if err := s.store.Upload(ctx, key, validVideo.ContentType, bytes.NewReader(validVideo.Data), validVideo.Size); err != nil {
			rollback()
			return ProjectDetailResponse{}, fmt.Errorf("upload replacement project video: %w", err)
		}
		uploadedKeys = append(uploadedKeys, key)
		sz := validVideo.Size
		mimeType := validVideo.ContentType
		record.VideoObjectKey = &key
		record.VideoSizeBytes = &sz
		record.VideoMimeType = &mimeType
		if existing.VideoObjectKey != nil {
			oldKeysToDelete = append(oldKeysToDelete, *existing.VideoObjectKey)
		}
	} else if preuploadedVideoKey != nil {
		record.VideoObjectKey = preuploadedVideoKey
		record.VideoSizeBytes = preuploadedVideoSize
		record.VideoMimeType = preuploadedVideoMime
		if existing.VideoObjectKey != nil && *existing.VideoObjectKey != *preuploadedVideoKey {
			oldKeysToDelete = append(oldKeysToDelete, *existing.VideoObjectKey)
		}
	} else if input.RemoveVideo {
		record.VideoObjectKey = nil
		record.VideoSizeBytes = nil
		record.VideoMimeType = nil
		if existing.VideoObjectKey != nil {
			oldKeysToDelete = append(oldKeysToDelete, *existing.VideoObjectKey)
		}
	}

	updated, err := s.repo.Update(ctx, record)
	if err != nil {
		rollback()
		if errors.Is(err, repository.ErrNotFound) {
			return ProjectDetailResponse{}, ErrNotFound
		}
		if errors.Is(err, repository.ErrConflict) {
			return ProjectDetailResponse{}, ErrConflict
		}
		return ProjectDetailResponse{}, fmt.Errorf("update project: %w", err)
	}

	for _, oldKey := range oldKeysToDelete {
		deleteObjectQuietly(ctx, s.store, s.logger, oldKey)
	}

	return s.loadDetailResponse(ctx, updated)
}

// Delete removes a project, cascades project_images, and deletes all associated media from storage.
func (s *ProjectService) Delete(ctx context.Context, id string) error {
	cleanID := strings.TrimSpace(id)
	if !isValidUUID(cleanID) {
		return ErrNotFound
	}

	deletedMedia, err := s.repo.DeleteWithMediaKeys(ctx, cleanID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return ErrNotFound
		}
		return fmt.Errorf("delete project: %w", err)
	}

	if deletedMedia.CoverImageObjectKey != nil {
		deleteObjectQuietly(ctx, s.store, s.logger, *deletedMedia.CoverImageObjectKey)
	}
	if deletedMedia.VideoObjectKey != nil {
		deleteObjectQuietly(ctx, s.store, s.logger, *deletedMedia.VideoObjectKey)
	}
	for _, galleryKey := range deletedMedia.GalleryImageObjectKeys {
		deleteObjectQuietly(ctx, s.store, s.logger, galleryKey)
	}

	return nil
}

// AddImages validates and uploads 1..20 gallery images for a project in a single batch.
func (s *ProjectService) AddImages(ctx context.Context, projectID string, inputs []AddProjectImageInput) ([]ProjectImageResponse, error) {
	cleanProjectID := strings.TrimSpace(projectID)
	if !isValidUUID(cleanProjectID) {
		return nil, ErrNotFound
	}
	if len(inputs) == 0 {
		return nil, ValidationError{Message: "at least one image file is required"}
	}
	if len(inputs) > MaxGalleryBatchFiles {
		return nil, ValidationError{Message: fmt.Sprintf("cannot upload more than %d images per request", MaxGalleryBatchFiles)}
	}

	if _, err := s.repo.GetByID(ctx, cleanProjectID); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("verify project exists: %w", err)
	}

	type preparedImage struct {
		validated      *ValidatedImage
		preuploadedKey string
		width          *int
		height         *int
		caption        *string
		hasWatermark   bool
		sortOrder      int
	}

	prepared := make([]preparedImage, 0, len(inputs))
	for _, in := range inputs {
		caption, err := normalizeOptionalString(in.Caption, maxImageCaptionLen, "caption")
		if err != nil {
			return nil, err
		}

		item := preparedImage{
			caption:      caption,
			hasWatermark: boolOrDefault(in.HasWatermark, true),
			sortOrder:    in.SortOrder,
		}

		switch {
		case in.Image != nil:
			validated, err := ValidateImageUpload(in.Image.Reader, in.Image.Filename, in.Image.ContentType)
			if err != nil {
				return nil, err
			}
			item.validated = &validated
		case in.ImageObjectKey != nil && strings.TrimSpace(*in.ImageObjectKey) != "":
			cleanKey, err := validatePreuploadedImageObjectKey(*in.ImageObjectKey, "projects")
			if err != nil {
				return nil, err
			}
			w, err := validateOptionalImageDimension(in.ImageWidth, "image_width")
			if err != nil {
				return nil, err
			}
			h, err := validateOptionalImageDimension(in.ImageHeight, "image_height")
			if err != nil {
				return nil, err
			}
			item.preuploadedKey = cleanKey
			item.width = w
			item.height = h
		default:
			return nil, ValidationError{Message: "image file or image_object_key is required"}
		}

		prepared = append(prepared, item)
	}

	uploadedKeys := make([]string, 0, len(prepared))
	repoImages := make([]repository.ProjectImage, 0, len(prepared))
	rollback := func() {
		for _, k := range uploadedKeys {
			deleteObjectQuietly(ctx, s.store, s.logger, k)
		}
	}

	for _, item := range prepared {
		var (
			key string
			w   *int
			h   *int
		)
		if item.validated != nil {
			generatedKey, err := GenerateProjectObjectKey(cleanProjectID, "gallery", item.validated.Extension)
			if err != nil {
				rollback()
				return nil, err
			}
			if err := s.store.Upload(ctx, generatedKey, item.validated.ContentType, bytes.NewReader(item.validated.Data), item.validated.Size); err != nil {
				rollback()
				return nil, fmt.Errorf("upload gallery image: %w", err)
			}
			uploadedKeys = append(uploadedKeys, generatedKey)
			key = generatedKey
			wv, hv := item.validated.Width, item.validated.Height
			w = &wv
			h = &hv
		} else {
			key = item.preuploadedKey
			w = item.width
			h = item.height
		}

		repoImages = append(repoImages, repository.ProjectImage{
			ProjectID:      cleanProjectID,
			Caption:        item.caption,
			ImageObjectKey: key,
			ImageWidth:     w,
			ImageHeight:    h,
			HasWatermark:   item.hasWatermark,
			SortOrder:      item.sortOrder,
		})
	}

	created, err := s.repo.BatchCreateImages(ctx, cleanProjectID, repoImages)
	if err != nil {
		rollback()
		return nil, fmt.Errorf("save project gallery images: %w", err)
	}

	return s.toImageResponses(ctx, created)
}

// UpdateImage modifies caption, has_watermark, or sort_order for a project gallery image.
func (s *ProjectService) UpdateImage(ctx context.Context, projectID, imageID string, input UpdateProjectImageInput) (ProjectImageResponse, error) {
	cleanProjectID := strings.TrimSpace(projectID)
	cleanImageID := strings.TrimSpace(imageID)
	if !isValidUUID(cleanProjectID) || !isValidUUID(cleanImageID) {
		return ProjectImageResponse{}, ErrNotFound
	}

	existing, err := s.repo.GetImageByID(ctx, cleanProjectID, cleanImageID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return ProjectImageResponse{}, ErrNotFound
		}
		return ProjectImageResponse{}, fmt.Errorf("get existing project image: %w", err)
	}

	if input.Caption != nil {
		caption, err := normalizeOptionalString(input.Caption, maxImageCaptionLen, "caption")
		if err != nil {
			return ProjectImageResponse{}, err
		}
		existing.Caption = caption
	}
	if input.HasWatermark != nil {
		existing.HasWatermark = *input.HasWatermark
	}
	if input.SortOrder != nil {
		existing.SortOrder = *input.SortOrder
	}

	updated, err := s.repo.UpdateImage(ctx, existing)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return ProjectImageResponse{}, ErrNotFound
		}
		return ProjectImageResponse{}, fmt.Errorf("update project image: %w", err)
	}

	resList, err := s.toImageResponses(ctx, []repository.ProjectImage{updated})
	if err != nil {
		return ProjectImageResponse{}, err
	}
	return resList[0], nil
}

// DeleteImage removes one gallery image row and deletes its physical object from Neon Object Storage.
func (s *ProjectService) DeleteImage(ctx context.Context, projectID, imageID string) error {
	cleanProjectID := strings.TrimSpace(projectID)
	cleanImageID := strings.TrimSpace(imageID)
	if !isValidUUID(cleanProjectID) || !isValidUUID(cleanImageID) {
		return ErrNotFound
	}

	objectKey, err := s.repo.DeleteImage(ctx, cleanProjectID, cleanImageID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return ErrNotFound
		}
		return fmt.Errorf("delete project image: %w", err)
	}

	deleteObjectQuietly(ctx, s.store, s.logger, objectKey)
	return nil
}

func (s *ProjectService) loadDetailResponse(ctx context.Context, p repository.Project) (ProjectDetailResponse, error) {
	rawImages, err := s.repo.ListImagesByProjectID(ctx, p.ID)
	if err != nil {
		return ProjectDetailResponse{}, fmt.Errorf("load project gallery images: %w", err)
	}

	return buildProjectDetailResponse(ctx, s.store, p, rawImages)
}

func (s *ProjectService) toSummaryResponse(ctx context.Context, p repository.Project) (ProjectSummaryResponse, error) {
	return signProjectSummary(ctx, s.store, p)
}

func (s *ProjectService) toImageResponses(ctx context.Context, raw []repository.ProjectImage) ([]ProjectImageResponse, error) {
	return signProjectImages(ctx, s.store, raw)
}

func buildProjectDetailResponse(ctx context.Context, store storage.ObjectStore, p repository.Project, rawImages []repository.ProjectImage) (ProjectDetailResponse, error) {
	summary, err := signProjectSummary(ctx, store, p)
	if err != nil {
		return ProjectDetailResponse{}, err
	}

	images, err := signProjectImages(ctx, store, rawImages)
	if err != nil {
		return ProjectDetailResponse{}, err
	}

	return ProjectDetailResponse{
		ProjectSummaryResponse: summary,
		Images:                 images,
	}, nil
}

func signProjectSummary(ctx context.Context, store storage.ObjectStore, p repository.Project) (ProjectSummaryResponse, error) {
	var coverURL *string
	if p.CoverImageObjectKey != nil && strings.TrimSpace(*p.CoverImageObjectKey) != "" {
		signed, err := store.GenerateSignedURL(ctx, *p.CoverImageObjectKey)
		if err != nil {
			return ProjectSummaryResponse{}, fmt.Errorf("sign project cover URL: %w", err)
		}
		coverURL = &signed
	}

	var videoURL *string
	if p.VideoObjectKey != nil && strings.TrimSpace(*p.VideoObjectKey) != "" {
		signed, err := store.GenerateSignedURL(ctx, *p.VideoObjectKey)
		if err != nil {
			return ProjectSummaryResponse{}, fmt.Errorf("sign project video URL: %w", err)
		}
		videoURL = &signed
	}

	var eventDateStr *string
	if p.EventDate != nil {
		formatted := p.EventDate.UTC().Format("2006-01-02")
		eventDateStr = &formatted
	}

	return ProjectSummaryResponse{
		ID:                p.ID,
		Slug:              p.Slug,
		Title:             p.Title,
		Description:       p.Description,
		EventDate:         eventDateStr,
		Location:          p.Location,
		CoverImageURL:     coverURL,
		CoverImageWidth:   p.CoverImageWidth,
		CoverImageHeight:  p.CoverImageHeight,
		CoverHasWatermark: p.CoverHasWatermark,
		VideoURL:          videoURL,
		VideoSizeBytes:    p.VideoSizeBytes,
		VideoMimeType:     p.VideoMimeType,
		IsFeatured:        p.IsFeatured,
		IsPublished:       p.IsPublished,
		SortOrder:         p.SortOrder,
		CreatedAt:         p.CreatedAt,
		UpdatedAt:         p.UpdatedAt,
	}, nil
}

func signProjectImages(ctx context.Context, store storage.ObjectStore, raw []repository.ProjectImage) ([]ProjectImageResponse, error) {
	out := make([]ProjectImageResponse, 0, len(raw))
	for _, img := range raw {
		signedURL, err := store.GenerateSignedURL(ctx, img.ImageObjectKey)
		if err != nil {
			return nil, fmt.Errorf("sign project gallery image URL: %w", err)
		}
		out = append(out, ProjectImageResponse{
			ID:           img.ID,
			ProjectID:    img.ProjectID,
			Caption:      img.Caption,
			ImageURL:     signedURL,
			ImageWidth:   img.ImageWidth,
			ImageHeight:  img.ImageHeight,
			HasWatermark: img.HasWatermark,
			SortOrder:    img.SortOrder,
			CreatedAt:    img.CreatedAt,
		})
	}
	return out, nil
}

func (s *ProjectService) resolveSlug(ctx context.Context, explicitSlug *string, title, excludeID string) (string, error) {
	if explicitSlug != nil && strings.TrimSpace(*explicitSlug) != "" {
		slug := Slugify(*explicitSlug)
		if slug == "" {
			return "", ValidationError{Message: "slug must contain alphanumeric characters"}
		}
		exists, err := s.repo.SlugExists(ctx, slug, excludeID)
		if err != nil {
			return "", fmt.Errorf("check project slug: %w", err)
		}
		if exists {
			return "", ErrConflict
		}
		return slug, nil
	}

	base := Slugify(title)
	if base == "" {
		base = "project"
	}

	for attempt := 1; attempt <= maxSlugDisambiguate; attempt++ {
		candidate := base
		if attempt > 1 {
			suffix := "-" + strconv.Itoa(attempt)
			maxBase := maxSlugLength - len(suffix)
			if len(base) > maxBase {
				candidate = strings.TrimRight(base[:maxBase], "-") + suffix
			} else {
				candidate = base + suffix
			}
		}
		exists, err := s.repo.SlugExists(ctx, candidate, excludeID)
		if err != nil {
			return "", fmt.Errorf("check auto-generated project slug: %w", err)
		}
		if !exists {
			return candidate, nil
		}
	}

	uid, err := GenerateUUIDv4()
	if err != nil {
		return "", err
	}
	suffix := "-" + uid[:8]
	if len(base)+len(suffix) > maxSlugLength {
		return strings.TrimRight(base[:maxSlugLength-len(suffix)], "-") + suffix, nil
	}
	return base + suffix, nil
}

func validateProjectFields(title string, description, eventDate, location *string) (repository.Project, error) {
	cleanTitle := strings.TrimSpace(title)
	if cleanTitle == "" || len(cleanTitle) > maxProjectTitleLen {
		return repository.Project{}, ValidationError{Message: "title is required and must not exceed 180 characters"}
	}

	cleanDesc, err := normalizeOptionalString(description, 10000, "description")
	if err != nil {
		return repository.Project{}, err
	}

	cleanLoc, err := normalizeOptionalString(location, maxLocationLen, "location")
	if err != nil {
		return repository.Project{}, err
	}

	var parsedDate *time.Time
	cleanDateStr, err := normalizeOptionalString(eventDate, 32, "event_date")
	if err != nil {
		return repository.Project{}, err
	}
	if cleanDateStr != nil {
		d, parseErr := time.Parse("2006-01-02", *cleanDateStr)
		if parseErr != nil {
			return repository.Project{}, ValidationError{Message: "event_date must use YYYY-MM-DD format"}
		}
		parsedDate = &d
	}

	return repository.Project{
		Title:       cleanTitle,
		Description: cleanDesc,
		EventDate:   parsedDate,
		Location:    cleanLoc,
	}, nil
}
