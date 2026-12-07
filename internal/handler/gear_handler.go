package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"portfolio-brian-backend/internal/service"
)

// GearService defines operations needed by GearHandler.
type GearService interface {
	List(ctx context.Context, activeOnly bool, limit, offset int) ([]service.GearResponse, int, error)
	GetByID(ctx context.Context, id string) (service.GearResponse, error)
	Create(ctx context.Context, input service.GearInput) (service.GearResponse, error)
	Update(ctx context.Context, id string, input service.GearInput) (service.GearResponse, error)
	Delete(ctx context.Context, id string) error
	CreateItem(ctx context.Context, gearID string, input service.GearItemInput) (service.GearItemResponse, error)
	UpdateItem(ctx context.Context, gearID, itemID string, input service.GearItemInput) (service.GearItemResponse, error)
	DeleteItem(ctx context.Context, gearID, itemID string) error
}

// GearHandler handles public and CMS gears & gear items endpoints.
type GearHandler struct {
	svc    GearService
	logger *slog.Logger
}

type gearJSONRequest struct {
	Title       string  `json:"title"`
	Description *string `json:"description"`
	SortOrder   int     `json:"sort_order"`
	IsActive    *bool   `json:"is_active"`
}

type gearItemJSONRequest struct {
	Name           string  `json:"name"`
	Description    *string `json:"description"`
	HasWatermark   *bool   `json:"has_watermark"`
	SortOrder      int     `json:"sort_order"`
	IsActive       *bool   `json:"is_active"`
	ImageObjectKey *string `json:"image_object_key"`
	ImageWidth     *int    `json:"image_width"`
	ImageHeight    *int    `json:"image_height"`
}

// NewGearHandler constructs a GearHandler.
func NewGearHandler(svc GearService, logger *slog.Logger) *GearHandler {
	return &GearHandler{svc: svc, logger: logger}
}

// ListPublic handles GET /api/public/gears returning active gear categories with nested active items and presigned image URLs.
func (h *GearHandler) ListPublic(w http.ResponseWriter, r *http.Request) {
	h.list(w, r, true)
}

// ListAdmin handles GET /api/admin/gears returning all gear categories with nested items and presigned image URLs.
func (h *GearHandler) ListAdmin(w http.ResponseWriter, r *http.Request) {
	h.list(w, r, false)
}

func (h *GearHandler) list(w http.ResponseWriter, r *http.Request, activeOnly bool) {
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

// GetAdminByID handles GET /api/admin/gears/{id}.
func (h *GearHandler) GetAdminByID(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	gear, err := h.svc.GetByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	writeDataJSON(w, http.StatusOK, gear)
}

// CreateAdmin handles POST /api/admin/gears (application/json).
func (h *GearHandler) CreateAdmin(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	var req gearJSONRequest
	if !decodeStrictJSON(w, r, maxJSONBodyBytes, &req) {
		return
	}

	created, err := h.svc.Create(r.Context(), service.GearInput{
		Title:       req.Title,
		Description: req.Description,
		SortOrder:   req.SortOrder,
		IsActive:    req.IsActive,
	})
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	writeDataJSON(w, http.StatusCreated, created)
}

// UpdateAdmin handles PUT /api/admin/gears/{id} (application/json).
func (h *GearHandler) UpdateAdmin(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	var req gearJSONRequest
	if !decodeStrictJSON(w, r, maxJSONBodyBytes, &req) {
		return
	}

	updated, err := h.svc.Update(r.Context(), r.PathValue("id"), service.GearInput{
		Title:       req.Title,
		Description: req.Description,
		SortOrder:   req.SortOrder,
		IsActive:    req.IsActive,
	})
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	writeDataJSON(w, http.StatusOK, updated)
}

// DeleteAdmin handles DELETE /api/admin/gears/{id}.
func (h *GearHandler) DeleteAdmin(w http.ResponseWriter, r *http.Request) {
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

// CreateItemAdmin handles POST /api/admin/gears/{id}/items via multipart/form-data or application/json (with pre-uploaded image_object_key).
func (h *GearHandler) CreateItemAdmin(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	input, closeFn, ok := h.parseGearItemInput(w, r)
	if !ok {
		return
	}
	if closeFn != nil {
		defer closeFn()
	}

	created, err := h.svc.CreateItem(r.Context(), r.PathValue("id"), input)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	writeDataJSON(w, http.StatusCreated, created)
}

// UpdateItemAdmin handles PUT /api/admin/gears/{id}/items/{itemId} via multipart/form-data or application/json.
func (h *GearHandler) UpdateItemAdmin(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	input, closeFn, ok := h.parseGearItemInput(w, r)
	if !ok {
		return
	}
	if closeFn != nil {
		defer closeFn()
	}

	updated, err := h.svc.UpdateItem(r.Context(), r.PathValue("id"), r.PathValue("itemId"), input)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	writeDataJSON(w, http.StatusOK, updated)
}

// DeleteItemAdmin handles DELETE /api/admin/gears/{id}/items/{itemId}.
func (h *GearHandler) DeleteItemAdmin(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	if err := h.svc.DeleteItem(r.Context(), r.PathValue("id"), r.PathValue("itemId")); err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *GearHandler) parseGearItemInput(w http.ResponseWriter, r *http.Request) (service.GearItemInput, func(), bool) {
	if isMultipartRequest(r) {
		return h.parseMultipartGearItemInput(w, r)
	}

	var req gearItemJSONRequest
	if !decodeStrictJSON(w, r, maxJSONBodyBytes, &req) {
		return service.GearItemInput{}, nil, false
	}
	return service.GearItemInput{
		Name:           req.Name,
		Description:    req.Description,
		HasWatermark:   req.HasWatermark,
		SortOrder:      req.SortOrder,
		IsActive:       req.IsActive,
		ImageObjectKey: req.ImageObjectKey,
		ImageWidth:     req.ImageWidth,
		ImageHeight:    req.ImageHeight,
	}, nil, true
}

func (h *GearHandler) parseMultipartGearItemInput(w http.ResponseWriter, r *http.Request) (service.GearItemInput, func(), bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxImageMultipartBody)
	if err := r.ParseMultipartForm(maxImageMultipartBody); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "request body too large")
			return service.GearItemInput{}, nil, false
		}
		writeJSONError(w, http.StatusBadRequest, "invalid multipart form")
		return service.GearItemInput{}, nil, false
	}
	if r.MultipartForm != nil {
		defer func() { _ = r.MultipartForm.RemoveAll() }()
	}

	sortOrder, err := optionalFormInt(r, "sort_order", 0)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return service.GearItemInput{}, nil, false
	}
	hasWatermark, err := optionalFormBool(r, "has_watermark")
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return service.GearItemInput{}, nil, false
	}
	isActive, err := optionalFormBool(r, "is_active")
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return service.GearItemInput{}, nil, false
	}

	imgUpload, closeFn, err := extractMultipartImage(r, "image")
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return service.GearItemInput{}, nil, false
	}

	return service.GearItemInput{
		Name:         r.FormValue("name"),
		Description:  optionalFormString(r, "description"),
		HasWatermark: hasWatermark,
		SortOrder:    sortOrder,
		IsActive:     isActive,
		Image:        imgUpload,
	}, closeFn, true
}
