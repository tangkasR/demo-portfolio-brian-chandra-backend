package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"portfolio-brian-backend/internal/repository"
	"portfolio-brian-backend/internal/service"
)

type stubShareLinkRepo struct {
	links map[string]repository.ClientShareLink
	rules map[string][]repository.ClientShareIPRule
	logs  map[string][]repository.ClientShareAccessLog
}

func newStubShareLinkRepo() *stubShareLinkRepo {
	return &stubShareLinkRepo{
		links: make(map[string]repository.ClientShareLink),
		rules: make(map[string][]repository.ClientShareIPRule),
		logs:  make(map[string][]repository.ClientShareAccessLog),
	}
}

func (r *stubShareLinkRepo) Create(ctx context.Context, link repository.ClientShareLink) (repository.ClientShareLink, error) {
	link.ID = "99999999-9999-4999-8999-999999999999"
	link.CreatedAt = time.Now().UTC()
	link.UpdatedAt = link.CreatedAt
	r.links[link.ID] = link
	return link, nil
}

func (r *stubShareLinkRepo) ListSummaries(ctx context.Context, limit, offset int) ([]repository.ClientShareLinkSummary, int, error) {
	out := make([]repository.ClientShareLinkSummary, 0, len(r.links))
	for _, l := range r.links {
		unique, _ := r.CountUniqueIPs(ctx, l.ID)
		out = append(out, repository.ClientShareLinkSummary{
			ClientShareLink:   l,
			UniqueIPCount:     unique,
			HasMultiIPWarning: unique > 1,
		})
	}
	return out, len(out), nil
}

func (r *stubShareLinkRepo) GetByID(ctx context.Context, id string) (repository.ClientShareLink, error) {
	l, ok := r.links[id]
	if !ok {
		return repository.ClientShareLink{}, repository.ErrNotFound
	}
	return l, nil
}

func (r *stubShareLinkRepo) GetByToken(ctx context.Context, token string) (repository.ClientShareLink, error) {
	for _, l := range r.links {
		if l.Token == token {
			return l, nil
		}
	}
	return repository.ClientShareLink{}, repository.ErrNotFound
}

func (r *stubShareLinkRepo) Update(ctx context.Context, link repository.ClientShareLink) (repository.ClientShareLink, error) {
	if _, ok := r.links[link.ID]; !ok {
		return repository.ClientShareLink{}, repository.ErrNotFound
	}
	r.links[link.ID] = link
	return link, nil
}

func (r *stubShareLinkRepo) Delete(ctx context.Context, id string) error {
	if _, ok := r.links[id]; !ok {
		return repository.ErrNotFound
	}
	delete(r.links, id)
	delete(r.rules, id)
	delete(r.logs, id)
	return nil
}

func (r *stubShareLinkRepo) GetIPRule(ctx context.Context, shareLinkID, ipAddress string) (repository.ClientShareIPRule, error) {
	for _, rule := range r.rules[shareLinkID] {
		if rule.IPAddress == ipAddress {
			return rule, nil
		}
	}
	return repository.ClientShareIPRule{}, repository.ErrNotFound
}

func (r *stubShareLinkRepo) CountIPRules(ctx context.Context, shareLinkID string) (int, error) {
	return len(r.rules[shareLinkID]), nil
}

func (r *stubShareLinkRepo) UpsertAllowedIPRule(ctx context.Context, shareLinkID, ipAddress, userAgent string) error {
	rules := r.rules[shareLinkID]
	for i, rule := range rules {
		if rule.IPAddress == ipAddress {
			rules[i].AccessCount++
			if userAgent != "" {
				ua := userAgent
				rules[i].UserAgent = &ua
			}
			r.rules[shareLinkID] = rules
			return nil
		}
	}
	var uaPtr *string
	if userAgent != "" {
		ua := userAgent
		uaPtr = &ua
	}
	r.rules[shareLinkID] = append(rules, repository.ClientShareIPRule{
		ID:          "88888888-8888-4888-8888-88888888888" + string(rune('1'+len(rules))),
		ShareLinkID: shareLinkID,
		IPAddress:   ipAddress,
		Status:      "allowed",
		AccessCount: 1,
		UserAgent:   uaPtr,
		FirstSeenAt: time.Now().UTC(),
		LastSeenAt:  time.Now().UTC(),
	})
	return nil
}

