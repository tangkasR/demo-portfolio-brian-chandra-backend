package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"portfolio-brian-backend/internal/repository"
)

// AdvantageRepository defines persistence operations needed by AdvantageService.
type AdvantageRepository interface {
	List(ctx context.Context, activeOnly bool, limit, offset int) ([]repository.Advantage, int, error)
	Create(ctx context.Context, a repository.Advantage) (repository.Advantage, error)
	Update(ctx context.Context, a repository.Advantage) (repository.Advantage, error)
	Delete(ctx context.Context, id string) error
	Reorder(ctx context.Context, items []repository.AdvantageReorderItem) error
}

// AdvantageInput holds validated input fields for creating or updating an advantage.
type AdvantageInput struct {
	PointText   string  `json:"point_text"`
	Description *string `json:"description"`
	SortOrder   int     `json:"sort_order"`
	IsActive    *bool   `json:"is_active"`
}

// AdvantageReorderInput maps an advantage ID to a sort_order position.
type AdvantageReorderInput struct {
	ID        string `json:"id"`
	SortOrder int    `json:"sort_order"`
}

// AdvantageService manages business rules for value propositions / advantages.
type AdvantageService struct {
	repo AdvantageRepository
}

// NewAdvantageService constructs an AdvantageService.
func NewAdvantageService(repo AdvantageRepository) (*AdvantageService, error) {
	if repo == nil {
		return nil, errors.New("advantage service: repository is required")
	}
	return &AdvantageService{repo: repo}, nil
}

// List returns paginated advantages ordered by sort_order.
func (s *AdvantageService) List(ctx context.Context, activeOnly bool, limit, offset int) ([]repository.Advantage, int, error) {
	limit, offset = normalizePagination(limit, offset)
	items, total, err := s.repo.List(ctx, activeOnly, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list advantages: %w", err)
	}
	return items, total, nil
}

// Create validates and inserts a new advantage.
func (s *AdvantageService) Create(ctx context.Context, input AdvantageInput) (repository.Advantage, error) {
	record, err := validateAdvantageInput(input)
	if err != nil {
		return repository.Advantage{}, err
	}

	created, err := s.repo.Create(ctx, record)
	if err != nil {
		return repository.Advantage{}, fmt.Errorf("create advantage: %w", err)
	}
	return created, nil
}

// Update validates and updates an existing advantage by UUID.
func (s *AdvantageService) Update(ctx context.Context, id string, input AdvantageInput) (repository.Advantage, error) {
	cleanID := strings.TrimSpace(id)
	if !isValidUUID(cleanID) {
		return repository.Advantage{}, ErrNotFound
	}

	record, err := validateAdvantageInput(input)
	if err != nil {
		return repository.Advantage{}, err
	}
	record.ID = cleanID

	updated, err := s.repo.Update(ctx, record)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return repository.Advantage{}, ErrNotFound
		}
		return repository.Advantage{}, fmt.Errorf("update advantage: %w", err)
	}
	return updated, nil
}

// Delete removes an advantage by UUID.
func (s *AdvantageService) Delete(ctx context.Context, id string) error {
	cleanID := strings.TrimSpace(id)
	if !isValidUUID(cleanID) {
		return ErrNotFound
	}

	if err := s.repo.Delete(ctx, cleanID); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return ErrNotFound
		}
		return fmt.Errorf("delete advantage: %w", err)
	}
	return nil
}

// Reorder atomically updates sort_order for a batch of advantages.
func (s *AdvantageService) Reorder(ctx context.Context, items []AdvantageReorderInput) error {
	if len(items) == 0 {
		return ValidationError{Message: "items must not be empty"}
	}

	seen := make(map[string]struct{}, len(items))
	repoItems := make([]repository.AdvantageReorderItem, 0, len(items))

	for _, item := range items {
		cleanID := strings.TrimSpace(item.ID)
		if !isValidUUID(cleanID) {
			return ValidationError{Message: "each item id must be a valid UUID"}
		}
		if _, dup := seen[cleanID]; dup {
			return ValidationError{Message: "duplicate advantage id in reorder payload"}
		}
		seen[cleanID] = struct{}{}
		repoItems = append(repoItems, repository.AdvantageReorderItem{
			ID:        cleanID,
			SortOrder: item.SortOrder,
		})
	}

	if err := s.repo.Reorder(ctx, repoItems); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return ErrNotFound
		}
		return fmt.Errorf("reorder advantages: %w", err)
	}
	return nil
}

func validateAdvantageInput(input AdvantageInput) (repository.Advantage, error) {
	pointText := strings.TrimSpace(input.PointText)
	if pointText == "" || len(pointText) > 255 {
		return repository.Advantage{}, ValidationError{Message: "point_text is required and must not exceed 255 characters"}
	}

	desc, err := normalizeOptionalString(input.Description, 2000, "description")
	if err != nil {
		return repository.Advantage{}, err
	}

	return repository.Advantage{
		PointText:   pointText,
		Description: desc,
		SortOrder:   input.SortOrder,
		IsActive:    boolOrDefault(input.IsActive, true),
	}, nil
}
