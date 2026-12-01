package handler_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"portfolio-brian-backend/internal/handler"
	"portfolio-brian-backend/internal/repository"
	"portfolio-brian-backend/internal/service"
)

type stubShareLinkSvc struct {
	portfolioResp service.SharedPortfolioResponse
	projectResp   service.ProjectDetailResponse
	createResp    repository.ClientShareLink
	listResp      []repository.ClientShareLinkSummary
	detailResp    service.ShareLinkDetailResponse
	ipRuleResp    repository.ClientShareIPRule
	err           error

	lastClientIP    string
	lastIPRuleInput service.UpdateIPRuleInput
}

func (s *stubShareLinkSvc) GetSharedPortfolio(ctx context.Context, token, clientIP, userAgent, requestPath string) (service.SharedPortfolioResponse, error) {
	s.lastClientIP = clientIP
	return s.portfolioResp, s.err
}

func (s *stubShareLinkSvc) GetSharedProjectBySlug(ctx context.Context, token, slug, clientIP, userAgent, requestPath string) (service.ProjectDetailResponse, error) {
	s.lastClientIP = clientIP
	return s.projectResp, s.err
}

func (s *stubShareLinkSvc) Create(ctx context.Context, input service.CreateShareLinkInput) (repository.ClientShareLink, error) {
	return s.createResp, s.err
}

func (s *stubShareLinkSvc) List(ctx context.Context, limit, offset int) ([]repository.ClientShareLinkSummary, int, error) {
	return s.listResp, len(s.listResp), s.err
}

func (s *stubShareLinkSvc) GetDetail(ctx context.Context, id string) (service.ShareLinkDetailResponse, error) {
	return s.detailResp, s.err
}

func (s *stubShareLinkSvc) Update(ctx context.Context, id string, input service.UpdateShareLinkInput) (repository.ClientShareLink, error) {
	return s.createResp, s.err
}

func (s *stubShareLinkSvc) Delete(ctx context.Context, id string) error {
	return s.err
}

func (s *stubShareLinkSvc) UpdateIPRule(ctx context.Context, shareLinkID, ipRuleID string, input service.UpdateIPRuleInput) (repository.ClientShareIPRule, error) {
	s.lastIPRuleInput = input
	return s.ipRuleResp, s.err
}

func TestShareLinkHandlerPublicAndBlockedStatus(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))

	t.Run("extracts Vercel client IP header and returns shared portfolio", func(t *testing.T) {
		videoURL := "https://signed.example/video.mp4"
		svc := &stubShareLinkSvc{
			portfolioResp: service.SharedPortfolioResponse{
				ClientName: "Andi & Maya",
				ExpiresAt:  time.Now().UTC().Add(24 * time.Hour),
				Projects: []service.ProjectDetailResponse{{
					ProjectSummaryResponse: service.ProjectSummaryResponse{
						ID:       "p1",
						Slug:     "wedding-bali",
						Title:    "Wedding Bali",
						VideoURL: &videoURL,
					},
					Images: []service.ProjectImageResponse{{ID: "i1", ImageURL: "https://signed.example/g1.webp"}},
				}},
			},
		}

		h := handler.NewShareLinkHandler(svc, logger)
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/share/{token}", h.GetSharedPortfolio)

		req := httptest.NewRequest(http.MethodGet, "/api/share/secret-token", nil)
		req.Header.Set("X-Forwarded-For", "203.0.113.88, 10.0.0.1")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if svc.lastClientIP != "203.0.113.88" {
			t.Errorf("lastClientIP = %q, want 203.0.113.88", svc.lastClientIP)
		}
		if !strings.Contains(rec.Body.String(), `"video_url"`) || !strings.Contains(rec.Body.String(), `"images"`) {
			t.Errorf("expected video_url and images in share response: %s", rec.Body.String())
		}
	})

	for _, tc := range []struct {
		name string
		err  error
	}{
		{name: "expired link", err: service.ErrShareLinkExpired},
		{name: "blocked IP", err: service.ErrIPBlocked},
		{name: "expired IP", err: service.ErrIPExpired},
		{name: "strict IP policy", err: service.ErrStrictIPPolicy},
	} {
		t.Run("maps "+tc.name+" to 403", func(t *testing.T) {
			h := handler.NewShareLinkHandler(&stubShareLinkSvc{err: tc.err}, logger)
			mux := http.NewServeMux()
			mux.HandleFunc("GET /api/share/{token}", h.GetSharedPortfolio)

			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/share/secret-token", nil))
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403", rec.Code)
			}
		})
	}
}

