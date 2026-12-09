package handler

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"portfolio-brian-backend/internal/middleware"
	"portfolio-brian-backend/internal/service"
)

// MediaPresignService defines operations needed by MediaHandler.
type MediaPresignService interface {
	PresignUpload(ctx context.Context, input service.PresignUploadInput) (service.PresignUploadResponse, error)
}

// MediaHandler handles direct-to-storage presigned upload URL requests for admin CMS.
type MediaHandler struct {
	svc    MediaPresignService
	logger *slog.Logger
}

// NewMediaHandler constructs a MediaHandler.
func NewMediaHandler(svc MediaPresignService, logger *slog.Logger) *MediaHandler {
	return &MediaHandler{svc: svc, logger: logger}
}

// PresignUploadAdmin handles POST /api/admin/media/presign-upload with dynamic permission enforcement by purpose.
func (h *MediaHandler) PresignUploadAdmin(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	authCtx, ok := middleware.AuthContextFromContext(r.Context())
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "session is invalid or has been revoked")
		return
	}

	var input service.PresignUploadInput
	if !decodeStrictJSON(w, r, maxJSONBodyBytes, &input) {
		return
	}

	if !hasPresignPermissionForPurpose(authCtx, input.Purpose) {
		writeJSONError(w, http.StatusForbidden, service.ErrForbidden.Error())
		return
	}

	resp, err := h.svc.PresignUpload(r.Context(), input)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	writeDataJSON(w, http.StatusOK, resp)
}

func hasPresignPermissionForPurpose(authCtx service.AuthContext, rawPurpose string) bool {
	switch strings.ToLower(strings.TrimSpace(rawPurpose)) {
	case "profile":
		return authCtx.HasPermission("profile:update")
	case "gear", "gear_item":
		return authCtx.HasAnyPermission("gears:create", "gears:update")
	case "project_cover", "project_gallery", "project_video":
		return authCtx.HasAnyPermission("projects:create", "projects:update")
	default:
		// Unknown purpose falls through to PresignUpload validation (returns 400 Bad Request).
		return true
	}
}
