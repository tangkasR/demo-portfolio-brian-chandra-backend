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
	DeleteWithMediaKeys(ctx context.Context, id string) ([]string, error)
	ListItemsByGearIDs(ctx context.Context, gearIDs []string, activeOnly bool) (map[string][]repository.GearItem, error)
	GetItemByID(ctx context.Context, gearID, itemID string) (repository.GearItem, error)
	CreateItem(ctx context.Context, item repository.GearItem) (repository.GearItem, error)
	UpdateItem(ctx context.Context, item repository.GearItem) (repository.GearItem, error)
	DeleteItem(ctx context.Context, gearID, itemID string) (string, error)
}

// GearItemResponse is the JSON DTO for an individual gear item with a short-lived presigned image_url.
type GearItemResponse struct {
	ID           string    `json:"id"`
	GearID       string    `json:"gear_id"`
	Name         string    `json:"name"`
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

// GearResponse is the JSON DTO for a gear category with its nested child gear items.
type GearResponse struct {
	ID          string             `json:"id"`
	Title       string             `json:"title"`
	Description *string            `json:"description"`
	SortOrder   int                `json:"sort_order"`
	IsActive    bool               `json:"is_active"`
	Items       []GearItemResponse `json:"items"`
	CreatedAt   time.Time          `json:"created_at"`
	UpdatedAt   time.Time          `json:"updated_at"`
}

// GearInput holds metadata for creating or updating a parent gear category.
type GearInput struct {
	Title       string
	Description *string
	SortOrder   int
	IsActive    *bool
}

// GearItemInput holds metadata and optional image upload or pre-uploaded object_key for creating or updating a child gear item.
type GearItemInput struct {
	Name           string
	Description    *string
	HasWatermark   *bool
	SortOrder      int
	IsActive       *bool
	Image          *ImageUpload
	ImageObjectKey *string
	ImageWidth     *int
	ImageHeight    *int
}

// GearService manages photography gear categories, their child gear items, and private Neon Object Storage images.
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

// List returns paginated gear categories along with their nested signed child items.
func (s *GearService) List(ctx context.Context, activeOnly bool, limit, offset int) ([]GearResponse, int, error) {
	limit, offset = normalizePagination(limit, offset)
	gears, total, err := s.repo.List(ctx, activeOnly, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list gears: %w", err)
	}

	gearIDs := make([]string, 0, len(gears))
	for _, g := range gears {
		gearIDs = append(gearIDs, g.ID)
	}

	itemsByGear, err := s.repo.ListItemsByGearIDs(ctx, gearIDs, activeOnly)
	if err != nil {
		return nil, 0, fmt.Errorf("list gear items: %w", err)
	}

	out := make([]GearResponse, 0, len(gears))
	for _, g := range gears {
		resp, err := s.toGearResponse(ctx, g, itemsByGear[g.ID])
		if err != nil {
			return nil, 0, err
		}
		out = append(out, resp)
	}

	return out, total, nil
}

// GetByID retrieves a single gear category and all of its nested signed child items.
func (s *GearService) GetByID(ctx context.Context, id string) (GearResponse, error) {
	cleanID := strings.TrimSpace(id)
	if !isValidUUID(cleanID) {
		return GearResponse{}, ErrNotFound
	}

	g, err := s.repo.GetByID(ctx, cleanID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return GearResponse{}, ErrNotFound
		}
		return GearResponse{}, fmt.Errorf("get gear: %w", err)
	}

	itemsByGear, err := s.repo.ListItemsByGearIDs(ctx, []string{g.ID}, false)
	if err != nil {
		return GearResponse{}, fmt.Errorf("list gear items: %w", err)
	}

	return s.toGearResponse(ctx, g, itemsByGear[g.ID])
}

// Create validates and persists a new parent gear category.
func (s *GearService) Create(ctx context.Context, input GearInput) (GearResponse, error) {
	record, err := validateGearMetadata(input, true)
	if err != nil {
		return GearResponse{}, err
	}

	created, err := s.repo.Create(ctx, record)
	if err != nil {
		return GearResponse{}, fmt.Errorf("create gear: %w", err)
	}

	return s.toGearResponse(ctx, created, nil)
}

// Update modifies an existing parent gear category and returns it with its signed items.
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

	record, err := validateGearMetadata(input, existing.IsActive)
	if err != nil {
		return GearResponse{}, err
	}
	record.ID = cleanID

	updated, err := s.repo.Update(ctx, record)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return GearResponse{}, ErrNotFound
		}
		return GearResponse{}, fmt.Errorf("update gear: %w", err)
	}

	itemsByGear, err := s.repo.ListItemsByGearIDs(ctx, []string{updated.ID}, false)
	if err != nil {
		return GearResponse{}, fmt.Errorf("list gear items: %w", err)
	}

	return s.toGearResponse(ctx, updated, itemsByGear[updated.ID])
}