func (r *stubShareLinkRepo) ListIPRules(ctx context.Context, shareLinkID string) ([]repository.ClientShareIPRule, error) {
	return r.rules[shareLinkID], nil
}

func (r *stubShareLinkRepo) GetIPRuleByID(ctx context.Context, shareLinkID, ipRuleID string) (repository.ClientShareIPRule, error) {
	for _, rule := range r.rules[shareLinkID] {
		if rule.ID == ipRuleID {
			return rule, nil
		}
	}
	return repository.ClientShareIPRule{}, repository.ErrNotFound
}

func (r *stubShareLinkRepo) UpdateIPRule(ctx context.Context, shareLinkID, ipRuleID, status string, expiresAt *time.Time) (repository.ClientShareIPRule, error) {
	rules := r.rules[shareLinkID]
	for i, rule := range rules {
		if rule.ID == ipRuleID {
			rules[i].Status = status
			rules[i].ExpiresAt = expiresAt
			r.rules[shareLinkID] = rules
			return rules[i], nil
		}
	}
	return repository.ClientShareIPRule{}, repository.ErrNotFound
}

func (r *stubShareLinkRepo) CreateAccessLog(ctx context.Context, entry repository.ClientShareAccessLog) error {
	r.logs[entry.ShareLinkID] = append(r.logs[entry.ShareLinkID], entry)
	return nil
}

func (r *stubShareLinkRepo) ListAccessLogs(ctx context.Context, shareLinkID string, limit int) ([]repository.ClientShareAccessLog, error) {
	return r.logs[shareLinkID], nil
}

func (r *stubShareLinkRepo) CountUniqueIPs(ctx context.Context, shareLinkID string) (int, error) {
	seen := make(map[string]struct{})
	for _, entry := range r.logs[shareLinkID] {
		seen[entry.IPAddress] = struct{}{}
	}
	return len(seen), nil
}

type stubShareProjectReader struct {
	projects []repository.Project
	images   map[string][]repository.ProjectImage
}

