package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"portfolio-brian-backend/internal/repository"
	"portfolio-brian-backend/internal/storage"
)

// GearRepository defines persistence operations needed by GearService.
type GearRepository interface {
	List(ctx context.Context, activeOnly bool, limit, offset int) ([]repository.Gear, int, error)
	GetByID(ctx context.Context, id string) (repository.Gear, error)
	Create(ctx context.Context, g repository.Gear) (repository.Gear, error)
	Update(ctx context.Context, g repository.Gear) (repository.Gear, error)
	Delete(ctx context.Context, id string) (string, error)
}

// GearResponse is the JSON DTO for gears with a short-lived presigned image_url.
type GearResponse struct {
	ID           string    `json:"id"`
	Title        string    `json:"title"`
	Description  *string   `json:"description"`
	ImageURL     string    `json:"image_url"`
	ImageWidth   *int      `json:"image_width"`
	ImageHeight  *int      `json:"image_height"`
	HasWatermark bool      `json:"has_watermark"`
	SortOrder    int       `json:"sort_order"`
	IsActive     bool      `json:"is_active"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// GearInput holds metadata and optional image upload or pre-uploaded object_key for creating or updating a gear item.
type GearInput struct {
	Title          string
	Description    *string
	HasWatermark   *bool
	SortOrder      int
	IsActive       *bool
	Image          *ImageUpload
	ImageObjectKey *string
	ImageWidth     *int
	ImageHeight    *int
}

// GearService manages photography gear records and their private Neon Object Storage images.
type GearService struct {
	repo   GearRepository
	store  storage.ObjectStore
	logger *slog.Logger
}

// NewGearService constructs a GearService.
func NewGearService(repo GearRepository, store storage.ObjectStore, logger *slog.Logger) (*GearService, error) {
	if repo == nil {
		return nil, errors.New("gear service: repository is required")
	}
	if store == nil {
		return nil, errors.New("gear service: object store is required")
	}
	return &GearService{
		repo:   repo,
		store:  store,
		logger: logger,
	}, nil
}

// List returns paginated gears with fresh short-lived presigned image URLs.
func (s *GearService) List(ctx context.Context, activeOnly bool, limit, offset int) ([]GearResponse, int, error) {
	limit, offset = normalizePagination(limit, offset)
	items, total, err := s.repo.List(ctx, activeOnly, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list gears: %w", err)
	}

	out := make([]GearResponse, 0, len(items))
	for _, g := range items {
		resp, err := s.toResponse(ctx, g)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, resp)
	}

	return out, total, nil
}

// Create validates input + required image (multipart upload or pre-uploaded image_object_key),
// uploads to Neon Object Storage if needed, and persists the gear record.
func (s *GearService) Create(ctx context.Context, input GearInput) (GearResponse, error) {
	record, err := validateGearMetadata(input, false, true)
	if err != nil {
		return GearResponse{}, err
	}

	var uploadedByServer string
	switch {
	case input.Image != nil:
		validated, err := ValidateImageUpload(input.Image.Reader, input.Image.Filename, input.Image.ContentType)
		if err != nil {
			return GearResponse{}, err
		}

		objectKey, err := GenerateObjectKey("gears", validated.Extension)
		if err != nil {
			return GearResponse{}, err
		}

		if err := s.store.Upload(ctx, objectKey, validated.ContentType, bytes.NewReader(validated.Data), validated.Size); err != nil {
			return GearResponse{}, fmt.Errorf("upload gear image: %w", err)
		}
		uploadedByServer = objectKey

		w := validated.Width
		h := validated.Height
		record.ImageObjectKey = objectKey
		record.ImageWidth = &w
		record.ImageHeight = &h
	case input.ImageObjectKey != nil && strings.TrimSpace(*input.ImageObjectKey) != "":
		cleanKey, err := validatePreuploadedImageObjectKey(*input.ImageObjectKey, "gears")
		if err != nil {
			return GearResponse{}, err
		}
		w, err := validateOptionalImageDimension(input.ImageWidth, "image_width")
		if err != nil {
			return GearResponse{}, err
		}
		h, err := validateOptionalImageDimension(input.ImageHeight, "image_height")
		if err != nil {
			return GearResponse{}, err
		}
		record.ImageObjectKey = cleanKey
		record.ImageWidth = w
		record.ImageHeight = h
	default:
		return GearResponse{}, ValidationError{Message: "image file or image_object_key is required"}
	}

	created, err := s.repo.Create(ctx, record)
	if err != nil {
		if uploadedByServer != "" {
			deleteObjectQuietly(ctx, s.store, s.logger, uploadedByServer)
		}
		return GearResponse{}, fmt.Errorf("create gear: %w", err)
	}

	return s.toResponse(ctx, created)
}

// Update modifies an existing gear item and optionally replaces its stored image while cleaning up the old key.
func (s *GearService) Update(ctx context.Context, id string, input GearInput) (GearResponse, error) {
	cleanID := strings.TrimSpace(id)
	if !isValidUUID(cleanID) {
		return GearResponse{}, ErrNotFound
	}

	existing, err := s.repo.GetByID(ctx, cleanID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return GearResponse{}, ErrNotFound
		}
		return GearResponse{}, fmt.Errorf("get existing gear: %w", err)
	}

	record, err := validateGearMetadata(input, existing.HasWatermark, existing.IsActive)
	if err != nil {
		return GearResponse{}, err
	}
	record.ID = cleanID
	record.ImageObjectKey = existing.ImageObjectKey
	record.ImageWidth = existing.ImageWidth
	record.ImageHeight = existing.ImageHeight

	var uploadedKey string
	if input.Image != nil {
		validated, err := ValidateImageUpload(input.Image.Reader, input.Image.Filename, input.Image.ContentType)
		if err != nil {
			return GearResponse{}, err
		}

		newKey, err := GenerateObjectKey("gears", validated.Extension)
		if err != nil {
			return GearResponse{}, err
		}

		if err := s.store.Upload(ctx, newKey, validated.ContentType, bytes.NewReader(validated.Data), validated.Size); err != nil {
			return GearResponse{}, fmt.Errorf("upload replacement gear image: %w", err)
		}
		uploadedKey = newKey

		w := validated.Width
		h := validated.Height
		record.ImageObjectKey = newKey
		record.ImageWidth = &w
		record.ImageHeight = &h
	} else if input.ImageObjectKey != nil && strings.TrimSpace(*input.ImageObjectKey) != "" {
		cleanKey, err := validatePreuploadedImageObjectKey(*input.ImageObjectKey, "gears")
		if err != nil {
			return GearResponse{}, err
		}
		w, err := validateOptionalImageDimension(input.ImageWidth, "image_width")
		if err != nil {
			return GearResponse{}, err
		}
		h, err := validateOptionalImageDimension(input.ImageHeight, "image_height")
		if err != nil {
			return GearResponse{}, err
		}
		record.ImageObjectKey = cleanKey
		record.ImageWidth = w
		record.ImageHeight = h
	}

	updated, err := s.repo.Update(ctx, record)
	if err != nil {
		if uploadedKey != "" {
			deleteObjectQuietly(ctx, s.store, s.logger, uploadedKey)
		}
		if errors.Is(err, repository.ErrNotFound) {
			return GearResponse{}, ErrNotFound
		}
		return GearResponse{}, fmt.Errorf("update gear: %w", err)
	}

	if existing.ImageObjectKey != "" && record.ImageObjectKey != existing.ImageObjectKey {
		deleteObjectQuietly(ctx, s.store, s.logger, existing.ImageObjectKey)
	}

	return s.toResponse(ctx, updated)
}

// Delete removes a gear record and deletes its image object from Neon Object Storage.
func (s *GearService) Delete(ctx context.Context, id string) error {
	cleanID := strings.TrimSpace(id)
	if !isValidUUID(cleanID) {
		return ErrNotFound
	}

	objectKey, err := s.repo.Delete(ctx, cleanID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return ErrNotFound
		}
		return fmt.Errorf("delete gear: %w", err)
	}

	deleteObjectQuietly(ctx, s.store, s.logger, objectKey)
	return nil
}

func (s *GearService) toResponse(ctx context.Context, g repository.Gear) (GearResponse, error) {
	signedURL, err := s.store.GenerateSignedURL(ctx, g.ImageObjectKey)
	if err != nil {
		return GearResponse{}, fmt.Errorf("sign gear image URL: %w", err)
	}

	return GearResponse{
		ID:           g.ID,
		Title:        g.Title,
		Description:  g.Description,
		ImageURL:     signedURL,
		ImageWidth:   g.ImageWidth,
		ImageHeight:  g.ImageHeight,
		HasWatermark: g.HasWatermark,
		SortOrder:    g.SortOrder,
		IsActive:     g.IsActive,
		CreatedAt:    g.CreatedAt,
		UpdatedAt:    g.UpdatedAt,
	}, nil
}

func validateGearMetadata(input GearInput, defaultWatermark, defaultActive bool) (repository.Gear, error) {
	title := strings.TrimSpace(input.Title)
	if title == "" || len(title) > 150 {
		return repository.Gear{}, ValidationError{Message: "title is required and must not exceed 150 characters"}
	}

	desc, err := normalizeOptionalString(input.Description, 2000, "description")
	if err != nil {
		return repository.Gear{}, err
	}

	return repository.Gear{
		Title:        title,
		Description:  desc,
		HasWatermark: boolOrDefault(input.HasWatermark, defaultWatermark),
		SortOrder:    input.SortOrder,
		IsActive:     boolOrDefault(input.IsActive, defaultActive),
	}, nil
}