// Delete removes a parent gear category (cascading child items) and deletes all associated image objects from Neon Object Storage.
func (s *GearService) Delete(ctx context.Context, id string) error {
	cleanID := strings.TrimSpace(id)
	if !isValidUUID(cleanID) {
		return ErrNotFound
	}

	keys, err := s.repo.DeleteWithMediaKeys(ctx, cleanID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return ErrNotFound
		}
		return fmt.Errorf("delete gear: %w", err)
	}

	for _, key := range keys {
		deleteObjectQuietly(ctx, s.store, s.logger, key)
	}
	return nil
}

// CreateItem validates input + required image (multipart upload or pre-uploaded image_object_key),
// uploads to Neon Object Storage if needed, and persists a child gear item under gearID.
func (s *GearService) CreateItem(ctx context.Context, gearID string, input GearItemInput) (GearItemResponse, error) {
	cleanGearID := strings.TrimSpace(gearID)
	if !isValidUUID(cleanGearID) {
		return GearItemResponse{}, ErrNotFound
	}

	if _, err := s.repo.GetByID(ctx, cleanGearID); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return GearItemResponse{}, ErrNotFound
		}
		return GearItemResponse{}, fmt.Errorf("verify parent gear: %w", err)
	}

	record, err := validateGearItemMetadata(input, false, true)
	if err != nil {
		return GearItemResponse{}, err
	}
	record.GearID = cleanGearID

	uploadedByServer, err := s.resolveGearItemImage(ctx, cleanGearID, input, &record, true)
	if err != nil {
		return GearItemResponse{}, err
	}

	created, err := s.repo.CreateItem(ctx, record)
	if err != nil {
		if uploadedByServer != "" {
			deleteObjectQuietly(ctx, s.store, s.logger, uploadedByServer)
		}
		if errors.Is(err, repository.ErrNotFound) {
			return GearItemResponse{}, ErrNotFound
		}
		return GearItemResponse{}, fmt.Errorf("create gear item: %w", err)
	}

	return s.toGearItemResponse(ctx, created)
}

// UpdateItem modifies an existing child gear item and optionally replaces its stored image while cleaning up the old key.
func (s *GearService) UpdateItem(ctx context.Context, gearID, itemID string, input GearItemInput) (GearItemResponse, error) {
	cleanGearID := strings.TrimSpace(gearID)
	cleanItemID := strings.TrimSpace(itemID)
	if !isValidUUID(cleanGearID) || !isValidUUID(cleanItemID) {
		return GearItemResponse{}, ErrNotFound
	}

	existing, err := s.repo.GetItemByID(ctx, cleanGearID, cleanItemID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return GearItemResponse{}, ErrNotFound
		}
		return GearItemResponse{}, fmt.Errorf("get existing gear item: %w", err)
	}

	record, err := validateGearItemMetadata(input, existing.HasWatermark, existing.IsActive)
	if err != nil {
		return GearItemResponse{}, err
	}
	record.ID = cleanItemID
	record.GearID = cleanGearID
	record.ImageObjectKey = existing.ImageObjectKey
	record.ImageWidth = existing.ImageWidth
	record.ImageHeight = existing.ImageHeight

	uploadedKey, err := s.resolveGearItemImage(ctx, cleanGearID, input, &record, false)
	if err != nil {
		return GearItemResponse{}, err
	}

	updated, err := s.repo.UpdateItem(ctx, record)
	if err != nil {
		if uploadedKey != "" {
			deleteObjectQuietly(ctx, s.store, s.logger, uploadedKey)
		}
		if errors.Is(err, repository.ErrNotFound) {
			return GearItemResponse{}, ErrNotFound
		}
		return GearItemResponse{}, fmt.Errorf("update gear item: %w", err)
	}

	if existing.ImageObjectKey != "" && record.ImageObjectKey != existing.ImageObjectKey {
		deleteObjectQuietly(ctx, s.store, s.logger, existing.ImageObjectKey)
	}

	return s.toGearItemResponse(ctx, updated)
}

// DeleteItem removes a child gear item and deletes its image object from Neon Object Storage.
func (s *GearService) DeleteItem(ctx context.Context, gearID, itemID string) error {
	cleanGearID := strings.TrimSpace(gearID)
	cleanItemID := strings.TrimSpace(itemID)
	if !isValidUUID(cleanGearID) || !isValidUUID(cleanItemID) {
		return ErrNotFound
	}

	objectKey, err := s.repo.DeleteItem(ctx, cleanGearID, cleanItemID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return ErrNotFound
		}
		return fmt.Errorf("delete gear item: %w", err)
	}

	deleteObjectQuietly(ctx, s.store, s.logger, objectKey)
	return nil
}

