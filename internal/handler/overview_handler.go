package handler

import (
	"context"
	"log/slog"
	"net/http"

	"portfolio-brian-backend/internal/middleware"
	"portfolio-brian-backend/internal/repository"
	"portfolio-brian-backend/internal/service"
)

// OverviewService defines operations needed by OverviewHandler.
type OverviewService interface {
	GetOverview(ctx context.Context, authCtx service.AuthContext) (repository.OverviewCounts, error)
}

// OverviewHandler serves GET /api/admin/overview.
type OverviewHandler struct {
	svc    OverviewService
	logger *slog.Logger
}

// NewOverviewHandler constructs an OverviewHandler.
func NewOverviewHandler(svc OverviewService, logger *slog.Logger) *OverviewHandler {
	return &OverviewHandler{svc: svc, logger: logger}
}

// GetOverview handles GET /api/admin/overview returning RBAC-scoped module counts.
func (h *OverviewHandler) GetOverview(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	authCtx, ok := middleware.AuthContextFromContext(r.Context())
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "session is invalid or has been revoked")
		return
	}

	overview, err := h.svc.GetOverview(r.Context(), authCtx)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	writeDataJSON(w, http.StatusOK, overview)
}
