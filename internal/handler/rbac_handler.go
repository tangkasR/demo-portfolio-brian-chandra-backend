package handler

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"portfolio-brian-backend/internal/middleware"
	"portfolio-brian-backend/internal/repository"
	"portfolio-brian-backend/internal/service"
)

// RBACService defines operations needed by RBACHandler.
type RBACService interface {
	ListPermissions(ctx context.Context, limit, offset int) ([]repository.Permission, int, error)
	ListRoles(ctx context.Context, limit, offset int) ([]repository.RoleSummaryRow, int, error)
	GetRole(ctx context.Context, id string) (repository.RoleDetailRow, error)
	CreateRole(ctx context.Context, actor service.AuthContext, clientIP string, input service.CreateRoleInput) (repository.RoleDetailRow, error)
	UpdateRole(ctx context.Context, actor service.AuthContext, clientIP, id string, input service.UpdateRoleInput) (repository.RoleDetailRow, error)
	UpdateRolePermissions(ctx context.Context, actor service.AuthContext, clientIP, id string, input service.UpdateRolePermissionsInput) (repository.RoleDetailRow, error)
	DeleteRole(ctx context.Context, actor service.AuthContext, clientIP, id string) error
	ListUsers(ctx context.Context, filter service.AdminUserFilter) ([]service.AdminUserResponse, int, error)
	GetUser(ctx context.Context, id string) (service.AdminUserResponse, error)
	CreateUser(ctx context.Context, actor service.AuthContext, clientIP string, input service.CreateAdminUserInput) (service.AdminUserResponse, error)
	UpdateUser(ctx context.Context, actor service.AuthContext, clientIP, id string, input service.UpdateAdminUserInput) (service.AdminUserResponse, error)
	ResetUserPassword(ctx context.Context, actor service.AuthContext, clientIP, id string, input service.ResetAdminPasswordInput) error
	DeleteUser(ctx context.Context, actor service.AuthContext, clientIP, id string) error
}

// RBACHandler handles admin permissions, roles, and admin user management endpoints.
type RBACHandler struct {
	svc    RBACService
	logger *slog.Logger
}

// NewRBACHandler constructs an RBACHandler.
func NewRBACHandler(svc RBACService, logger *slog.Logger) *RBACHandler {
	return &RBACHandler{svc: svc, logger: logger}
}

// ListPermissions handles GET /api/admin/permissions.
func (h *RBACHandler) ListPermissions(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	limit, offset := parsePagination(r)
	items, total, err := h.svc.ListPermissions(r.Context(), limit, offset)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}
	writeListJSON(w, items, limit, offset, total)
}

// ListRoles handles GET /api/admin/roles.
func (h *RBACHandler) ListRoles(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	limit, offset := parsePagination(r)
	items, total, err := h.svc.ListRoles(r.Context(), limit, offset)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}
	writeListJSON(w, items, limit, offset, total)
}

// GetRole handles GET /api/admin/roles/{id}.
func (h *RBACHandler) GetRole(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	role, err := h.svc.GetRole(r.Context(), r.PathValue("id"))
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}
	writeDataJSON(w, http.StatusOK, role)
}

// CreateRole handles POST /api/admin/roles.
func (h *RBACHandler) CreateRole(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireActor(w, r)
	if !ok {
		return
	}

	var input service.CreateRoleInput
	if !decodeStrictJSON(w, r, maxJSONBodyBytes, &input) {
		return
	}

	created, err := h.svc.CreateRole(r.Context(), actor, middleware.ExtractClientIP(r), input)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}
	writeDataJSON(w, http.StatusCreated, created)
}

// UpdateRole handles PUT /api/admin/roles/{id}.
func (h *RBACHandler) UpdateRole(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireActor(w, r)
	if !ok {
		return
	}

	var input service.UpdateRoleInput
	if !decodeStrictJSON(w, r, maxJSONBodyBytes, &input) {
		return
	}

	updated, err := h.svc.UpdateRole(r.Context(), actor, middleware.ExtractClientIP(r), r.PathValue("id"), input)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}
	writeDataJSON(w, http.StatusOK, updated)
}