func (r *stubShareProjectReader) ListPublishedByIDs(ctx context.Context, allowedIDs []string) ([]repository.Project, error) {
	var out []repository.Project
	for _, p := range r.projects {
		if !p.IsPublished {
			continue
		}
		if len(allowedIDs) > 0 {
			matched := false
			for _, id := range allowedIDs {
				if id == p.ID {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		out = append(out, p)
	}
	return out, nil
}

func (r *stubShareProjectReader) GetBySlug(ctx context.Context, slug string, publishedOnly bool) (repository.Project, error) {
	for _, p := range r.projects {
		if p.Slug == slug && (!publishedOnly || p.IsPublished) {
			return p, nil
		}
	}
	return repository.Project{}, repository.ErrNotFound
}

func (r *stubShareProjectReader) ListImagesByProjectIDs(ctx context.Context, projectIDs []string) (map[string][]repository.ProjectImage, error) {
	out := make(map[string][]repository.ProjectImage)
	for _, id := range projectIDs {
		out[id] = r.images[id]
	}
	return out, nil
}

func TestGenerateShareToken(t *testing.T) {
	t1, err := service.GenerateShareToken()
	if err != nil {
		t.Fatalf("GenerateShareToken() error: %v", err)
	}
	t2, err := service.GenerateShareToken()
	if err != nil {
		t.Fatalf("GenerateShareToken() error: %v", err)
	}
	if len(t1) < 43 {
		t.Errorf("token length = %d, expected >= 43 (32 random bytes base64url)", len(t1))
	}
	if t1 == t2 {
		t.Error("expected unique random tokens")
	}
}

func TestShareLinkServiceAccessControlAndMonitoring(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

	p1ID := "11111111-1111-4111-8111-111111111111"
	p2ID := "22222222-2222-4222-8222-222222222222"
	coverKey := "projects/" + p1ID + "/cover/c.webp"
	videoKey := "projects/" + p1ID + "/video/v.mp4"

	projectReader := &stubShareProjectReader{
		projects: []repository.Project{
			{
				ID:                  p1ID,
				Slug:                "wedding-bali",
				Title:               "Wedding Bali",
				CoverImageObjectKey: &coverKey,
				VideoObjectKey:      &videoKey,
				IsPublished:         true,
			},
			{
				ID:          p2ID,
				Slug:        "other-event",
				Title:       "Other Event",
				IsPublished: true,
			},
		},
		images: map[string][]repository.ProjectImage{
			p1ID: {{ID: "img-1", ProjectID: p1ID, ImageObjectKey: "projects/" + p1ID + "/gallery/g1.webp", HasWatermark: true}},
		},
	}

	store := newStubObjectStore()
	shareRepo := newStubShareLinkRepo()
	svc, err := service.NewShareLinkService(shareRepo, projectReader, store, logger)
	if err != nil {
		t.Fatalf("NewShareLinkService: %v", err)
	}
	svc.SetNowFunc(func() time.Time { return now })

	created, err := svc.Create(context.Background(), service.CreateShareLinkInput{
		ClientName:        "Andi & Maya",
		ExpiresAt:         now.Add(48 * time.Hour),
		IPPolicy:          "monitor",
		AllowedProjectIDs: []string{p1ID},
	})
	if err != nil {
		t.Fatalf("Create share link: %v", err)
	}

	// 1. First IP accesses portfolio -> receives filtered project with presigned video & gallery.
	res, err := svc.GetSharedPortfolio(context.Background(), created.Token, "203.0.113.10", "Mozilla/5.0", "/api/share/"+created.Token)
	if err != nil {
		t.Fatalf("GetSharedPortfolio first IP: %v", err)
	}
	if len(res.Projects) != 1 || res.Projects[0].ID != p1ID {
		t.Fatalf("expected only allowed project %s, got %+v", p1ID, res.Projects)
	}
	if res.Projects[0].VideoURL == nil || !strings.Contains(*res.Projects[0].VideoURL, "X-Amz-Signature") {
		t.Errorf("expected presigned VideoURL, got %v", res.Projects[0].VideoURL)
	}
	if len(res.Projects[0].Images) != 1 || !strings.Contains(res.Projects[0].Images[0].ImageURL, "X-Amz-Signature") {
		t.Errorf("expected presigned gallery image, got %+v", res.Projects[0].Images)
	}

	// Single IP -> has_multi_ip_warning is false.
	detail1, err := svc.GetDetail(context.Background(), created.ID)
	if err != nil {
		t.Fatalf("GetDetail: %v", err)
	}
	if detail1.UniqueIPCount != 1 || detail1.HasMultiIPWarning {
		t.Errorf("expected UniqueIPCount=1 HasMultiIPWarning=false, got (%d, %v)", detail1.UniqueIPCount, detail1.HasMultiIPWarning)
	}

	// 2. Second IP accesses in monitor mode -> allowed AND triggers has_multi_ip_warning = true.
	if _, err := svc.GetSharedPortfolio(context.Background(), created.Token, "198.51.100.22", "Safari", "/api/share/"+created.Token); err != nil {
		t.Fatalf("GetSharedPortfolio second IP: %v", err)
	}
	summaries, _, err := svc.List(context.Background(), 20, 0)
	if err != nil {
		t.Fatalf("List summaries: %v", err)
	}
	if len(summaries) != 1 || summaries[0].UniqueIPCount != 2 || !summaries[0].HasMultiIPWarning {
		t.Errorf("expected UniqueIPCount=2 HasMultiIPWarning=true, got %+v", summaries)
	}

	// 3. Per-IP blocking: block second IP via UpdateIPRule -> returns ErrIPBlocked.
	secondRuleID := shareRepo.rules[created.ID][1].ID
	blockedStatus := "blocked"
	if _, err := svc.UpdateIPRule(context.Background(), created.ID, secondRuleID, service.UpdateIPRuleInput{
		Status: &blockedStatus,
	}); err != nil {
		t.Fatalf("UpdateIPRule block: %v", err)
	}
	if _, err := svc.GetSharedPortfolio(context.Background(), created.Token, "198.51.100.22", "Safari", "/api/share/"+created.Token); !errors.Is(err, service.ErrIPBlocked) {
		t.Fatalf("expected ErrIPBlocked, got %v", err)
	}

	// 4. Per-IP expiry: set expires_at in the past for first IP -> returns ErrIPExpired.
	firstRuleID := shareRepo.rules[created.ID][0].ID
	past := now.Add(-1 * time.Minute)
	if _, err := svc.UpdateIPRule(context.Background(), created.ID, firstRuleID, service.UpdateIPRuleInput{
		ExpiresAt: service.OptionalTime{Set: true, Value: &past},
	}); err != nil {
		t.Fatalf("UpdateIPRule per-IP expiry: %v", err)
	}
	if _, err := svc.GetSharedPortfolio(context.Background(), created.Token, "203.0.113.10", "Mozilla/5.0", "/api/share/"+created.Token); !errors.Is(err, service.ErrIPExpired) {
		t.Fatalf("expected ErrIPExpired, got %v", err)
	}

	// Clearing per-IP expiry via null restores access for first IP.
	var clearInput service.UpdateIPRuleInput
	if err := json.Unmarshal([]byte(`{"expires_at":null}`), &clearInput); err != nil {
		t.Fatalf("unmarshal null expires_at: %v", err)
	}
	updatedRule, err := svc.UpdateIPRule(context.Background(), created.ID, firstRuleID, clearInput)
	if err != nil {
		t.Fatalf("UpdateIPRule clear expiry: %v", err)
	}
	if updatedRule.ExpiresAt != nil {
		t.Fatalf("expected cleared nil ExpiresAt, got %v", updatedRule.ExpiresAt)
	}
	if _, err := svc.GetSharedPortfolio(context.Background(), created.Token, "203.0.113.10", "Mozilla/5.0", "/api/share/"+created.Token); err != nil {
		t.Fatalf("expected restored access after clearing per-IP expiry, got %v", err)
	}

	// 5. Strict IP policy rejects new unknown IP when at least one IP is already registered.
	strictPolicy := "strict"
	if _, err := svc.Update(context.Background(), created.ID, service.UpdateShareLinkInput{
		IPPolicy: &strictPolicy,
	}); err != nil {
		t.Fatalf("Update strict policy: %v", err)
	}
	if _, err := svc.GetSharedPortfolio(context.Background(), created.Token, "192.0.2.99", "Chrome", "/api/share/"+created.Token); !errors.Is(err, service.ErrStrictIPPolicy) {
		t.Fatalf("expected ErrStrictIPPolicy, got %v", err)
	}

	// 6. Main link expiration rejects even previously allowed IP.
	svc.SetNowFunc(func() time.Time { return now.Add(72 * time.Hour) })
	if _, err := svc.GetSharedPortfolio(context.Background(), created.Token, "203.0.113.10", "Mozilla/5.0", "/api/share/"+created.Token); !errors.Is(err, service.ErrShareLinkExpired) {
		t.Fatalf("expected ErrShareLinkExpired, got %v", err)
	}

	// Verify blocked attempts were logged with reasons.
	logs := shareRepo.logs[created.ID]
	var reasons []string
	for _, entry := range logs {
		if entry.WasBlocked && entry.BlockReason != nil {
			reasons = append(reasons, *entry.BlockReason)
		}
	}
	joined := strings.Join(reasons, ",")
	for _, wantReason := range []string{"ip_blocked", "ip_expired", "strict_ip_policy", "link_expired"} {
		if !strings.Contains(joined, wantReason) {
			t.Errorf("missing block reason %q in access logs: %v", wantReason, reasons)
		}
	}
}

func TestShareLinkServiceNormalizesInvalidClientIPAndRecordsEndpoint(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

	p1ID := "11111111-1111-4111-8111-111111111111"
	projectReader := &stubShareProjectReader{
		projects: []repository.Project{{
			ID:          p1ID,
			Slug:        "wedding-bali",
			Title:       "Wedding Bali",
			IsPublished: true,
		}},
	}
	store := newStubObjectStore()
	shareRepo := newStubShareLinkRepo()
	svc, err := service.NewShareLinkService(shareRepo, projectReader, store, logger)
	if err != nil {
		t.Fatalf("NewShareLinkService: %v", err)
	}
	svc.SetNowFunc(func() time.Time { return now })

	created, err := svc.Create(context.Background(), service.CreateShareLinkInput{
		ClientName: "Client Test",
		ExpiresAt:  now.Add(24 * time.Hour),
		IPPolicy:   "monitor",
	})
	if err != nil {
		t.Fatalf("Create share link: %v", err)
	}

	reqPath := "/api/share/" + created.Token
	for _, rawIP := range []string{"", "unknown", "invalid-ip"} {
		if _, err := svc.GetSharedPortfolio(context.Background(), created.Token, rawIP, "PostmanRuntime/7.0", reqPath); err != nil {
			t.Fatalf("GetSharedPortfolio(%q) error: %v", rawIP, err)
		}
	}

	rules := shareRepo.rules[created.ID]
	if len(rules) != 1 {
		t.Fatalf("expected 1 normalized IP rule, got %d (%+v)", len(rules), rules)
	}
	if rules[0].IPAddress != "0.0.0.0" {
		t.Errorf("rule IPAddress = %q, want 0.0.0.0", rules[0].IPAddress)
	}

	logs := shareRepo.logs[created.ID]
	if len(logs) != 3 {
		t.Fatalf("expected 3 access logs, got %d", len(logs))
	}
	for i, entry := range logs {
		if entry.IPAddress != "0.0.0.0" {
			t.Errorf("log[%d].IPAddress = %q, want 0.0.0.0", i, entry.IPAddress)
		}
		if entry.EndpointAccessed != reqPath {
			t.Errorf("log[%d].EndpointAccessed = %q, want %q", i, entry.EndpointAccessed, reqPath)
		}
	}
}

func TestShareLinkServiceUpdateIPRuleByIPOrUUID(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

	projectReader := &stubShareProjectReader{
		projects: []repository.Project{{
			ID:          "11111111-1111-4111-8111-111111111111",
			Slug:        "wedding-bali",
			Title:       "Wedding Bali",
			IsPublished: true,
		}},
	}
	store := newStubObjectStore()
	shareRepo := newStubShareLinkRepo()
	svc, err := service.NewShareLinkService(shareRepo, projectReader, store, logger)
	if err != nil {
		t.Fatalf("NewShareLinkService: %v", err)
	}
	svc.SetNowFunc(func() time.Time { return now })

	created, err := svc.Create(context.Background(), service.CreateShareLinkInput{
		ClientName: "Client Test",
		ExpiresAt:  now.Add(24 * time.Hour),
		IPPolicy:   "monitor",
	})
	if err != nil {
		t.Fatalf("Create share link: %v", err)
	}

	if _, err := svc.GetSharedPortfolio(context.Background(), created.Token, "198.51.100.25", "Postman", "/api/share/"+created.Token); err != nil {
		t.Fatalf("GetSharedPortfolio: %v", err)
	}

	blocked := "blocked"
	updatedByIP, err := svc.UpdateIPRule(context.Background(), created.ID, "198.51.100.25", service.UpdateIPRuleInput{
		Status: &blocked,
	})
	if err != nil {
		t.Fatalf("UpdateIPRule by IP: %v", err)
	}
	if updatedByIP.Status != "blocked" {
		t.Errorf("status = %q, want blocked", updatedByIP.Status)
	}

	if _, err := svc.GetSharedPortfolio(context.Background(), created.Token, "198.51.100.25", "Postman", "/api/share/"+created.Token); !errors.Is(err, service.ErrIPBlocked) {
		t.Fatalf("expected ErrIPBlocked after update by IP, got %v", err)
	}

	if _, err := svc.UpdateIPRule(context.Background(), created.ID, "not-an-ip-or-uuid", service.UpdateIPRuleInput{Status: &blocked}); !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for invalid target, got %v", err)
	}
	if _, err := svc.UpdateIPRule(context.Background(), created.ID, "203.0.113.99", service.UpdateIPRuleInput{Status: &blocked}); !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for unregistered IP, got %v", err)
	}
}
