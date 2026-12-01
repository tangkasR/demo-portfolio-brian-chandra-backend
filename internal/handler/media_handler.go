package handler

import (
	"context"
	"log/slog"
	"net/http"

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

// PresignUploadAdmin handles POST /api/admin/media/presign-upload.
func (h *MediaHandler) PresignUploadAdmin(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	var input service.PresignUploadInput
	if !decodeStrictJSON(w, r, maxJSONBodyBytes, &input) {
		return
	}

	resp, err := h.svc.PresignUpload(r.Context(), input)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	writeDataJSON(w, http.StatusOK, resp)
}
