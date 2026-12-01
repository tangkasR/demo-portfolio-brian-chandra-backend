package handler

import (
	"context"
	"log/slog"
	"net/http"

	"portfolio-brian-backend/internal/repository"
	"portfolio-brian-backend/internal/service"
)

// AdvantageService defines operations needed by AdvantageHandler.
type AdvantageService interface {
	List(ctx context.Context, activeOnly bool, limit, offset int) ([]repository.Advantage, int, error)
	Create(ctx context.Context, input service.AdvantageInput) (repository.Advantage, error)
	Update(ctx context.Context, id string, input service.AdvantageInput) (repository.Advantage, error)
	Delete(ctx context.Context, id string) error
	Reorder(ctx context.Context, items []service.AdvantageReorderInput) error
}

// AdvantageHandler handles public and CMS advantages endpoints.
type AdvantageHandler struct {
	svc    AdvantageService
	logger *slog.Logger
}

type reorderAdvantagesRequest struct {
	Items []service.AdvantageReorderInput `json:"items"`
}

// NewAdvantageHandler constructs an AdvantageHandler.
func NewAdvantageHandler(svc AdvantageService, logger *slog.Logger) *AdvantageHandler {
	return &AdvantageHandler{svc: svc, logger: logger}
}

// ListPublic handles GET /api/public/advantages returning only active rows ordered by sort_order.
func (h *AdvantageHandler) ListPublic(w http.ResponseWriter, r *http.Request) {
	h.list(w, r, true)
}

// ListAdmin handles GET /api/admin/advantages returning all rows ordered by sort_order.
func (h *AdvantageHandler) ListAdmin(w http.ResponseWriter, r *http.Request) {
	h.list(w, r, false)
}

func (h *AdvantageHandler) list(w http.ResponseWriter, r *http.Request, activeOnly bool) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	limit, offset := parsePagination(r)
	items, total, err := h.svc.List(r.Context(), activeOnly, limit, offset)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	writeListJSON(w, items, limit, offset, total)
}

// CreateAdmin handles POST /api/admin/advantages.
func (h *AdvantageHandler) CreateAdmin(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	var input service.AdvantageInput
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

// UpdateAdmin handles PUT /api/admin/advantages/{id}.
func (h *AdvantageHandler) UpdateAdmin(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	var input service.AdvantageInput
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

// DeleteAdmin handles DELETE /api/admin/advantages/{id}.
func (h *AdvantageHandler) DeleteAdmin(w http.ResponseWriter, r *http.Request) {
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

// ReorderAdmin handles PATCH /api/admin/advantages/reorder.
func (h *AdvantageHandler) ReorderAdmin(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	var req reorderAdvantagesRequest
	if !decodeStrictJSON(w, r, maxJSONBodyBytes, &req) {
		return
	}

	if err := h.svc.Reorder(r.Context(), req.Items); err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	writeDataJSON(w, http.StatusOK, map[string]bool{"reordered": true})
}
