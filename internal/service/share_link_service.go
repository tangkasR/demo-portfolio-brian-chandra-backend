package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"time"

	"portfolio-brian-backend/internal/repository"
	"portfolio-brian-backend/internal/storage"
)

const (
	shareTokenNumBytes = 32
	maxClientNameLen   = 150
	maxShareNotesLen   = 2000
	defaultAccessLogs  = 100
)

// ShareLinkRepository defines persistence operations needed by ShareLinkService.
type ShareLinkRepository interface {
	Create(ctx context.Context, link repository.ClientShareLink) (repository.ClientShareLink, error)
	ListSummaries(ctx context.Context, limit, offset int) ([]repository.ClientShareLinkSummary, int, error)
	GetByID(ctx context.Context, id string) (repository.ClientShareLink, error)
	GetByToken(ctx context.Context, token string) (repository.ClientShareLink, error)
	Update(ctx context.Context, link repository.ClientShareLink) (repository.ClientShareLink, error)
	Delete(ctx context.Context, id string) error
	GetIPRule(ctx context.Context, shareLinkID, ipAddress string) (repository.ClientShareIPRule, error)
	CountIPRules(ctx context.Context, shareLinkID string) (int, error)
	UpsertAllowedIPRule(ctx context.Context, shareLinkID, ipAddress, userAgent string) error
	ListIPRules(ctx context.Context, shareLinkID string) ([]repository.ClientShareIPRule, error)
	GetIPRuleByID(ctx context.Context, shareLinkID, ipRuleID string) (repository.ClientShareIPRule, error)
	UpdateIPRule(ctx context.Context, shareLinkID, ipRuleID, status string, expiresAt *time.Time) (repository.ClientShareIPRule, error)
	CreateAccessLog(ctx context.Context, entry repository.ClientShareAccessLog) error
	ListAccessLogs(ctx context.Context, shareLinkID string, limit int) ([]repository.ClientShareAccessLog, error)
	CountUniqueIPs(ctx context.Context, shareLinkID string) (int, error)
}

// ShareProjectReader defines read operations on published projects and gallery images for share links.
type ShareProjectReader interface {
	ListPublishedByIDs(ctx context.Context, allowedIDs []string) ([]repository.Project, error)
	GetBySlug(ctx context.Context, slug string, publishedOnly bool) (repository.Project, error)
	ListImagesByProjectIDs(ctx context.Context, projectIDs []string) (map[string][]repository.ProjectImage, error)
}

// OptionalTime distinguishes an omitted JSON field from explicit null or an RFC3339 timestamp.
type OptionalTime struct {
	Set   bool
	Value *time.Time
}

// UnmarshalJSON parses omitted, null, or RFC3339 timestamp strings into OptionalTime.
func (o *OptionalTime) UnmarshalJSON(data []byte) error {
	o.Set = true
	trimmed := bytes.TrimSpace(data)
	if bytes.Equal(trimmed, []byte("null")) {
		o.Value = nil
		return nil
	}
	var raw string
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return err
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		o.Value = nil
		return nil
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return err
	}
	utc := parsed.UTC()
	o.Value = &utc
	return nil
}

// CreateShareLinkInput holds parameters for creating a private client share link.
type CreateShareLinkInput struct {
	ClientName        string    `json:"client_name"`
	Notes             *string   `json:"notes"`
	ExpiresAt         time.Time `json:"expires_at"`
	IPPolicy          string    `json:"ip_policy"`
	AllowedProjectIDs []string  `json:"allowed_project_ids"`
}

// UpdateShareLinkInput holds partial update fields for PATCH /api/admin/share-links/{id}.
type UpdateShareLinkInput struct {
	ClientName        *string    `json:"client_name"`
	Notes             *string    `json:"notes"`
	ExpiresAt         *time.Time `json:"expires_at"`
	IsActive          *bool      `json:"is_active"`
	IPPolicy          *string    `json:"ip_policy"`
	AllowedProjectIDs *[]string  `json:"allowed_project_ids"`
}

// UpdateIPRuleInput holds status and optional per-IP expiry updates (supporting explicit null clear).
type UpdateIPRuleInput struct {
	Status    *string      `json:"status"`
	ExpiresAt OptionalTime `json:"expires_at"`
}

// ShareLinkDetailResponse returns a share link along with IP rules, access logs, and multi-IP warning stats.
type ShareLinkDetailResponse struct {
	repository.ClientShareLink
	UniqueIPCount     int                               `json:"unique_ip_count"`
	HasMultiIPWarning bool                              `json:"has_multi_ip_warning"`
	IPRules           []repository.ClientShareIPRule    `json:"ip_rules"`
	AccessLogs        []repository.ClientShareAccessLog `json:"access_logs"`
}

