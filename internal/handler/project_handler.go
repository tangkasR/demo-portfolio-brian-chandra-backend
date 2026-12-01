package handler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"

	"portfolio-brian-backend/internal/service"
)

const (
	maxProjectMultipartBody = service.MaxImageSizeBytes + service.MaxVideoSizeBytes + (512 << 10)
	maxGalleryMultipartBody = 32 << 20 // 32 MiB max per multi-image gallery upload batch
)

// ProjectService defines operations needed by ProjectHandler.
type ProjectService interface {
	ListPublic(ctx context.Context, featuredOnly *bool, limit, offset int) ([]service.PublicProjectCardResponse, int, error)
	List(ctx context.Context, publishedOnly bool, featuredOnly *bool, limit, offset int) ([]service.ProjectSummaryResponse, int, error)
	GetAdminByID(ctx context.Context, id string) (service.ProjectDetailResponse, error)
	Create(ctx context.Context, input service.CreateProjectInput) (service.ProjectDetailResponse, error)
	Update(ctx context.Context, id string, input service.UpdateProjectInput) (service.ProjectDetailResponse, error)
	Delete(ctx context.Context, id string) error
	AddImages(ctx context.Context, projectID string, inputs []service.AddProjectImageInput) ([]service.ProjectImageResponse, error)
	UpdateImage(ctx context.Context, projectID, imageID string, input service.UpdateProjectImageInput) (service.ProjectImageResponse, error)
	DeleteImage(ctx context.Context, projectID, imageID string) error
}

// ProjectHandler handles public and CMS /projects and /projects/{id}/images endpoints.
type ProjectHandler struct {
	svc    ProjectService
	logger *slog.Logger
}

type projectJSONRequest struct {
	Slug                *string `json:"slug"`
	Title               string  `json:"title"`
	Description         *string `json:"description"`
	EventDate           *string `json:"event_date"`
	Location            *string `json:"location"`
	CoverHasWatermark   *bool   `json:"cover_has_watermark"`
	IsFeatured          *bool   `json:"is_featured"`
	IsPublished         *bool   `json:"is_published"`
	SortOrder           int     `json:"sort_order"`
	RemoveCoverImage    bool    `json:"remove_cover_image"`
	RemoveVideo         bool    `json:"remove_video"`
	CoverImageObjectKey *string `json:"cover_image_object_key"`
	CoverImageWidth     *int    `json:"cover_image_width"`
	CoverImageHeight    *int    `json:"cover_image_height"`
	VideoObjectKey      *string `json:"video_object_key"`
	VideoSizeBytes      *int64  `json:"video_size_bytes"`
	VideoMimeType       *string `json:"video_mime_type"`
}

type addProjectImagesJSONRequest struct {
	Images []struct {
		ImageObjectKey string  `json:"image_object_key"`
		Caption        *string `json:"caption"`
		ImageWidth     *int    `json:"image_width"`
		ImageHeight    *int    `json:"image_height"`
		HasWatermark   *bool   `json:"has_watermark"`
		SortOrder      int     `json:"sort_order"`
	} `json:"images"`
}

// NewProjectHandler constructs a ProjectHandler.
func NewProjectHandler(svc ProjectService, logger *slog.Logger) *ProjectHandler {
	return &ProjectHandler{svc: svc, logger: logger}
}

// ListPublic handles GET /api/public/projects returning restricted project cards (no video or gallery).
func (h *ProjectHandler) ListPublic(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	featuredOnly, ok := parseFeaturedFilter(w, r)
	if !ok {
		return
	}

	limit, offset, page := parsePagePagination(r)
	items, total, err := h.svc.ListPublic(r.Context(), featuredOnly, limit, offset)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	writePagedListJSON(w, items, page, limit, offset, total)
}

// ListAdmin handles GET /api/admin/projects with pagination and optional featured filter.
func (h *ProjectHandler) ListAdmin(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	featuredOnly, ok := parseFeaturedFilter(w, r)
	if !ok {
		return
	}

	limit, offset, page := parsePagePagination(r)
	items, total, err := h.svc.List(r.Context(), false, featuredOnly, limit, offset)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	writePagedListJSON(w, items, page, limit, offset, total)
}

