package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"portfolio-brian-backend/internal/middleware"
	"portfolio-brian-backend/internal/service"
)

const (
	maxLoginBodyBytes  = 4 << 10 // 4 KiB
	maxUsernameLength  = 80
	maxPasswordReqSize = 1024
)

// AuthService defines authentication operations required by AuthHandler.
type AuthService interface {
	Login(ctx context.Context, username, password string) (service.LoginResult, error)
	GetProfile(ctx context.Context, adminID string) (service.AdminProfile, []service.AdminRoleSummary, []string, error)
	Logout(ctx context.Context, adminID string) error
}

// NavigationProvider resolves the caller's visible sidebar menu tree.
type NavigationProvider interface {
	GetNavigation(ctx context.Context, authCtx service.AuthContext) ([]service.AdminNavigationNode, error)
}

// AuthHandler handles CMS admin authentication endpoints.
type AuthHandler struct {
	authService AuthService
	navProvider NavigationProvider
	logger      *slog.Logger
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// NewAuthHandler constructs an AuthHandler.
func NewAuthHandler(authService AuthService, navProvider NavigationProvider, logger *slog.Logger) *AuthHandler {
	return &AuthHandler{
		authService: authService,
		navProvider: navProvider,
		logger:      logger,
	}
}

// Login handles POST /api/auth/login and returns a signed JWT, roles, and permissions on valid credentials.
func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	if h.authService == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	var req loginRequest
	if !decodeStrictJSON(w, r, maxLoginBodyBytes, &req) {
		return
	}

	username := strings.TrimSpace(req.Username)
	if username == "" || len(username) > maxUsernameLength || req.Password == "" || len(req.Password) > maxPasswordReqSize {
		writeJSONError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	res, err := h.authService.Login(r.Context(), username, req.Password)
	if err != nil {
		if errors.Is(err, service.ErrInvalidCredentials) {
			writeJSONError(w, http.StatusUnauthorized, "invalid username or password")
			return
		}
		if errors.Is(err, service.ErrAccountDisabled) {
			writeJSONError(w, http.StatusUnauthorized, "account is disabled")
			return
		}
		if h.logger != nil {
			h.logger.ErrorContext(r.Context(), "admin login failed", "error", err)
		}
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	writeJSON(w, http.StatusOK, res)
}

// Logout handles POST /api/auth/logout and revokes all existing tokens for the current admin by bumping token_version.
func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	if h.authService == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	adminID, ok := middleware.AdminIDFromContext(r.Context())
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "session is invalid or has been revoked")
		return
	}

	if err := h.authService.Logout(r.Context(), adminID); err != nil {
		if errors.Is(err, service.ErrSessionInvalid) {
			writeJSONError(w, http.StatusUnauthorized, "session is invalid or has been revoked")
			return
		}
		if h.logger != nil {
			h.logger.ErrorContext(r.Context(), "admin logout failed", "error", err)
		}
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	writeDataJSON(w, http.StatusOK, map[string]bool{"logged_out": true})
}

// Me handles GET /api/admin/me and returns the authenticated admin profile, roles, permissions, and visible menus.
func (h *AuthHandler) Me(w http.ResponseWriter, r *http.Request) {
	if h.authService == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	adminID, ok := middleware.AdminIDFromContext(r.Context())
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "session is invalid or has been revoked")
		return
	}

	profile, roles, perms, err := h.authService.GetProfile(r.Context(), adminID)
	if err != nil {
		if errors.Is(err, service.ErrAdminNotFound) || errors.Is(err, service.ErrSessionInvalid) {
			writeJSONError(w, http.StatusUnauthorized, "session is invalid or has been revoked")
			return
		}
		if h.logger != nil {
			h.logger.ErrorContext(r.Context(), "fetch authenticated admin profile failed", "error", err)
		}
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	if roles == nil {
		roles = make([]service.AdminRoleSummary, 0)
	}
	if perms == nil {
		perms = make([]string, 0)
	}

	menus := make([]service.AdminNavigationNode, 0)
	if h.navProvider != nil {
		authCtx, hasCtx := middleware.AuthContextFromContext(r.Context())
		if !hasCtx {
			authCtx = authContextFromProfile(profile, roles, perms)
		}
		resolvedMenus, err := h.navProvider.GetNavigation(r.Context(), authCtx)
		if err != nil {
			if h.logger != nil {
				h.logger.ErrorContext(r.Context(), "resolve admin navigation on /me failed", "error", err)
			}
			writeJSONError(w, http.StatusInternalServerError, "internal server error")
			return
		}
		if resolvedMenus != nil {
			menus = resolvedMenus
		}
	}

	writeJSON(w, http.StatusOK, struct {
		Admin       service.AdminProfile          `json:"admin"`
		Roles       []service.AdminRoleSummary    `json:"roles"`
		Permissions []string                      `json:"permissions"`
		Menus       []service.AdminNavigationNode `json:"menus"`
	}{
		Admin:       profile,
		Roles:       roles,
		Permissions: perms,
		Menus:       menus,
	})
}

func authContextFromProfile(profile service.AdminProfile, roles []service.AdminRoleSummary, perms []string) service.AuthContext {
	roleIDs := make([]string, 0, len(roles))
	roleCodes := make([]string, 0, len(roles))
	for _, r := range roles {
		roleIDs = append(roleIDs, r.ID)
		roleCodes = append(roleCodes, r.Code)
	}
	permSet := make(map[string]struct{}, len(perms))
	for _, p := range perms {
		permSet[p] = struct{}{}
	}
	return service.AuthContext{
		UserID:        profile.ID,
		Username:      profile.Username,
		FullName:      profile.FullName,
		IsSuperAdmin:  profile.IsSuperAdmin,
		RoleIDs:       roleIDs,
		RoleCodes:     roleCodes,
		Roles:         roles,
		PermissionSet: permSet,
		Permissions:   perms,
	}
}