func (s *GearService) resolveGearItemImage(
	ctx context.Context,
	gearID string,
	input GearItemInput,
	record *repository.GearItem,
	required bool,
) (string, error) {
	switch {
	case input.Image != nil:
		validated, err := ValidateImageUpload(input.Image.Reader, input.Image.Filename, input.Image.ContentType)
		if err != nil {
			return "", err
		}

		objectKey, err := GenerateGearItemObjectKey(gearID, validated.Extension)
		if err != nil {
			return "", err
		}

		if err := s.store.Upload(ctx, objectKey, validated.ContentType, bytes.NewReader(validated.Data), validated.Size); err != nil {
			return "", fmt.Errorf("upload gear item image: %w", err)
		}

		w := validated.Width
		h := validated.Height
		record.ImageObjectKey = objectKey
		record.ImageWidth = &w
		record.ImageHeight = &h
		return objectKey, nil

	case input.ImageObjectKey != nil && strings.TrimSpace(*input.ImageObjectKey) != "":
		cleanKey, err := validatePreuploadedImageObjectKey(*input.ImageObjectKey, "gears")
		if err != nil {
			return "", err
		}
		w, err := validateOptionalImageDimension(input.ImageWidth, "image_width")
		if err != nil {
			return "", err
		}
		h, err := validateOptionalImageDimension(input.ImageHeight, "image_height")
		if err != nil {
			return "", err
		}
		record.ImageObjectKey = cleanKey
		record.ImageWidth = w
		record.ImageHeight = h
		return "", nil

	default:
		if required {
			return "", ValidationError{Message: "image file or image_object_key is required"}
		}
		return "", nil
	}
}

func (s *GearService) toGearResponse(ctx context.Context, g repository.Gear, items []repository.GearItem) (GearResponse, error) {
	signedItems := make([]GearItemResponse, 0, len(items))
	for _, item := range items {
		signed, err := s.toGearItemResponse(ctx, item)
		if err != nil {
			return GearResponse{}, err
		}
		signedItems = append(signedItems, signed)
	}

	return GearResponse{
		ID:          g.ID,
		Title:       g.Title,
		Description: g.Description,
		SortOrder:   g.SortOrder,
		IsActive:    g.IsActive,
		Items:       signedItems,
		CreatedAt:   g.CreatedAt,
		UpdatedAt:   g.UpdatedAt,
	}, nil
}

func (s *GearService) toGearItemResponse(ctx context.Context, item repository.GearItem) (GearItemResponse, error) {
	signedURL, err := s.store.GenerateSignedURL(ctx, item.ImageObjectKey)
	if err != nil {
		return GearItemResponse{}, fmt.Errorf("sign gear item image URL: %w", err)
	}

	return GearItemResponse{
		ID:           item.ID,
		GearID:       item.GearID,
		Name:         item.Name,
		Description:  item.Description,
		ImageURL:     signedURL,
		ImageWidth:   item.ImageWidth,
		ImageHeight:  item.ImageHeight,
		HasWatermark: item.HasWatermark,
		SortOrder:    item.SortOrder,
		IsActive:     item.IsActive,
		CreatedAt:    item.CreatedAt,
		UpdatedAt:    item.UpdatedAt,
	}, nil
}

func validateGearMetadata(input GearInput, defaultActive bool) (repository.Gear, error) {
	title := strings.TrimSpace(input.Title)
	if title == "" || len(title) > 150 {
		return repository.Gear{}, ValidationError{Message: "title is required and must not exceed 150 characters"}
	}

	desc, err := normalizeOptionalString(input.Description, 2000, "description")
	if err != nil {
		return repository.Gear{}, err
	}

	return repository.Gear{
		Title:       title,
		Description: desc,
		SortOrder:   input.SortOrder,
		IsActive:    boolOrDefault(input.IsActive, defaultActive),
	}, nil
}

func validateGearItemMetadata(input GearItemInput, defaultWatermark, defaultActive bool) (repository.GearItem, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" || len(name) > 150 {
		return repository.GearItem{}, ValidationError{Message: "name is required and must not exceed 150 characters"}
	}

	desc, err := normalizeOptionalString(input.Description, 2000, "description")
	if err != nil {
		return repository.GearItem{}, err
	}

	return repository.GearItem{
		Name:         name,
		Description:  desc,
		HasWatermark: boolOrDefault(input.HasWatermark, defaultWatermark),
		SortOrder:    input.SortOrder,
		IsActive:     boolOrDefault(input.IsActive, defaultActive),
	}, nil
}