// SharedPortfolioResponse is returned by GET /api/share/{token} with full project media & galleries.
type SharedPortfolioResponse struct {
	ClientName string                  `json:"client_name"`
	ExpiresAt  time.Time               `json:"expires_at"`
	Projects   []ProjectDetailResponse `json:"projects"`
}

// ShareLinkService manages private client share links, IP rules, access audit logs, and shared media.
type ShareLinkService struct {
	shareRepo   ShareLinkRepository
	projectRepo ShareProjectReader
	store       storage.ObjectStore
	logger      *slog.Logger
	nowFunc     func() time.Time
}

// NewShareLinkService constructs a ShareLinkService.
func NewShareLinkService(
	shareRepo ShareLinkRepository,
	projectRepo ShareProjectReader,
	store storage.ObjectStore,
	logger *slog.Logger,
) (*ShareLinkService, error) {
	if shareRepo == nil {
		return nil, errors.New("share link service: share repository is required")
	}
	if projectRepo == nil {
		return nil, errors.New("share link service: project repository is required")
	}
	if store == nil {
		return nil, errors.New("share link service: object store is required")
	}
	return &ShareLinkService{
		shareRepo:   shareRepo,
		projectRepo: projectRepo,
		store:       store,
		logger:      logger,
		nowFunc:     func() time.Time { return time.Now().UTC() },
	}, nil
}

// SetNowFunc overrides the clock function (intended for deterministic testing).
func (s *ShareLinkService) SetNowFunc(fn func() time.Time) {
	if fn != nil {
		s.nowFunc = fn
	}
}

// GenerateShareToken creates a cryptographically random URL-safe token using at least 32 bytes.
func GenerateShareToken() (string, error) {
	buf := make([]byte, shareTokenNumBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate share token entropy: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// GetSharedPortfolio validates token + client IP rules and returns authorized published projects
// complete with presigned video and project_images URLs.
func (s *ShareLinkService) GetSharedPortfolio(ctx context.Context, token, clientIP, userAgent, requestPath string) (SharedPortfolioResponse, error) {
	link, err := s.validateAndTrackAccess(ctx, token, clientIP, userAgent, requestPath)
	if err != nil {
		return SharedPortfolioResponse{}, err
	}

	projects, err := s.projectRepo.ListPublishedByIDs(ctx, link.AllowedProjectIDs)
	if err != nil {
		return SharedPortfolioResponse{}, fmt.Errorf("load shared projects: %w", err)
	}

	projectIDs := make([]string, 0, len(projects))
	for _, p := range projects {
		projectIDs = append(projectIDs, p.ID)
	}

	imagesByProject, err := s.projectRepo.ListImagesByProjectIDs(ctx, projectIDs)
	if err != nil {
		return SharedPortfolioResponse{}, fmt.Errorf("load shared project galleries: %w", err)
	}

	details := make([]ProjectDetailResponse, 0, len(projects))
	for _, p := range projects {
		detail, err := buildProjectDetailResponse(ctx, s.store, p, imagesByProject[p.ID])
		if err != nil {
			return SharedPortfolioResponse{}, err
		}
		details = append(details, detail)
	}

	return SharedPortfolioResponse{
		ClientName: link.ClientName,
		ExpiresAt:  link.ExpiresAt,
		Projects:   details,
	}, nil
}

// GetSharedProjectBySlug validates token + client IP rules and returns one shared project with video & images.
func (s *ShareLinkService) GetSharedProjectBySlug(ctx context.Context, token, slug, clientIP, userAgent, requestPath string) (ProjectDetailResponse, error) {
	link, err := s.validateAndTrackAccess(ctx, token, clientIP, userAgent, requestPath)
	if err != nil {
		return ProjectDetailResponse{}, err
	}

	cleanSlug := strings.TrimSpace(slug)
	if cleanSlug == "" {
		return ProjectDetailResponse{}, ErrNotFound
	}

	project, err := s.projectRepo.GetBySlug(ctx, cleanSlug, true)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return ProjectDetailResponse{}, ErrNotFound
		}
		return ProjectDetailResponse{}, fmt.Errorf("get shared project by slug: %w", err)
	}

	if len(link.AllowedProjectIDs) > 0 && !containsString(link.AllowedProjectIDs, project.ID) {
		return ProjectDetailResponse{}, ErrNotFound
	}

	imagesByProject, err := s.projectRepo.ListImagesByProjectIDs(ctx, []string{project.ID})
	if err != nil {
		return ProjectDetailResponse{}, fmt.Errorf("load shared project images: %w", err)
	}

	return buildProjectDetailResponse(ctx, s.store, project, imagesByProject[project.ID])
}

