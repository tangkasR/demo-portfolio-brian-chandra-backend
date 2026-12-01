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
	GetProfile(ctx context.Context, adminID string) (service.AdminProfile, error)
}

// AuthHandler handles CMS admin authentication endpoints.
type AuthHandler struct {
	authService AuthService
	logger      *slog.Logger
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// NewAuthHandler constructs an AuthHandler.
func NewAuthHandler(authService AuthService, logger *slog.Logger) *AuthHandler {
	return &AuthHandler{
		authService: authService,
		logger:      logger,
	}
}

// Login handles POST /api/auth/login and returns a signed JWT on valid credentials.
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
		if h.logger != nil {
			h.logger.ErrorContext(r.Context(), "admin login failed", "error", err)
		}
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	writeJSON(w, http.StatusOK, res)
}

// Me handles GET /api/admin/me and returns the currently authenticated admin profile.
func (h *AuthHandler) Me(w http.ResponseWriter, r *http.Request) {
	if h.authService == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	adminID, ok := middleware.AdminIDFromContext(r.Context())
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	profile, err := h.authService.GetProfile(r.Context(), adminID)
	if err != nil {
		if errors.Is(err, service.ErrAdminNotFound) {
			writeJSONError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if h.logger != nil {
			h.logger.ErrorContext(r.Context(), "fetch authenticated admin profile failed", "error", err)
		}
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	writeJSON(w, http.StatusOK, struct {
		Admin service.AdminProfile `json:"admin"`
	}{
		Admin: profile,
	})
}
