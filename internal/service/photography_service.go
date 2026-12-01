package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"portfolio-brian-backend/internal/repository"
)

// PhotographyServiceRepository defines persistence operations needed by PhotographyServiceManager.
type PhotographyServiceRepository interface {
	List(ctx context.Context, activeOnly bool, limit, offset int) ([]repository.PhotographyService, int, error)
	Create(ctx context.Context, s repository.PhotographyService) (repository.PhotographyService, error)
	Update(ctx context.Context, s repository.PhotographyService) (repository.PhotographyService, error)
	Delete(ctx context.Context, id string) error
}

// PhotographyServiceInput holds validated fields for creating or updating a service item.
type PhotographyServiceInput struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	SortOrder   int    `json:"sort_order"`
	IsActive    *bool  `json:"is_active"`
}

// PhotographyServiceManager manages photography service offerings.
type PhotographyServiceManager struct {
	repo PhotographyServiceRepository
}

// NewPhotographyServiceManager constructs a PhotographyServiceManager.
func NewPhotographyServiceManager(repo PhotographyServiceRepository) (*PhotographyServiceManager, error) {
	if repo == nil {
		return nil, errors.New("photography service manager: repository is required")
	}
	return &PhotographyServiceManager{repo: repo}, nil
}

// List returns paginated photography services ordered by sort_order.
func (m *PhotographyServiceManager) List(ctx context.Context, activeOnly bool, limit, offset int) ([]repository.PhotographyService, int, error) {
	limit, offset = normalizePagination(limit, offset)
	items, total, err := m.repo.List(ctx, activeOnly, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list services: %w", err)
	}
	return items, total, nil
}

// Create validates and inserts a new photography service.
func (m *PhotographyServiceManager) Create(ctx context.Context, input PhotographyServiceInput) (repository.PhotographyService, error) {
	record, err := validatePhotographyServiceInput(input)
	if err != nil {
		return repository.PhotographyService{}, err
	}

	created, err := m.repo.Create(ctx, record)
	if err != nil {
		return repository.PhotographyService{}, fmt.Errorf("create service: %w", err)
	}
	return created, nil
}

// Update validates and modifies an existing photography service by UUID.
func (m *PhotographyServiceManager) Update(ctx context.Context, id string, input PhotographyServiceInput) (repository.PhotographyService, error) {
	cleanID := strings.TrimSpace(id)
	if !isValidUUID(cleanID) {
		return repository.PhotographyService{}, ErrNotFound
	}

	record, err := validatePhotographyServiceInput(input)
	if err != nil {
		return repository.PhotographyService{}, err
	}
	record.ID = cleanID

	updated, err := m.repo.Update(ctx, record)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return repository.PhotographyService{}, ErrNotFound
		}
		return repository.PhotographyService{}, fmt.Errorf("update service: %w", err)
	}
	return updated, nil
}

// Delete removes a photography service by UUID.
func (m *PhotographyServiceManager) Delete(ctx context.Context, id string) error {
	cleanID := strings.TrimSpace(id)
	if !isValidUUID(cleanID) {
		return ErrNotFound
	}

	if err := m.repo.Delete(ctx, cleanID); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return ErrNotFound
		}
		return fmt.Errorf("delete service: %w", err)
	}
	return nil
}

func validatePhotographyServiceInput(input PhotographyServiceInput) (repository.PhotographyService, error) {
	title := strings.TrimSpace(input.Title)
	if title == "" || len(title) > 150 {
		return repository.PhotographyService{}, ValidationError{Message: "title is required and must not exceed 150 characters"}
	}

	desc := strings.TrimSpace(input.Description)
	if desc == "" {
		return repository.PhotographyService{}, ValidationError{Message: "description is required"}
	}

	return repository.PhotographyService{
		Title:       title,
		Description: desc,
		SortOrder:   input.SortOrder,
		IsActive:    boolOrDefault(input.IsActive, true),
	}, nil
}
