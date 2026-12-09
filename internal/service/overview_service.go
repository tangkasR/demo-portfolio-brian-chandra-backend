package service

import (
	"context"
	"errors"
	"fmt"

	"portfolio-brian-backend/internal/repository"
)

// OverviewRepository defines aggregate query operations for the admin dashboard.
type OverviewRepository interface {
	GetOverview(ctx context.Context, flags repository.OverviewPermissionFlags) (repository.OverviewCounts, error)
}

// OverviewService returns RBAC-scoped summary metrics for GET /api/admin/overview.
type OverviewService struct {
	repo OverviewRepository
}

// NewOverviewService constructs an OverviewService.
func NewOverviewService(repo OverviewRepository) (*OverviewService, error) {
	if repo == nil {
		return nil, errors.New("overview service: repository is required")
	}
	return &OverviewService{repo: repo}, nil
}

// GetOverview returns aggregate metrics for modules the caller is allowed to read,
// returning null for modules without :read permission.
func (s *OverviewService) GetOverview(ctx context.Context, authCtx AuthContext) (repository.OverviewCounts, error) {
	flags := repository.OverviewPermissionFlags{
		Services:   authCtx.HasPermission("services:read"),
		Advantages: authCtx.HasPermission("advantages:read"),
		Gears:      authCtx.HasPermission("gears:read"),
		Workflows:  authCtx.HasPermission("workflows:read"),
		Projects:   authCtx.HasPermission("projects:read"),
		ShareLinks: authCtx.HasPermission("share_links:read"),
	}

	counts, err := s.repo.GetOverview(ctx, flags)
	if err != nil {
		return repository.OverviewCounts{}, fmt.Errorf("get admin overview: %w", err)
	}
	return counts, nil
}
