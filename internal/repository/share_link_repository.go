package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ClientShareLink represents a row in client_share_links.
type ClientShareLink struct {
	ID                string    `json:"id"`
	Token             string    `json:"token"`
	ClientName        string    `json:"client_name"`
	Notes             *string   `json:"notes"`
	IsActive          bool      `json:"is_active"`
	ExpiresAt         time.Time `json:"expires_at"`
	IPPolicy          string    `json:"ip_policy"`
	AllowedProjectIDs []string  `json:"allowed_project_ids"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// ClientShareLinkSummary combines a share link with aggregated unique-IP monitoring stats.
type ClientShareLinkSummary struct {
	ClientShareLink
	UniqueIPCount     int  `json:"unique_ip_count"`
	HasMultiIPWarning bool `json:"has_multi_ip_warning"`
}

// ClientShareIPRule represents a per-IP rule row in client_share_ip_rules.
type ClientShareIPRule struct {
	ID          string     `json:"id"`
	ShareLinkID string     `json:"share_link_id"`
	IPAddress   string     `json:"ip_address"`
	Status      string     `json:"status"`
	ExpiresAt   *time.Time `json:"expires_at"`
	AccessCount int        `json:"access_count"`
	UserAgent   *string    `json:"user_agent"`
	FirstSeenAt time.Time  `json:"first_seen_at"`
	LastSeenAt  time.Time  `json:"last_seen_at"`
}

// ClientShareAccessLog represents an audit row in client_share_access_logs.
type ClientShareAccessLog struct {
	ID               string    `json:"id"`
	ShareLinkID      string    `json:"share_link_id"`
	IPAddress        string    `json:"ip_address"`
	UserAgent        *string   `json:"user_agent"`
	EndpointAccessed string    `json:"endpoint_accessed"`
	WasBlocked       bool      `json:"was_blocked"`
	BlockReason      *string   `json:"block_reason"`
	AccessedAt       time.Time `json:"accessed_at"`
}

// ShareLinkRepository performs parameterized SQL operations on client_share_links,
// client_share_ip_rules, and client_share_access_logs.
type ShareLinkRepository struct {
	pool *pgxpool.Pool
}

// NewShareLinkRepository constructs a ShareLinkRepository backed by a pgxpool.Pool.
func NewShareLinkRepository(pool *pgxpool.Pool) *ShareLinkRepository {
	return &ShareLinkRepository{pool: pool}
}

const shareLinkSelectColumns = `
	id::text, token, client_name, notes, is_active, expires_at, ip_policy,
	COALESCE(allowed_project_ids::text[], '{}'::text[]), created_at, updated_at
`

func scanShareLink(scanner interface{ Scan(dest ...any) error }) (ClientShareLink, error) {
	var l ClientShareLink
	err := scanner.Scan(
		&l.ID,
		&l.Token,
		&l.ClientName,
		&l.Notes,
		&l.IsActive,
		&l.ExpiresAt,
		&l.IPPolicy,
		&l.AllowedProjectIDs,
		&l.CreatedAt,
		&l.UpdatedAt,
	)
	if l.AllowedProjectIDs == nil {
		l.AllowedProjectIDs = []string{}
	}
	return l, err
}

func scanShareIPRule(scanner interface{ Scan(dest ...any) error }) (ClientShareIPRule, error) {
	var r ClientShareIPRule
	err := scanner.Scan(
		&r.ID,
		&r.ShareLinkID,
		&r.IPAddress,
		&r.Status,
		&r.ExpiresAt,
		&r.AccessCount,
		&r.UserAgent,
		&r.FirstSeenAt,
		&r.LastSeenAt,
	)
	return r, err
}

func nullableUUIDArray(ids []string) []string {
	if len(ids) == 0 {
		return nil
	}
	return ids
}

// Create inserts a new client_share_links record.
func (r *ShareLinkRepository) Create(ctx context.Context, link ClientShareLink) (ClientShareLink, error) {
	query := fmt.Sprintf(`
		INSERT INTO client_share_links (
			token, client_name, notes, is_active, expires_at, ip_policy, allowed_project_ids
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7::uuid[])
		RETURNING %s
	`, shareLinkSelectColumns)

	created, err := scanShareLink(r.pool.QueryRow(
		ctx,
		query,
		link.Token,
		link.ClientName,
		link.Notes,
		link.IsActive,
		link.ExpiresAt,
		link.IPPolicy,
		nullableUUIDArray(link.AllowedProjectIDs),
	))
	if err != nil {
		return ClientShareLink{}, fmt.Errorf("create share link: %w", err)
	}
	return created, nil
}

// ListSummaries returns paginated share links with unique IP count and multi-IP warning flag.
func (r *ShareLinkRepository) ListSummaries(ctx context.Context, limit, offset int) ([]ClientShareLinkSummary, int, error) {
	const countQuery = `SELECT COUNT(*) FROM client_share_links`
	var total int
	if err := r.pool.QueryRow(ctx, countQuery).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count share links: %w", err)
	}

	const listQuery = `
		SELECT l.id::text, l.token, l.client_name, l.notes, l.is_active, l.expires_at, l.ip_policy,
		       COALESCE(l.allowed_project_ids::text[], '{}'::text[]), l.created_at, l.updated_at,
		       COALESCE(stats.unique_ip_count, 0)::int AS unique_ip_count
		FROM client_share_links l
		LEFT JOIN (
			SELECT share_link_id, COUNT(DISTINCT ip_address)::int AS unique_ip_count
			FROM client_share_access_logs
			GROUP BY share_link_id
		) stats ON stats.share_link_id = l.id
		ORDER BY l.created_at DESC
		LIMIT $1 OFFSET $2
	`

	rows, err := r.pool.Query(ctx, listQuery, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list share links: %w", err)
	}
	defer rows.Close()

	items := make([]ClientShareLinkSummary, 0)
	for rows.Next() {
		var s ClientShareLinkSummary
		if err := rows.Scan(
			&s.ID,
			&s.Token,
			&s.ClientName,
			&s.Notes,
			&s.IsActive,
			&s.ExpiresAt,
			&s.IPPolicy,
			&s.AllowedProjectIDs,
			&s.CreatedAt,
			&s.UpdatedAt,
			&s.UniqueIPCount,
		); err != nil {
			return nil, 0, fmt.Errorf("scan share link summary: %w", err)
		}
		if s.AllowedProjectIDs == nil {
			s.AllowedProjectIDs = []string{}
		}
		s.HasMultiIPWarning = s.UniqueIPCount > 1
		items = append(items, s)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate share link summaries: %w", err)
	}

	return items, total, nil
}

// GetByID retrieves a share link by UUID.
func (r *ShareLinkRepository) GetByID(ctx context.Context, id string) (ClientShareLink, error) {
	query := fmt.Sprintf(`
		SELECT %s
		FROM client_share_links
		WHERE id = $1::uuid
	`, shareLinkSelectColumns)

	link, err := scanShareLink(r.pool.QueryRow(ctx, query, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ClientShareLink{}, ErrNotFound
		}
		return ClientShareLink{}, fmt.Errorf("get share link by id: %w", err)
	}
	return link, nil
}

// GetByToken retrieves a share link by its secret token.
func (r *ShareLinkRepository) GetByToken(ctx context.Context, token string) (ClientShareLink, error) {
	query := fmt.Sprintf(`
		SELECT %s
		FROM client_share_links
		WHERE token = $1
	`, shareLinkSelectColumns)

	link, err := scanShareLink(r.pool.QueryRow(ctx, query, token))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ClientShareLink{}, ErrNotFound
		}
		return ClientShareLink{}, fmt.Errorf("get share link by token: %w", err)
	}
	return link, nil
}

// Update modifies editable metadata and policy fields of a share link.
func (r *ShareLinkRepository) Update(ctx context.Context, link ClientShareLink) (ClientShareLink, error) {
	query := fmt.Sprintf(`
		UPDATE client_share_links
		SET client_name = $2,
		    notes = $3,
		    is_active = $4,
		    expires_at = $5,
		    ip_policy = $6,
		    allowed_project_ids = $7::uuid[]
		WHERE id = $1::uuid
		RETURNING %s
	`, shareLinkSelectColumns)

	updated, err := scanShareLink(r.pool.QueryRow(
		ctx,
		query,
		link.ID,
		link.ClientName,
		link.Notes,
		link.IsActive,
		link.ExpiresAt,
		link.IPPolicy,
		nullableUUIDArray(link.AllowedProjectIDs),
	))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ClientShareLink{}, ErrNotFound
		}
		return ClientShareLink{}, fmt.Errorf("update share link: %w", err)
	}
	return updated, nil
}

// Delete removes a share link and cascades its IP rules and access logs.
func (r *ShareLinkRepository) Delete(ctx context.Context, id string) error {
	const query = `DELETE FROM client_share_links WHERE id = $1::uuid`

	tag, err := r.pool.Exec(ctx, query, id)
	if err != nil {
		return fmt.Errorf("delete share link: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// GetIPRule retrieves a rule for (shareLinkID, ipAddress).
func (r *ShareLinkRepository) GetIPRule(ctx context.Context, shareLinkID, ipAddress string) (ClientShareIPRule, error) {
	const query = `
		SELECT id::text, share_link_id::text, host(ip_address), status, expires_at,
		       access_count, user_agent, first_seen_at, last_seen_at
		FROM client_share_ip_rules
		WHERE share_link_id = $1::uuid AND ip_address = $2::inet
	`

	rule, err := scanShareIPRule(r.pool.QueryRow(ctx, query, shareLinkID, ipAddress))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ClientShareIPRule{}, ErrNotFound
		}
		return ClientShareIPRule{}, fmt.Errorf("get share ip rule: %w", err)
	}
	return rule, nil
}

// CountIPRules returns how many IP rules are already registered for shareLinkID.
func (r *ShareLinkRepository) CountIPRules(ctx context.Context, shareLinkID string) (int, error) {
	const query = `
		SELECT COUNT(*)::int
		FROM client_share_ip_rules
		WHERE share_link_id = $1::uuid
	`

	var count int
	if err := r.pool.QueryRow(ctx, query, shareLinkID).Scan(&count); err != nil {
		return 0, fmt.Errorf("count share ip rules: %w", err)
	}
	return count, nil
}

// UpsertAllowedIPRule records or increments an allowed IP access on a share link.
func (r *ShareLinkRepository) UpsertAllowedIPRule(ctx context.Context, shareLinkID, ipAddress, userAgent string) error {
	const query = `
		INSERT INTO client_share_ip_rules (
			share_link_id, ip_address, status, access_count, user_agent, first_seen_at, last_seen_at
		)
		VALUES ($1::uuid, $2::inet, 'allowed', 1, NULLIF($3, ''), NOW(), NOW())
		ON CONFLICT (share_link_id, ip_address) DO UPDATE SET
			access_count = client_share_ip_rules.access_count + 1,
			last_seen_at = NOW(),
			user_agent = COALESCE(NULLIF(EXCLUDED.user_agent, ''), client_share_ip_rules.user_agent)
	`

	if _, err := r.pool.Exec(ctx, query, shareLinkID, ipAddress, userAgent); err != nil {
		return fmt.Errorf("upsert allowed share ip rule: %w", err)
	}
	return nil
}

// ListIPRules returns all IP rules for shareLinkID ordered by last_seen_at DESC.
func (r *ShareLinkRepository) ListIPRules(ctx context.Context, shareLinkID string) ([]ClientShareIPRule, error) {
	const query = `
		SELECT id::text, share_link_id::text, host(ip_address), status, expires_at,
		       access_count, user_agent, first_seen_at, last_seen_at
		FROM client_share_ip_rules
		WHERE share_link_id = $1::uuid
		ORDER BY last_seen_at DESC
	`

	rows, err := r.pool.Query(ctx, query, shareLinkID)
	if err != nil {
		return nil, fmt.Errorf("list share ip rules: %w", err)
	}
	defer rows.Close()

	rules := make([]ClientShareIPRule, 0)
	for rows.Next() {
		rule, err := scanShareIPRule(rows)
		if err != nil {
			return nil, fmt.Errorf("scan share ip rule: %w", err)
		}
		rules = append(rules, rule)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate share ip rules: %w", err)
	}

	return rules, nil
}

// GetIPRuleByID retrieves one IP rule scoped to shareLinkID.
func (r *ShareLinkRepository) GetIPRuleByID(ctx context.Context, shareLinkID, ipRuleID string) (ClientShareIPRule, error) {
	const query = `
		SELECT id::text, share_link_id::text, host(ip_address), status, expires_at,
		       access_count, user_agent, first_seen_at, last_seen_at
		FROM client_share_ip_rules
		WHERE id = $1::uuid AND share_link_id = $2::uuid
	`

	rule, err := scanShareIPRule(r.pool.QueryRow(ctx, query, ipRuleID, shareLinkID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ClientShareIPRule{}, ErrNotFound
		}
		return ClientShareIPRule{}, fmt.Errorf("get share ip rule by id: %w", err)
	}
	return rule, nil
}

// UpdateIPRule updates status and optional per-IP expires_at for an IP rule.
func (r *ShareLinkRepository) UpdateIPRule(ctx context.Context, shareLinkID, ipRuleID, status string, expiresAt *time.Time) (ClientShareIPRule, error) {
	const query = `
		UPDATE client_share_ip_rules
		SET status = $3,
		    expires_at = $4
		WHERE id = $1::uuid AND share_link_id = $2::uuid
		RETURNING id::text, share_link_id::text, host(ip_address), status, expires_at,
		          access_count, user_agent, first_seen_at, last_seen_at
	`

	updated, err := scanShareIPRule(r.pool.QueryRow(ctx, query, ipRuleID, shareLinkID, status, expiresAt))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ClientShareIPRule{}, ErrNotFound
		}
		return ClientShareIPRule{}, fmt.Errorf("update share ip rule: %w", err)
	}
	return updated, nil
}

// CreateAccessLog inserts an access log event for a share link.
func (r *ShareLinkRepository) CreateAccessLog(ctx context.Context, entry ClientShareAccessLog) error {
	const query = `
		INSERT INTO client_share_access_logs (
			share_link_id, ip_address, user_agent, endpoint_accessed, was_blocked, block_reason
		)
		VALUES ($1::uuid, $2::inet, NULLIF($3, ''), NULLIF($4, ''), $5, $6)
	`

	var ua string
	if entry.UserAgent != nil {
		ua = *entry.UserAgent
	}

	if _, err := r.pool.Exec(ctx, query, entry.ShareLinkID, entry.IPAddress, ua, entry.EndpointAccessed, entry.WasBlocked, entry.BlockReason); err != nil {
		return fmt.Errorf("create share access log: %w", err)
	}
	return nil
}

// ListAccessLogs returns recent access log entries for shareLinkID.
func (r *ShareLinkRepository) ListAccessLogs(ctx context.Context, shareLinkID string, limit int) ([]ClientShareAccessLog, error) {
	const query = `
		SELECT id::text, share_link_id::text, host(ip_address), user_agent, COALESCE(endpoint_accessed, ''),
		       was_blocked, block_reason, accessed_at
		FROM client_share_access_logs
		WHERE share_link_id = $1::uuid
		ORDER BY accessed_at DESC
		LIMIT $2
	`

	rows, err := r.pool.Query(ctx, query, shareLinkID, limit)
	if err != nil {
		return nil, fmt.Errorf("list share access logs: %w", err)
	}
	defer rows.Close()

	logs := make([]ClientShareAccessLog, 0)
	for rows.Next() {
		var entry ClientShareAccessLog
		if err := rows.Scan(
			&entry.ID,
			&entry.ShareLinkID,
			&entry.IPAddress,
			&entry.UserAgent,
			&entry.EndpointAccessed,
			&entry.WasBlocked,
			&entry.BlockReason,
			&entry.AccessedAt,
		); err != nil {
			return nil, fmt.Errorf("scan share access log: %w", err)
		}
		logs = append(logs, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate share access logs: %w", err)
	}

	return logs, nil
}

// CountUniqueIPs counts distinct client IPs recorded in access logs for shareLinkID.
func (r *ShareLinkRepository) CountUniqueIPs(ctx context.Context, shareLinkID string) (int, error) {
	const query = `
		SELECT COUNT(DISTINCT ip_address)::int
		FROM client_share_access_logs
		WHERE share_link_id = $1::uuid
	`

	var count int
	if err := r.pool.QueryRow(ctx, query, shareLinkID).Scan(&count); err != nil {
		return 0, fmt.Errorf("count unique share ips: %w", err)
	}
	return count, nil
}
