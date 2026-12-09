package repository

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// OverviewPermissionFlags controls which aggregate metrics are queried for the caller.
type OverviewPermissionFlags struct {
	Services   bool
	Advantages bool
	Gears      bool
	Workflows  bool
	Projects   bool
	ShareLinks bool
}

// OverviewCounts holds nullable aggregate counts returned by GET /api/admin/overview.
type OverviewCounts struct {
	ServicesTotal         *int `json:"services_total"`
	ActiveServicesTotal   *int `json:"active_services_total"`
	AdvantagesTotal       *int `json:"advantages_total"`
	GearsTotal            *int `json:"gears_total"`
	WorkflowsTotal        *int `json:"workflows_total"`
	ProjectsTotal         *int `json:"projects_total"`
	ShareLinksTotal       *int `json:"share_links_total"`
	ActiveShareLinksTotal *int `json:"active_share_links_total"`
	MultiIPWarningCount   *int `json:"multi_ip_warning_count"`
}

// OverviewRepository executes single-query aggregate dashboard counts gated by RBAC flags.
type OverviewRepository struct {
	pool *pgxpool.Pool
}

// NewOverviewRepository constructs an OverviewRepository backed by a pgxpool.Pool.
func NewOverviewRepository(pool *pgxpool.Pool) *OverviewRepository {
	return &OverviewRepository{pool: pool}
}

// GetOverview fetches module counts in a single parameterized query, returning nil for modules not allowed.
func (r *OverviewRepository) GetOverview(ctx context.Context, flags OverviewPermissionFlags) (OverviewCounts, error) {
	const query = `
		SELECT
			CASE WHEN $1::boolean THEN (SELECT COUNT(*)::int FROM services) ELSE NULL END,
			CASE WHEN $1::boolean THEN (SELECT COUNT(*)::int FROM services WHERE is_active = TRUE) ELSE NULL END,
			CASE WHEN $2::boolean THEN (SELECT COUNT(*)::int FROM advantages) ELSE NULL END,
			CASE WHEN $3::boolean THEN (SELECT COUNT(*)::int FROM gears) ELSE NULL END,
			CASE WHEN $4::boolean THEN (SELECT COUNT(*)::int FROM workflows) ELSE NULL END,
			CASE WHEN $5::boolean THEN (SELECT COUNT(*)::int FROM projects) ELSE NULL END,
			CASE WHEN $6::boolean THEN (SELECT COUNT(*)::int FROM client_share_links) ELSE NULL END,
			CASE WHEN $6::boolean THEN (SELECT COUNT(*)::int FROM client_share_links WHERE is_active = TRUE AND expires_at > NOW()) ELSE NULL END,
			CASE WHEN $6::boolean THEN (
				SELECT COUNT(*)::int
				FROM (
					SELECT share_link_id
					FROM client_share_ip_rules
					GROUP BY share_link_id
					HAVING COUNT(DISTINCT ip_address) > 1
				) multi
			) ELSE NULL END
	`

	var counts OverviewCounts
	if err := r.pool.QueryRow(
		ctx,
		query,
		flags.Services,
		flags.Advantages,
		flags.Gears,
		flags.Workflows,
		flags.Projects,
		flags.ShareLinks,
	).Scan(
		&counts.ServicesTotal,
		&counts.ActiveServicesTotal,
		&counts.AdvantagesTotal,
		&counts.GearsTotal,
		&counts.WorkflowsTotal,
		&counts.ProjectsTotal,
		&counts.ShareLinksTotal,
		&counts.ActiveShareLinksTotal,
		&counts.MultiIPWarningCount,
	); err != nil {
		return OverviewCounts{}, fmt.Errorf("fetch admin overview counts: %w", err)
	}

	return counts, nil
}