func parseFeaturedFilter(w http.ResponseWriter, r *http.Request) (*bool, bool) {
	raw := strings.TrimSpace(r.URL.Query().Get("featured"))
	if raw == "" {
		return nil, true
	}
	b, err := strconv.ParseBool(raw)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "featured must be a boolean")
		return nil, false
	}
	return &b, true
}

// GetAdminByID handles GET /api/admin/projects/{id}.
func (h *ProjectHandler) GetAdminByID(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	detail, err := h.svc.GetAdminByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	writeDataJSON(w, http.StatusOK, detail)
}

// CreateAdmin handles POST /api/admin/projects via multipart/form-data or application/json.
func (h *ProjectHandler) CreateAdmin(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	var input service.CreateProjectInput
	if isMultipartRequest(r) {
		upd, closeFn, ok := h.parseMultipartProject(w, r)
		if !ok {
			return
		}
		if closeFn != nil {
			defer closeFn()
		}
		input = service.CreateProjectInput{
			Slug:              upd.Slug,
			Title:             upd.Title,
			Description:       upd.Description,
			EventDate:         upd.EventDate,
			Location:          upd.Location,
			CoverHasWatermark: upd.CoverHasWatermark,
			IsFeatured:        upd.IsFeatured,
			IsPublished:       upd.IsPublished,
			SortOrder:         upd.SortOrder,
			CoverImage:        upd.CoverImage,
			Video:             upd.Video,
		}
	} else {
		var req projectJSONRequest
		if !decodeStrictJSON(w, r, maxJSONBodyBytes, &req) {
			return
		}
		input = service.CreateProjectInput{
			Slug:                req.Slug,
			Title:               req.Title,
			Description:         req.Description,
			EventDate:           req.EventDate,
			Location:            req.Location,
			CoverHasWatermark:   req.CoverHasWatermark,
			IsFeatured:          req.IsFeatured,
			IsPublished:         req.IsPublished,
			SortOrder:           req.SortOrder,
			CoverImageObjectKey: req.CoverImageObjectKey,
			CoverImageWidth:     req.CoverImageWidth,
			CoverImageHeight:    req.CoverImageHeight,
			VideoObjectKey:      req.VideoObjectKey,
			VideoSizeBytes:      req.VideoSizeBytes,
			VideoMimeType:       req.VideoMimeType,
		}
	}

	created, err := h.svc.Create(r.Context(), input)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	writeDataJSON(w, http.StatusCreated, created)
}

// UpdateAdmin handles PUT /api/admin/projects/{id} via multipart/form-data or application/json.
func (h *ProjectHandler) UpdateAdmin(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	var input service.UpdateProjectInput
	if isMultipartRequest(r) {
		var closeFn func()
		var ok bool
		input, closeFn, ok = h.parseMultipartProject(w, r)
		if !ok {
			return
		}
		if closeFn != nil {
			defer closeFn()
		}
	} else {
		var req projectJSONRequest
		if !decodeStrictJSON(w, r, maxJSONBodyBytes, &req) {
			return
		}
		input = service.UpdateProjectInput{
			Slug:                req.Slug,
			Title:               req.Title,
			Description:         req.Description,
			EventDate:           req.EventDate,
			Location:            req.Location,
			CoverHasWatermark:   req.CoverHasWatermark,
			IsFeatured:          req.IsFeatured,
			IsPublished:         req.IsPublished,
			SortOrder:           req.SortOrder,
			RemoveCoverImage:    req.RemoveCoverImage,
			RemoveVideo:         req.RemoveVideo,
			CoverImageObjectKey: req.CoverImageObjectKey,
			CoverImageWidth:     req.CoverImageWidth,
			CoverImageHeight:    req.CoverImageHeight,
			VideoObjectKey:      req.VideoObjectKey,
			VideoSizeBytes:      req.VideoSizeBytes,
			VideoMimeType:       req.VideoMimeType,
		}
	}

	updated, err := h.svc.Update(r.Context(), r.PathValue("id"), input)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	writeDataJSON(w, http.StatusOK, updated)
}