// Create generates a new private client share link.
func (s *ShareLinkService) Create(ctx context.Context, input CreateShareLinkInput) (repository.ClientShareLink, error) {
	clientName := strings.TrimSpace(input.ClientName)
	if clientName == "" || len(clientName) > maxClientNameLen {
		return repository.ClientShareLink{}, ValidationError{Message: "client_name is required and must not exceed 150 characters"}
	}

	notes, err := normalizeOptionalString(input.Notes, maxShareNotesLen, "notes")
	if err != nil {
		return repository.ClientShareLink{}, err
	}

	if input.ExpiresAt.IsZero() || !input.ExpiresAt.After(s.nowFunc()) {
		return repository.ClientShareLink{}, ValidationError{Message: "expires_at must be a future timestamp"}
	}

	ipPolicy := strings.TrimSpace(input.IPPolicy)
	if ipPolicy == "" {
		ipPolicy = "monitor"
	}
	if ipPolicy != "monitor" && ipPolicy != "strict" {
		return repository.ClientShareLink{}, ValidationError{Message: "ip_policy must be 'monitor' or 'strict'"}
	}

	allowedIDs, err := validateUUIDSlice(input.AllowedProjectIDs)
	if err != nil {
		return repository.ClientShareLink{}, err
	}

	token, err := GenerateShareToken()
	if err != nil {
		return repository.ClientShareLink{}, err
	}

	created, err := s.shareRepo.Create(ctx, repository.ClientShareLink{
		Token:             token,
		ClientName:        clientName,
		Notes:             notes,
		IsActive:          true,
		ExpiresAt:         input.ExpiresAt.UTC(),
		IPPolicy:          ipPolicy,
		AllowedProjectIDs: allowedIDs,
	})
	if err != nil {
		return repository.ClientShareLink{}, fmt.Errorf("create share link: %w", err)
	}
	return created, nil
}

// List returns paginated share links with unique IP counts and multi-IP warning flags.
func (s *ShareLinkService) List(ctx context.Context, limit, offset int) ([]repository.ClientShareLinkSummary, int, error) {
	limit, offset = normalizePagination(limit, offset)
	items, total, err := s.shareRepo.ListSummaries(ctx, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list share links: %w", err)
	}
	return items, total, nil
}

// GetDetail retrieves full link info, per-IP rules, access logs, and unique IP stats.
func (s *ShareLinkService) GetDetail(ctx context.Context, id string) (ShareLinkDetailResponse, error) {
	cleanID := strings.TrimSpace(id)
	if !isValidUUID(cleanID) {
		return ShareLinkDetailResponse{}, ErrNotFound
	}

	link, err := s.shareRepo.GetByID(ctx, cleanID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return ShareLinkDetailResponse{}, ErrNotFound
		}
		return ShareLinkDetailResponse{}, fmt.Errorf("get share link detail: %w", err)
	}

	rules, err := s.shareRepo.ListIPRules(ctx, cleanID)
	if err != nil {
		return ShareLinkDetailResponse{}, fmt.Errorf("list share link ip rules: %w", err)
	}

	logs, err := s.shareRepo.ListAccessLogs(ctx, cleanID, defaultAccessLogs)
	if err != nil {
		return ShareLinkDetailResponse{}, fmt.Errorf("list share link access logs: %w", err)
	}

	uniqueCount, err := s.shareRepo.CountUniqueIPs(ctx, cleanID)
	if err != nil {
		return ShareLinkDetailResponse{}, fmt.Errorf("count share link unique ips: %w", err)
	}

	return ShareLinkDetailResponse{
		ClientShareLink:   link,
		UniqueIPCount:     uniqueCount,
		HasMultiIPWarning: uniqueCount > 1,
		IPRules:           rules,
		AccessLogs:        logs,
	}, nil
}