// UpdateRolePermissions handles PUT /api/admin/roles/{id}/permissions.
func (h *RBACHandler) UpdateRolePermissions(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireActor(w, r)
	if !ok {
		return
	}

	var input service.UpdateRolePermissionsInput
	if !decodeStrictJSON(w, r, maxJSONBodyBytes, &input) {
		return
	}

	updated, err := h.svc.UpdateRolePermissions(r.Context(), actor, middleware.ExtractClientIP(r), r.PathValue("id"), input)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}
	writeDataJSON(w, http.StatusOK, updated)
}

// DeleteRole handles DELETE /api/admin/roles/{id}.
func (h *RBACHandler) DeleteRole(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireActor(w, r)
	if !ok {
		return
	}

	if err := h.svc.DeleteRole(r.Context(), actor, middleware.ExtractClientIP(r), r.PathValue("id")); err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListUsers handles GET /api/admin/users with paged search and is_active filter.
func (h *RBACHandler) ListUsers(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	var isActivePtr *bool
	if raw := strings.TrimSpace(r.URL.Query().Get("is_active")); raw != "" {
		b, err := strconv.ParseBool(raw)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "is_active must be a boolean")
			return
		}
		isActivePtr = &b
	}

	limit, offset, page := parsePagePagination(r)
	items, total, err := h.svc.ListUsers(r.Context(), service.AdminUserFilter{
		Search:   r.URL.Query().Get("search"),
		IsActive: isActivePtr,
		Limit:    limit,
		Offset:   offset,
	})
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}
	writePagedListJSON(w, items, page, limit, offset, total)
}

// GetUser handles GET /api/admin/users/{id}.
func (h *RBACHandler) GetUser(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	user, err := h.svc.GetUser(r.Context(), r.PathValue("id"))
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}
	writeDataJSON(w, http.StatusOK, user)
}

// CreateUser handles POST /api/admin/users.
func (h *RBACHandler) CreateUser(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireActor(w, r)
	if !ok {
		return
	}

	var input service.CreateAdminUserInput
	if !decodeStrictJSON(w, r, maxJSONBodyBytes, &input) {
		return
	}

	created, err := h.svc.CreateUser(r.Context(), actor, middleware.ExtractClientIP(r), input)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}
	writeDataJSON(w, http.StatusCreated, created)
}

// UpdateUser handles PUT /api/admin/users/{id}.
func (h *RBACHandler) UpdateUser(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireActor(w, r)
	if !ok {
		return
	}

	var input service.UpdateAdminUserInput
	if !decodeStrictJSON(w, r, maxJSONBodyBytes, &input) {
		return
	}

	updated, err := h.svc.UpdateUser(r.Context(), actor, middleware.ExtractClientIP(r), r.PathValue("id"), input)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}
	writeDataJSON(w, http.StatusOK, updated)
}

// ResetUserPassword handles PATCH /api/admin/users/{id}/password.
func (h *RBACHandler) ResetUserPassword(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireActor(w, r)
	if !ok {
		return
	}

	var input service.ResetAdminPasswordInput
	if !decodeStrictJSON(w, r, maxJSONBodyBytes, &input) {
		return
	}

	if err := h.svc.ResetUserPassword(r.Context(), actor, middleware.ExtractClientIP(r), r.PathValue("id"), input); err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}
	writeDataJSON(w, http.StatusOK, map[string]bool{"password_reset": true})
}

// DeleteUser handles DELETE /api/admin/users/{id}.
func (h *RBACHandler) DeleteUser(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireActor(w, r)
	if !ok {
		return
	}

	if err := h.svc.DeleteUser(r.Context(), actor, middleware.ExtractClientIP(r), r.PathValue("id")); err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *RBACHandler) requireActor(w http.ResponseWriter, r *http.Request) (service.AuthContext, bool) {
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
