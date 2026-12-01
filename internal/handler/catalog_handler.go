package handler

import (
	"context"
	"log/slog"
	"net/http"

	"portfolio-brian-backend/internal/repository"
	"portfolio-brian-backend/internal/service"
)

// PhotographyService defines operations needed by PhotographyServiceHandler.
type PhotographyService interface {
	List(ctx context.Context, activeOnly bool, limit, offset int) ([]repository.PhotographyService, int, error)
	Create(ctx context.Context, input service.PhotographyServiceInput) (repository.PhotographyService, error)
	Update(ctx context.Context, id string, input service.PhotographyServiceInput) (repository.PhotographyService, error)
	Delete(ctx context.Context, id string) error
}

// PhotographyServiceHandler handles public and CMS /services endpoints.
type PhotographyServiceHandler struct {
	svc    PhotographyService
	logger *slog.Logger
}

// NewPhotographyServiceHandler constructs a PhotographyServiceHandler.
func NewPhotographyServiceHandler(svc PhotographyService, logger *slog.Logger) *PhotographyServiceHandler {
	return &PhotographyServiceHandler{svc: svc, logger: logger}
}

// ListPublic handles GET /api/public/services.
func (h *PhotographyServiceHandler) ListPublic(w http.ResponseWriter, r *http.Request) {
	h.list(w, r, true)
}

// ListAdmin handles GET /api/admin/services.
func (h *PhotographyServiceHandler) ListAdmin(w http.ResponseWriter, r *http.Request) {
	h.list(w, r, false)
}

func (h *PhotographyServiceHandler) list(w http.ResponseWriter, r *http.Request, activeOnly bool) {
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

// CreateAdmin handles POST /api/admin/services.
func (h *PhotographyServiceHandler) CreateAdmin(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	var input service.PhotographyServiceInput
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

// UpdateAdmin handles PUT /api/admin/services/{id}.
func (h *PhotographyServiceHandler) UpdateAdmin(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	var input service.PhotographyServiceInput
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

// DeleteAdmin handles DELETE /api/admin/services/{id}.
func (h *PhotographyServiceHandler) DeleteAdmin(w http.ResponseWriter, r *http.Request) {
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

// WorkflowService defines operations needed by WorkflowHandler.
type WorkflowService interface {
	List(ctx context.Context, limit, offset int) ([]repository.WorkflowStep, int, error)
	Create(ctx context.Context, input service.WorkflowStepInput) (repository.WorkflowStep, error)
	Update(ctx context.Context, id string, input service.WorkflowStepInput) (repository.WorkflowStep, error)
	Delete(ctx context.Context, id string) error
}

// WorkflowHandler handles public and CMS /workflows endpoints.
type WorkflowHandler struct {
	svc    WorkflowService
	logger *slog.Logger
}

// NewWorkflowHandler constructs a WorkflowHandler.
func NewWorkflowHandler(svc WorkflowService, logger *slog.Logger) *WorkflowHandler {
	return &WorkflowHandler{svc: svc, logger: logger}
}

// List handles GET /api/public/workflows and GET /api/admin/workflows.
func (h *WorkflowHandler) List(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	limit, offset := parsePagination(r)
	items, total, err := h.svc.List(r.Context(), limit, offset)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	writeListJSON(w, items, limit, offset, total)
}

// CreateAdmin handles POST /api/admin/workflows.
func (h *WorkflowHandler) CreateAdmin(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	var input service.WorkflowStepInput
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

// UpdateAdmin handles PUT /api/admin/workflows/{id}.
func (h *WorkflowHandler) UpdateAdmin(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	var input service.WorkflowStepInput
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

// DeleteAdmin handles DELETE /api/admin/workflows/{id}.
func (h *WorkflowHandler) DeleteAdmin(w http.ResponseWriter, r *http.Request) {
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
