package handler

import (
	"context"
	"log/slog"
	"net/http"

	"portfolio-brian-backend/internal/middleware"
	"portfolio-brian-backend/internal/service"
)

// MenuService defines operations needed by MenuHandler.
type MenuService interface {
	GetNavigation(ctx context.Context, authCtx service.AuthContext) ([]service.AdminNavigationNode, error)
	ListMenus(ctx context.Context) ([]service.AdminMenuConfigNode, int, error)
	GetMenu(ctx context.Context, id string) (service.AdminMenuConfigNode, error)
	CreateMenu(ctx context.Context, actor service.AuthContext, clientIP string, input service.CreateAdminMenuInput) (service.AdminMenuConfigNode, error)
	UpdateMenu(ctx context.Context, actor service.AuthContext, clientIP, id string, input service.UpdateAdminMenuInput) (service.AdminMenuConfigNode, error)
	ReorderMenus(ctx context.Context, actor service.AuthContext, clientIP string, inputs []service.ReorderMenuItemInput) error
	DeleteMenu(ctx context.Context, actor service.AuthContext, clientIP, id string) error
	ResetDefaults(ctx context.Context, actor service.AuthContext, clientIP string) ([]service.AdminMenuConfigNode, error)
}

// MenuHandler handles sidebar navigation resolution and admin menu configuration endpoints.
type MenuHandler struct {
	svc    MenuService
	logger *slog.Logger
}

type reorderMenusRequest struct {
	Items []service.ReorderMenuItemInput `json:"items"`
}

// NewMenuHandler constructs a MenuHandler.
func NewMenuHandler(svc MenuService, logger *slog.Logger) *MenuHandler {
	return &MenuHandler{svc: svc, logger: logger}
}

// GetNavigation handles GET /api/admin/navigation returning the filtered sidebar menu tree for the current user.
func (h *MenuHandler) GetNavigation(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireActor(w, r)
	if !ok {
		return
	}

	items, err := h.svc.GetNavigation(r.Context(), actor)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}
	if items == nil {
		items = make([]service.AdminNavigationNode, 0)
	}
	writeDataJSON(w, http.StatusOK, service.AdminNavigationResponse{Items: items})
}

// ListMenus handles GET /api/admin/menus returning the full 2-level menu configuration tree.
func (h *MenuHandler) ListMenus(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	nodes, total, err := h.svc.ListMenus(r.Context())
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}
	writeListJSON(w, nodes, total, 0, total)
}

// GetMenu handles GET /api/admin/menus/{id}.
func (h *MenuHandler) GetMenu(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	node, err := h.svc.GetMenu(r.Context(), r.PathValue("id"))
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}
	writeDataJSON(w, http.StatusOK, node)
}

// CreateMenu handles POST /api/admin/menus.
func (h *MenuHandler) CreateMenu(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireActor(w, r)
	if !ok {
		return
	}

	var input service.CreateAdminMenuInput
	if !decodeStrictJSON(w, r, maxJSONBodyBytes, &input) {
		return
	}

	created, err := h.svc.CreateMenu(r.Context(), actor, middleware.ExtractClientIP(r), input)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}
	writeDataJSON(w, http.StatusCreated, created)
}

// UpdateMenu handles PUT /api/admin/menus/{id}.
func (h *MenuHandler) UpdateMenu(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireActor(w, r)
	if !ok {
		return
	}

	var input service.UpdateAdminMenuInput
	if !decodeStrictJSON(w, r, maxJSONBodyBytes, &input) {
		return
	}

	updated, err := h.svc.UpdateMenu(r.Context(), actor, middleware.ExtractClientIP(r), r.PathValue("id"), input)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}
	writeDataJSON(w, http.StatusOK, updated)
}

// ReorderMenus handles PATCH /api/admin/menus/reorder.
func (h *MenuHandler) ReorderMenus(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireActor(w, r)
	if !ok {
		return
	}

	var req reorderMenusRequest
	if !decodeStrictJSON(w, r, maxJSONBodyBytes, &req) {
		return
	}

	if err := h.svc.ReorderMenus(r.Context(), actor, middleware.ExtractClientIP(r), req.Items); err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}
	writeDataJSON(w, http.StatusOK, map[string]bool{"reordered": true})
}

// DeleteMenu handles DELETE /api/admin/menus/{id}.
func (h *MenuHandler) DeleteMenu(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireActor(w, r)
	if !ok {
		return
	}

	if err := h.svc.DeleteMenu(r.Context(), actor, middleware.ExtractClientIP(r), r.PathValue("id")); err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ResetDefaults handles POST /api/admin/menus/reset-defaults.
func (h *MenuHandler) ResetDefaults(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireActor(w, r)
	if !ok {
		return
	}

	nodes, err := h.svc.ResetDefaults(r.Context(), actor, middleware.ExtractClientIP(r))
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}
	writeDataJSON(w, http.StatusOK, nodes)
}

func (h *MenuHandler) requireActor(w http.ResponseWriter, r *http.Request) (service.AuthContext, bool) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return service.AuthContext{}, false
	}
	actor, ok := middleware.AuthContextFromContext(r.Context())
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "session is invalid or has been revoked")
		return service.AuthContext{}, false
	}
	return actor, true
}