// Update modifies expires_at, is_active, ip_policy, allowed_project_ids, client_name, or notes on a share link.
func (s *ShareLinkService) Update(ctx context.Context, id string, input UpdateShareLinkInput) (repository.ClientShareLink, error) {
	cleanID := strings.TrimSpace(id)
	if !isValidUUID(cleanID) {
		return repository.ClientShareLink{}, ErrNotFound
	}

	existing, err := s.shareRepo.GetByID(ctx, cleanID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return repository.ClientShareLink{}, ErrNotFound
		}
		return repository.ClientShareLink{}, fmt.Errorf("load share link for update: %w", err)
	}

	if input.ClientName != nil {
		name := strings.TrimSpace(*input.ClientName)
		if name == "" || len(name) > maxClientNameLen {
			return repository.ClientShareLink{}, ValidationError{Message: "client_name must not be empty or exceed 150 characters"}
		}
		existing.ClientName = name
	}
	if input.Notes != nil {
		notes, err := normalizeOptionalString(input.Notes, maxShareNotesLen, "notes")
		if err != nil {
			return repository.ClientShareLink{}, err
		}
		existing.Notes = notes
	}
	if input.ExpiresAt != nil {
		if input.ExpiresAt.IsZero() {
			return repository.ClientShareLink{}, ValidationError{Message: "expires_at must be a valid timestamp"}
		}
		existing.ExpiresAt = input.ExpiresAt.UTC()
	}
	if input.IsActive != nil {
		existing.IsActive = *input.IsActive
	}
	if input.IPPolicy != nil {
		policy := strings.TrimSpace(*input.IPPolicy)
		if policy != "monitor" && policy != "strict" {
			return repository.ClientShareLink{}, ValidationError{Message: "ip_policy must be 'monitor' or 'strict'"}
		}
		existing.IPPolicy = policy
	}
	if input.AllowedProjectIDs != nil {
		allowedIDs, err := validateUUIDSlice(*input.AllowedProjectIDs)
		if err != nil {
			return repository.ClientShareLink{}, err
		}
		existing.AllowedProjectIDs = allowedIDs
	}

	updated, err := s.shareRepo.Update(ctx, existing)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return repository.ClientShareLink{}, ErrNotFound
		}
		return repository.ClientShareLink{}, fmt.Errorf("update share link: %w", err)
	}
	return updated, nil
}

// Delete removes a share link and its associated IP rules and access logs.
func (s *ShareLinkService) Delete(ctx context.Context, id string) error {
	cleanID := strings.TrimSpace(id)
	if !isValidUUID(cleanID) {
		return ErrNotFound
	}

	if err := s.shareRepo.Delete(ctx, cleanID); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return ErrNotFound
		}
		return fmt.Errorf("delete share link: %w", err)
	}
	return nil
}

// UpdateIPRule modifies status ('allowed'/'blocked') and/or per-IP expires_at (including clearing via null).
// ipRuleID may be either the IP rule UUID (client_share_ip_rules.id) or the IP address string itself.
func (s *ShareLinkService) UpdateIPRule(ctx context.Context, shareLinkID, ipRuleID string, input UpdateIPRuleInput) (repository.ClientShareIPRule, error) {
	cleanLinkID := strings.TrimSpace(shareLinkID)
	cleanTarget := strings.TrimSpace(ipRuleID)
	if !isValidUUID(cleanLinkID) || cleanTarget == "" {
		return repository.ClientShareIPRule{}, ErrNotFound
	}

	var (
		existing repository.ClientShareIPRule
		err      error
	)
	switch {
	case isValidUUID(cleanTarget):
		existing, err = s.shareRepo.GetIPRuleByID(ctx, cleanLinkID, cleanTarget)
	default:
		parsedIP := net.ParseIP(cleanTarget)
		if parsedIP == nil {
			return repository.ClientShareIPRule{}, ErrNotFound
		}
		existing, err = s.shareRepo.GetIPRule(ctx, cleanLinkID, parsedIP.String())
	}
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return repository.ClientShareIPRule{}, ErrNotFound
		}
		return repository.ClientShareIPRule{}, fmt.Errorf("get share ip rule: %w", err)
	}

	status := existing.Status
	if input.Status != nil {
		sVal := strings.TrimSpace(*input.Status)
		if sVal != "allowed" && sVal != "blocked" {
			return repository.ClientShareIPRule{}, ValidationError{Message: "status must be 'allowed' or 'blocked'"}
		}
		status = sVal
	}

	expiresAt := existing.ExpiresAt
	if input.ExpiresAt.Set {
		expiresAt = input.ExpiresAt.Value
	}

	updated, err := s.shareRepo.UpdateIPRule(ctx, cleanLinkID, existing.ID, status, expiresAt)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return repository.ClientShareIPRule{}, ErrNotFound
		}
		return repository.ClientShareIPRule{}, fmt.Errorf("update share ip rule: %w", err)
	}
	return updated, nil
}

