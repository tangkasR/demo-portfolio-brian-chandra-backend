package handler

import (
	"context"
	"log/slog"
	"net/http"

	"portfolio-brian-backend/internal/middleware"
	"portfolio-brian-backend/internal/repository"
	"portfolio-brian-backend/internal/service"
)

// ShareLinkService defines operations needed by ShareLinkHandler.
type ShareLinkService interface {
	GetSharedPortfolio(ctx context.Context, token, clientIP, userAgent, requestPath string) (service.SharedPortfolioResponse, error)
	GetSharedProjectBySlug(ctx context.Context, token, slug, clientIP, userAgent, requestPath string) (service.ProjectDetailResponse, error)
	Create(ctx context.Context, input service.CreateShareLinkInput) (repository.ClientShareLink, error)
	List(ctx context.Context, limit, offset int) ([]repository.ClientShareLinkSummary, int, error)
	GetDetail(ctx context.Context, id string) (service.ShareLinkDetailResponse, error)
	Update(ctx context.Context, id string, input service.UpdateShareLinkInput) (repository.ClientShareLink, error)
	Delete(ctx context.Context, id string) error
	UpdateIPRule(ctx context.Context, shareLinkID, ipRuleID string, input service.UpdateIPRuleInput) (repository.ClientShareIPRule, error)
}

// ShareLinkHandler handles private client share endpoints and admin share-link management endpoints.
type ShareLinkHandler struct {
	svc    ShareLinkService
	logger *slog.Logger
}

// NewShareLinkHandler constructs a ShareLinkHandler.
func NewShareLinkHandler(svc ShareLinkService, logger *slog.Logger) *ShareLinkHandler {
	return &ShareLinkHandler{svc: svc, logger: logger}
}

// GetSharedPortfolio handles GET /api/share/{token}.
func (h *ShareLinkHandler) GetSharedPortfolio(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	clientIP := middleware.ExtractClientIP(r)
	resp, err := h.svc.GetSharedPortfolio(r.Context(), r.PathValue("token"), clientIP, r.UserAgent(), r.URL.Path)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	writeDataJSON(w, http.StatusOK, resp)
}

// GetSharedProjectBySlug handles GET /api/share/{token}/projects/{slug}.
func (h *ShareLinkHandler) GetSharedProjectBySlug(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	clientIP := middleware.ExtractClientIP(r)
	resp, err := h.svc.GetSharedProjectBySlug(r.Context(), r.PathValue("token"), r.PathValue("slug"), clientIP, r.UserAgent(), r.URL.Path)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	writeDataJSON(w, http.StatusOK, resp)
}

// CreateAdmin handles POST /api/admin/share-links.
func (h *ShareLinkHandler) CreateAdmin(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	var input service.CreateShareLinkInput
	if !decodeStrictJSON(w, r, maxJSONBodyBytes, &input) {
		return
	}

	created, err := h.svc.Create(r.Context(), input)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	writeDataJSON(w, http.StatusCreated, created)
}

// ListAdmin handles GET /api/admin/share-links.
func (h *ShareLinkHandler) ListAdmin(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	limit, offset, page := parsePagePagination(r)
	items, total, err := h.svc.List(r.Context(), limit, offset)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	writePagedListJSON(w, items, page, limit, offset, total)
}

// GetDetailAdmin handles GET /api/admin/share-links/{id}.
func (h *ShareLinkHandler) GetDetailAdmin(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	detail, err := h.svc.GetDetail(r.Context(), r.PathValue("id"))
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	writeDataJSON(w, http.StatusOK, detail)
}

// UpdateAdmin handles PATCH /api/admin/share-links/{id}.
func (h *ShareLinkHandler) UpdateAdmin(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	var input service.UpdateShareLinkInput
	if !decodeStrictJSON(w, r, maxJSONBodyBytes, &input) {
		return
	}

	updated, err := h.svc.Update(r.Context(), r.PathValue("id"), input)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	writeDataJSON(w, http.StatusOK, updated)
}

// DeleteAdmin handles DELETE /api/admin/share-links/{id}.
func (h *ShareLinkHandler) DeleteAdmin(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	if err := h.svc.Delete(r.Context(), r.PathValue("id")); err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// UpdateIPRuleAdmin handles PATCH /api/admin/share-links/{id}/ips/{ipId}.
func (h *ShareLinkHandler) UpdateIPRuleAdmin(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	var input service.UpdateIPRuleInput
	if !decodeStrictJSON(w, r, maxJSONBodyBytes, &input) {
		return
	}

	updated, err := h.svc.UpdateIPRule(r.Context(), r.PathValue("id"), r.PathValue("ipId"), input)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	writeDataJSON(w, http.StatusOK, updated)
}