// DeleteAdmin handles DELETE /api/admin/projects/{id}.
func (h *ProjectHandler) DeleteAdmin(w http.ResponseWriter, r *http.Request) {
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

// AddImagesAdmin handles POST /api/admin/projects/{id}/images for multi-file multipart uploads or JSON image_object_key batches.
func (h *ProjectHandler) AddImagesAdmin(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	if !isMultipartRequest(r) {
		var req addProjectImagesJSONRequest
		if !decodeStrictJSON(w, r, maxJSONBodyBytes, &req) {
			return
		}
		if len(req.Images) == 0 {
			writeJSONError(w, http.StatusBadRequest, "at least one image entry is required")
			return
		}
		if len(req.Images) > service.MaxGalleryBatchFiles {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("cannot upload more than %d images per request", service.MaxGalleryBatchFiles))
			return
		}

		inputs := make([]service.AddProjectImageInput, 0, len(req.Images))
		for _, item := range req.Images {
			key := item.ImageObjectKey
			inputs = append(inputs, service.AddProjectImageInput{
				ImageObjectKey: &key,
				ImageWidth:     item.ImageWidth,
				ImageHeight:    item.ImageHeight,
				Caption:        item.Caption,
				HasWatermark:   item.HasWatermark,
				SortOrder:      item.SortOrder,
			})
		}

		created, err := h.svc.AddImages(r.Context(), r.PathValue("id"), inputs)
		if err != nil {
			writeServiceError(w, r, h.logger, err)
			return
		}
		writeDataJSON(w, http.StatusCreated, created)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxGalleryMultipartBody)
	if err := r.ParseMultipartForm(maxGalleryMultipartBody); err != nil {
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

	fileHeaders := collectFormFileHeaders(r.MultipartForm, "images", "images[]", "image")
	if len(fileHeaders) == 0 {
		writeJSONError(w, http.StatusBadRequest, "at least one image file is required")
		return
	}
	if len(fileHeaders) > service.MaxGalleryBatchFiles {
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("cannot upload more than %d images per request", service.MaxGalleryBatchFiles))
		return
	}

	defaultWatermark, err := optionalFormBool(r, "has_watermark")
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	captions := collectFormValues(r.MultipartForm, "captions", "captions[]")
	sortOrdersRaw := collectFormValues(r.MultipartForm, "sort_orders", "sort_orders[]")

	var openedFiles []multipart.File
	defer func() {
		for _, f := range openedFiles {
			_ = f.Close()
		}
	}()

	inputs := make([]service.AddProjectImageInput, 0, len(fileHeaders))
	for i, hdr := range fileHeaders {
		f, err := hdr.Open()
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "failed to read uploaded image file")
			return
		}
		openedFiles = append(openedFiles, f)

		var caption *string
		if i < len(captions) {
			c := captions[i]
			caption = &c
		}

		sortOrder := i
		if i < len(sortOrdersRaw) && strings.TrimSpace(sortOrdersRaw[i]) != "" {
			parsedOrder, err := strconv.Atoi(strings.TrimSpace(sortOrdersRaw[i]))
			if err != nil {
				writeJSONError(w, http.StatusBadRequest, "sort_orders entries must be integers")
				return
			}
			sortOrder = parsedOrder
		}

		inputs = append(inputs, service.AddProjectImageInput{
			Image: &service.ImageUpload{
				Reader:      f,
				Filename:    hdr.Filename,
				ContentType: hdr.Header.Get("Content-Type"),
			},
			Caption:      caption,
			HasWatermark: defaultWatermark,
			SortOrder:    sortOrder,
		})
	}

	created, err := h.svc.AddImages(r.Context(), r.PathValue("id"), inputs)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	writeDataJSON(w, http.StatusCreated, created)
}

// UpdateImageAdmin handles PATCH /api/admin/projects/{id}/images/{imageId}.
func (h *ProjectHandler) UpdateImageAdmin(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	var input service.UpdateProjectImageInput
	if !decodeStrictJSON(w, r, maxJSONBodyBytes, &input) {
		return
	}

	updated, err := h.svc.UpdateImage(r.Context(), r.PathValue("id"), r.PathValue("imageId"), input)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	writeDataJSON(w, http.StatusOK, updated)
}

