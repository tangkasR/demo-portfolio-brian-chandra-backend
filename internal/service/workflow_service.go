package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"portfolio-brian-backend/internal/repository"
)

// WorkflowRepository defines persistence operations needed by WorkflowService.
type WorkflowRepository interface {
	List(ctx context.Context, limit, offset int) ([]repository.WorkflowStep, int, error)
	Create(ctx context.Context, w repository.WorkflowStep) (repository.WorkflowStep, error)
	Update(ctx context.Context, w repository.WorkflowStep) (repository.WorkflowStep, error)
	Delete(ctx context.Context, id string) error
}

// WorkflowStepInput holds validated input fields for creating or updating a workflow step.
type WorkflowStepInput struct {
	StepNumber  int    `json:"step_number"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

// WorkflowService manages step-by-step photography workflow entries.
type WorkflowService struct {
	repo WorkflowRepository
}

// NewWorkflowService constructs a WorkflowService.
func NewWorkflowService(repo WorkflowRepository) (*WorkflowService, error) {
	if repo == nil {
		return nil, errors.New("workflow service: repository is required")
	}
	return &WorkflowService{repo: repo}, nil
}

// List returns paginated workflow steps ordered by step_number ASC.
func (s *WorkflowService) List(ctx context.Context, limit, offset int) ([]repository.WorkflowStep, int, error) {
	limit, offset = normalizePagination(limit, offset)
	items, total, err := s.repo.List(ctx, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list workflows: %w", err)
	}
	return items, total, nil
}

// Create validates and inserts a new workflow step.
func (s *WorkflowService) Create(ctx context.Context, input WorkflowStepInput) (repository.WorkflowStep, error) {
	record, err := validateWorkflowStepInput(input)
	if err != nil {
		return repository.WorkflowStep{}, err
	}

	created, err := s.repo.Create(ctx, record)
	if err != nil {
		return repository.WorkflowStep{}, fmt.Errorf("create workflow step: %w", err)
	}
	return created, nil
}

// Update validates and updates an existing workflow step by UUID.
func (s *WorkflowService) Update(ctx context.Context, id string, input WorkflowStepInput) (repository.WorkflowStep, error) {
	cleanID := strings.TrimSpace(id)
	if !isValidUUID(cleanID) {
		return repository.WorkflowStep{}, ErrNotFound
	}

	record, err := validateWorkflowStepInput(input)
	if err != nil {
		return repository.WorkflowStep{}, err
	}
	record.ID = cleanID

	updated, err := s.repo.Update(ctx, record)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return repository.WorkflowStep{}, ErrNotFound
		}
		return repository.WorkflowStep{}, fmt.Errorf("update workflow step: %w", err)
	}
	return updated, nil
}

// Delete removes a workflow step by UUID.
func (s *WorkflowService) Delete(ctx context.Context, id string) error {
	cleanID := strings.TrimSpace(id)
	if !isValidUUID(cleanID) {
		return ErrNotFound
	}

	if err := s.repo.Delete(ctx, cleanID); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return ErrNotFound
		}
		return fmt.Errorf("delete workflow step: %w", err)
	}
	return nil
}

func validateWorkflowStepInput(input WorkflowStepInput) (repository.WorkflowStep, error) {
	if input.StepNumber < 1 {
		return repository.WorkflowStep{}, ValidationError{Message: "step_number must be at least 1"}
	}

	title := strings.TrimSpace(input.Title)
	if title == "" || len(title) > 150 {
		return repository.WorkflowStep{}, ValidationError{Message: "title is required and must not exceed 150 characters"}
	}

	desc := strings.TrimSpace(input.Description)
	if desc == "" {
		return repository.WorkflowStep{}, ValidationError{Message: "description is required"}
	}

	return repository.WorkflowStep{
		StepNumber:  input.StepNumber,
		Title:       title,
		Description: desc,
	}, nil
}