func TestShareLinkHandlerAdminEndpoints(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	svc := &stubShareLinkSvc{
		createResp: repository.ClientShareLink{
			ID:         "11111111-1111-4111-8111-111111111111",
			Token:      "tok123",
			ClientName: "Brian Client",
			IPPolicy:   "monitor",
		},
		listResp: []repository.ClientShareLinkSummary{{
			ClientShareLink:   repository.ClientShareLink{ID: "11111111-1111-4111-8111-111111111111", ClientName: "Brian Client"},
			UniqueIPCount:     2,
			HasMultiIPWarning: true,
		}},
		ipRuleResp: repository.ClientShareIPRule{
			ID:     "22222222-2222-4222-8222-222222222222",
			Status: "allowed",
		},
	}

	h := handler.NewShareLinkHandler(svc, logger)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/admin/share-links", h.CreateAdmin)
	mux.HandleFunc("GET /api/admin/share-links", h.ListAdmin)
	mux.HandleFunc("PATCH /api/admin/share-links/{id}/ips/{ipId}", h.UpdateIPRuleAdmin)
	mux.HandleFunc("DELETE /api/admin/share-links/{id}", h.DeleteAdmin)

	// Create
	recCreate := httptest.NewRecorder()
	mux.ServeHTTP(recCreate, httptest.NewRequest(http.MethodPost, "/api/admin/share-links",
		strings.NewReader(`{"client_name":"Brian Client","expires_at":"2026-12-31T00:00:00Z","ip_policy":"monitor"}`)))
	if recCreate.Code != http.StatusCreated {
		t.Fatalf("CreateAdmin status = %d, want 201", recCreate.Code)
	}

	// List includes has_multi_ip_warning
	recList := httptest.NewRecorder()
	mux.ServeHTTP(recList, httptest.NewRequest(http.MethodGet, "/api/admin/share-links", nil))
	if recList.Code != http.StatusOK {
		t.Fatalf("ListAdmin status = %d, want 200", recList.Code)
	}
	var listBody struct {
		Data []repository.ClientShareLinkSummary `json:"data"`
	}
	if err := json.Unmarshal(recList.Body.Bytes(), &listBody); err != nil {
		t.Fatalf("unmarshal list: %v", err)
	}
	if len(listBody.Data) != 1 || !listBody.Data[0].HasMultiIPWarning {
		t.Errorf("expected HasMultiIPWarning=true in list: %+v", listBody.Data)
	}

	// PATCH ip rule clearing expires_at with null
	recIP := httptest.NewRecorder()
	mux.ServeHTTP(recIP, httptest.NewRequest(http.MethodPatch, "/api/admin/share-links/11111111-1111-4111-8111-111111111111/ips/22222222-2222-4222-8222-222222222222",
		strings.NewReader(`{"status":"allowed","expires_at":null}`)))
	if recIP.Code != http.StatusOK {
		t.Fatalf("UpdateIPRuleAdmin status = %d, want 200", recIP.Code)
	}
	if !svc.lastIPRuleInput.ExpiresAt.Set || svc.lastIPRuleInput.ExpiresAt.Value != nil {
		t.Errorf("expected ExpiresAt Set=true Value=nil, got %+v", svc.lastIPRuleInput.ExpiresAt)
	}

	// DELETE share link
	recDel := httptest.NewRecorder()
	mux.ServeHTTP(recDel, httptest.NewRequest(http.MethodDelete, "/api/admin/share-links/11111111-1111-4111-8111-111111111111", nil))
	if recDel.Code != http.StatusNoContent {
		t.Fatalf("DeleteAdmin status = %d, want 204", recDel.Code)
	}
}