func (s *ShareLinkService) validateAndTrackAccess(ctx context.Context, token, clientIP, userAgent, requestPath string) (repository.ClientShareLink, error) {
	cleanToken := strings.TrimSpace(token)
	if cleanToken == "" {
		return repository.ClientShareLink{}, ErrNotFound
	}

	link, err := s.shareRepo.GetByToken(ctx, cleanToken)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return repository.ClientShareLink{}, ErrNotFound
		}
		return repository.ClientShareLink{}, fmt.Errorf("lookup share link token: %w", err)
	}

	cleanIP := normalizeClientIPForDB(clientIP)
	uaPtr := normalizeUserAgent(userAgent)

	recordBlocked := func(reason string, retErr error) (repository.ClientShareLink, error) {
		r := reason
		if logErr := s.shareRepo.CreateAccessLog(ctx, repository.ClientShareAccessLog{
			ShareLinkID:      link.ID,
			IPAddress:        cleanIP,
			UserAgent:        uaPtr,
			EndpointAccessed: requestPath,
			WasBlocked:       true,
			BlockReason:      &r,
		}); logErr != nil && s.logger != nil {
			s.logger.WarnContext(ctx, "failed to record blocked share access log", "share_link_id", link.ID, "error", logErr)
		}
		return repository.ClientShareLink{}, retErr
	}

	now := s.nowFunc()
	if !link.IsActive {
		return recordBlocked("link_inactive", ErrShareLinkInactive)
	}
	if now.After(link.ExpiresAt) {
		return recordBlocked("link_expired", ErrShareLinkExpired)
	}

	ipRule, err := s.shareRepo.GetIPRule(ctx, link.ID, cleanIP)
	if err == nil {
		if ipRule.Status == "blocked" {
			return recordBlocked("ip_blocked", ErrIPBlocked)
		}
		if ipRule.ExpiresAt != nil && now.After(*ipRule.ExpiresAt) {
			return recordBlocked("ip_expired", ErrIPExpired)
		}
	} else if errors.Is(err, repository.ErrNotFound) {
		if link.IPPolicy == "strict" {
			count, countErr := s.shareRepo.CountIPRules(ctx, link.ID)
			if countErr != nil {
				return repository.ClientShareLink{}, fmt.Errorf("count registered share ip rules: %w", countErr)
			}
			if count > 0 {
				return recordBlocked("strict_ip_policy", ErrStrictIPPolicy)
			}
		}
	} else {
		return repository.ClientShareLink{}, fmt.Errorf("check share ip rule: %w", err)
	}

	var uaStr string
	if uaPtr != nil {
		uaStr = *uaPtr
	}
	if err := s.shareRepo.UpsertAllowedIPRule(ctx, link.ID, cleanIP, uaStr); err != nil {
		return repository.ClientShareLink{}, fmt.Errorf("upsert share ip rule: %w", err)
	}

	if err := s.shareRepo.CreateAccessLog(ctx, repository.ClientShareAccessLog{
		ShareLinkID:      link.ID,
		IPAddress:        cleanIP,
		UserAgent:        uaPtr,
		EndpointAccessed: requestPath,
		WasBlocked:       false,
	}); err != nil {
		return repository.ClientShareLink{}, fmt.Errorf("record share access log: %w", err)
	}

	return link, nil
}

func validateUUIDSlice(ids []string) ([]string, error) {
	if len(ids) == 0 {
		return []string{}, nil
	}
	seen := make(map[string]struct{}, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		clean := strings.TrimSpace(id)
		if !isValidUUID(clean) {
			return nil, ValidationError{Message: "allowed_project_ids must contain valid UUIDs"}
		}
		if _, exists := seen[clean]; !exists {
			seen[clean] = struct{}{}
			out = append(out, clean)
		}
	}
	return out, nil
}

func containsString(slice []string, target string) bool {
	for _, v := range slice {
		if v == target {
			return true
		}
	}
	return false
}

func normalizeClientIPForDB(raw string) string {
	if parsed := net.ParseIP(strings.TrimSpace(raw)); parsed != nil {
		return parsed.String()
	}
	return "0.0.0.0"
}

func normalizeUserAgent(ua string) *string {
	trimmed := strings.TrimSpace(ua)
	if trimmed == "" {
		return nil
	}
	if len(trimmed) > 512 {
		trimmed = trimmed[:512]
	}
	return &trimmed
}