// DeleteImageAdmin handles DELETE /api/admin/projects/{id}/images/{imageId}.
func (h *ProjectHandler) DeleteImageAdmin(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	if err := h.svc.DeleteImage(r.Context(), r.PathValue("id"), r.PathValue("imageId")); err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *ProjectHandler) parseMultipartProject(w http.ResponseWriter, r *http.Request) (service.UpdateProjectInput, func(), bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxProjectMultipartBody)
	if err := r.ParseMultipartForm(maxProjectMultipartBody); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "request body too large")
			return service.UpdateProjectInput{}, nil, false
		}
		writeJSONError(w, http.StatusBadRequest, "invalid multipart form")
		return service.UpdateProjectInput{}, nil, false
	}
	if r.MultipartForm != nil {
		defer func() { _ = r.MultipartForm.RemoveAll() }()
	}

	sortOrder, err := optionalFormInt(r, "sort_order", 0)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return service.UpdateProjectInput{}, nil, false
	}
	coverWatermark, err := optionalFormBool(r, "cover_has_watermark")
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return service.UpdateProjectInput{}, nil, false
	}
	isFeatured, err := optionalFormBool(r, "is_featured")
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return service.UpdateProjectInput{}, nil, false
	}
	isPublished, err := optionalFormBool(r, "is_published")
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return service.UpdateProjectInput{}, nil, false
	}
	removeCover, err := optionalFormBool(r, "remove_cover_image")
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return service.UpdateProjectInput{}, nil, false
	}
	removeVideo, err := optionalFormBool(r, "remove_video")
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return service.UpdateProjectInput{}, nil, false
	}

	coverUpload, closeCover, err := extractMultipartImage(r, "cover_image", "cover")
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return service.UpdateProjectInput{}, nil, false
	}

	videoUpload, closeVideo, err := extractMultipartVideo(r, "video")
	if err != nil {
		if closeCover != nil {
			closeCover()
		}
		writeServiceError(w, r, h.logger, err)
		return service.UpdateProjectInput{}, nil, false
	}

	cleanup := func() {
		if closeCover != nil {
			closeCover()
		}
		if closeVideo != nil {
			closeVideo()
		}
	}

	return service.UpdateProjectInput{
		Slug:              optionalFormString(r, "slug"),
		Title:             r.FormValue("title"),
		Description:       optionalFormString(r, "description"),
		EventDate:         optionalFormString(r, "event_date"),
		Location:          optionalFormString(r, "location"),
		CoverHasWatermark: coverWatermark,
		IsFeatured:        isFeatured,
		IsPublished:       isPublished,
		SortOrder:         sortOrder,
		RemoveCoverImage:  removeCover != nil && *removeCover,
		RemoveVideo:       removeVideo != nil && *removeVideo,
		CoverImage:        coverUpload,
		Video:             videoUpload,
	}, cleanup, true
}

func extractMultipartVideo(r *http.Request, fieldNames ...string) (*service.VideoUpload, func(), error) {
	for _, field := range fieldNames {
		file, header, err := r.FormFile(field)
		if err == nil {
			closer := func() { _ = file.Close() }
			return &service.VideoUpload{
				Reader:      file,
				Filename:    header.Filename,
				ContentType: header.Header.Get("Content-Type"),
			}, closer, nil
		}
		if !errors.Is(err, http.ErrMissingFile) {
			return nil, nil, service.ValidationError{Message: "invalid video upload field"}
		}
	}
	return nil, nil, nil
}

func collectFormFileHeaders(form *multipart.Form, keys ...string) []*multipart.FileHeader {
	if form == nil {
		return nil
	}
	var out []*multipart.FileHeader
	for _, k := range keys {
		if files := form.File[k]; len(files) > 0 {
			out = append(out, files...)
		}
	}
	return out
}

func collectFormValues(form *multipart.Form, keys ...string) []string {
	if form == nil {
		return nil
	}
	for _, k := range keys {
		if vals, ok := form.Value[k]; ok {
			return vals
		}
	}
	return nil
}
