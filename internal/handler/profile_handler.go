package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"portfolio-brian-backend/internal/service"
)

// ProfileService defines operations needed by ProfileHandler.
type ProfileService interface {
	GetPublic(ctx context.Context) (service.ProfileResponse, error)
	Upsert(ctx context.Context, input service.UpsertProfileInput) (service.ProfileResponse, error)
}

// ProfileHandler handles public and CMS personal_information endpoints.
type ProfileHandler struct {
	svc    ProfileService
	logger *slog.Logger
}

type upsertProfileJSONRequest struct {
	BrandName             string  `json:"brand_name"`
	FullName              string  `json:"full_name"`
	Tagline               *string `json:"tagline"`
	TaglineAdmin          *string `json:"tagline_admin"`
	Bio                   string  `json:"bio"`
	Email                 string  `json:"email"`
	PhoneWhatsApp         *string `json:"phone_whatsapp"`
	City                  *string `json:"city"`
	InstagramURL          *string `json:"instagram_url"`
	YouTubeURL            *string `json:"youtube_url"`
	TikTokURL             *string `json:"tiktok_url"`
	RemoveProfileImage    bool    `json:"remove_profile_image"`
	ProfileImageObjectKey *string `json:"profile_image_object_key"`
	ProfileImageWidth     *int    `json:"profile_image_width"`
	ProfileImageHeight    *int    `json:"profile_image_height"`
}

// NewProfileHandler constructs a ProfileHandler.
func NewProfileHandler(svc ProfileService, logger *slog.Logger) *ProfileHandler {
	return &ProfileHandler{svc: svc, logger: logger}
}

// GetPublic handles GET /api/public/profile.
func (h *ProfileHandler) GetPublic(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	profile, err := h.svc.GetPublic(r.Context())
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	writeDataJSON(w, http.StatusOK, profile)
}

// UpsertAdmin handles PUT /api/admin/profile for both JSON and multipart/form-data requests.
func (h *ProfileHandler) UpsertAdmin(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	var input service.UpsertProfileInput
	var cleanup func()

	if isMultipartRequest(r) {
		r.Body = http.MaxBytesReader(w, r.Body, maxImageMultipartBody)
		if err := r.ParseMultipartForm(maxImageMultipartBody); err != nil {
			var maxBytesErr *http.MaxBytesError
			if errors.As(err, &maxBytesErr) {
				writeJSONError(w, http.StatusRequestEntityTooLarge, "request body too large")
				return
			}
			writeJSONError(w, http.StatusBadRequest, "invalid multipart form")
			return
		}
		if r.MultipartForm != nil {
			defer func() { _ = r.MultipartForm.RemoveAll() }()
		}

		removeImg, err := optionalFormBool(r, "remove_profile_image")
		if err != nil {
			writeServiceError(w, r, h.logger, err)
			return
		}

		imgUpload, closeFn, err := extractMultipartImage(r, "profile_image", "image")
		if err != nil {
			writeServiceError(w, r, h.logger, err)
			return
		}
		if closeFn != nil {
			cleanup = closeFn
			defer cleanup()
		}

		input = service.UpsertProfileInput{
			BrandName:          r.FormValue("brand_name"),
			FullName:           r.FormValue("full_name"),
			Tagline:            optionalFormString(r, "tagline"),
			TaglineAdmin:       optionalFormString(r, "tagline_admin"),
			Bio:                r.FormValue("bio"),
			Email:              r.FormValue("email"),
			PhoneWhatsApp:      optionalFormString(r, "phone_whatsapp"),
			City:               optionalFormString(r, "city"),
			InstagramURL:       optionalFormString(r, "instagram_url"),
			YouTubeURL:         optionalFormString(r, "youtube_url"),
			TikTokURL:          optionalFormString(r, "tiktok_url"),
			RemoveProfileImage: removeImg != nil && *removeImg,
			Image:              imgUpload,
		}
	} else {
		var req upsertProfileJSONRequest
		if !decodeStrictJSON(w, r, maxJSONBodyBytes, &req) {
			return
		}
		input = service.UpsertProfileInput{
			BrandName:             req.BrandName,
			FullName:              req.FullName,
			Tagline:               req.Tagline,
			TaglineAdmin:          req.TaglineAdmin,
			Bio:                   req.Bio,
			Email:                 req.Email,
			PhoneWhatsApp:         req.PhoneWhatsApp,
			City:                  req.City,
			InstagramURL:          req.InstagramURL,
			YouTubeURL:            req.YouTubeURL,
			TikTokURL:             req.TikTokURL,
			RemoveProfileImage:    req.RemoveProfileImage,
			ProfileImageObjectKey: req.ProfileImageObjectKey,
			ProfileImageWidth:     req.ProfileImageWidth,
			ProfileImageHeight:    req.ProfileImageHeight,
		}
	}

	saved, err := h.svc.Upsert(r.Context(), input)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	writeDataJSON(w, http.StatusOK, saved)
}
