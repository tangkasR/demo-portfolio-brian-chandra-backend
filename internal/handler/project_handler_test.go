package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"portfolio-brian-backend/internal/handler"
	"portfolio-brian-backend/internal/service"
)

type stubProjectSvc struct {
	publicItems   []service.PublicProjectCardResponse
	listItems     []service.ProjectSummaryResponse
	listTotal     int
	lastPublished bool
	lastFeatured  *bool
	lastLimit     int
	lastOffset    int

	detailResp service.ProjectDetailResponse
	imagesResp []service.ProjectImageResponse
	imageResp  service.ProjectImageResponse
	err        error
	lastImages []service.AddProjectImageInput
}

func (s *stubProjectSvc) ListPublic(ctx context.Context, featuredOnly *bool, limit, offset int) ([]service.PublicProjectCardResponse, int, error) {
	s.lastPublished = true
	s.lastFeatured = featuredOnly
	s.lastLimit = limit
	s.lastOffset = offset
	return s.publicItems, s.listTotal, s.err
}

func (s *stubProjectSvc) List(ctx context.Context, publishedOnly bool, featuredOnly *bool, limit, offset int) ([]service.ProjectSummaryResponse, int, error) {
	s.lastPublished = publishedOnly
	s.lastFeatured = featuredOnly
	s.lastLimit = limit
	s.lastOffset = offset
	return s.listItems, s.listTotal, s.err
}

func (s *stubProjectSvc) GetAdminByID(ctx context.Context, id string) (service.ProjectDetailResponse, error) {
	return s.detailResp, s.err
}

func (s *stubProjectSvc) Create(ctx context.Context, input service.CreateProjectInput) (service.ProjectDetailResponse, error) {
	if input.CoverImage != nil && input.CoverImage.Reader != nil {
		_, _ = io.ReadAll(input.CoverImage.Reader)
	}
	if input.Video != nil && input.Video.Reader != nil {
		_, _ = io.ReadAll(input.Video.Reader)
	}
	return s.detailResp, s.err
}

func (s *stubProjectSvc) Update(ctx context.Context, id string, input service.UpdateProjectInput) (service.ProjectDetailResponse, error) {
	return s.detailResp, s.err
}

func (s *stubProjectSvc) Delete(ctx context.Context, id string) error {
	return s.err
}

func (s *stubProjectSvc) AddImages(ctx context.Context, projectID string, inputs []service.AddProjectImageInput) ([]service.ProjectImageResponse, error) {
	for _, in := range inputs {
		if in.Image != nil && in.Image.Reader != nil {
			_, _ = io.ReadAll(in.Image.Reader)
		}
	}
	s.lastImages = inputs
	return s.imagesResp, s.err
}

func (s *stubProjectSvc) UpdateImage(ctx context.Context, projectID, imageID string, input service.UpdateProjectImageInput) (service.ProjectImageResponse, error) {
	return s.imageResp, s.err
}

func (s *stubProjectSvc) DeleteImage(ctx context.Context, projectID, imageID string) error {
	return s.err
}

func TestProjectHandlerPublicEndpoints(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	coverURL := "https://signed.example/projects/p1/cover/a.webp"
	svc := &stubProjectSvc{
		publicItems: []service.PublicProjectCardResponse{{
			ID:                "p1",
			Slug:              "bali-wedding",
			Title:             "Bali Wedding",
			CoverImageURL:     &coverURL,
			CoverHasWatermark: true,
		}},
		listTotal: 12,
	}

	h := handler.NewProjectHandler(svc, logger)

	t.Run("ListPublic parses page, limit, featured and excludes video/images", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/public/projects?page=2&limit=5&featured=true", nil)
		h.ListPublic(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if !svc.lastPublished || svc.lastFeatured == nil || !*svc.lastFeatured {
			t.Errorf("unexpected filters: published=%v featured=%v", svc.lastPublished, svc.lastFeatured)
		}
		if svc.lastLimit != 5 || svc.lastOffset != 5 {
			t.Errorf("pagination = (limit=%d, offset=%d), want (5, 5)", svc.lastLimit, svc.lastOffset)
		}

		raw := rec.Body.String()
		for _, forbidden := range []string{"video_url", "video_object_key", "video_size_bytes", "video_mime_type", `"images"`} {
			if strings.Contains(raw, forbidden) {
				t.Fatalf("public projects response must not contain %s: %s", forbidden, raw)
			}
		}

		var body struct {
			Data []service.PublicProjectCardResponse `json:"data"`
			Meta struct {
				Page  int `json:"page"`
				Limit int `json:"limit"`
				Total int `json:"total"`
			} `json:"meta"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if body.Meta.Page != 2 || body.Meta.Limit != 5 || body.Meta.Total != 12 {
			t.Errorf("unexpected meta: %+v", body.Meta)
		}
	})
}

func TestProjectHandlerAdminCreateAndGallery(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))

	t.Run("CreateAdmin maps ErrVideoTooLarge to 413", func(t *testing.T) {
		h := handler.NewProjectHandler(&stubProjectSvc{err: service.ErrVideoTooLarge}, logger)

		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		_ = w.WriteField("title", "Video Limit Test")
		p, _ := w.CreateFormFile("video", "clip.mp4")
		_, _ = p.Write([]byte("fake-mp4-data"))
		_ = w.Close()

		req := httptest.NewRequest(http.MethodPost, "/api/admin/projects", &buf)
		req.Header.Set("Content-Type", w.FormDataContentType())
		rec := httptest.NewRecorder()
		h.CreateAdmin(rec, req)

		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("status = %d, want 413", rec.Code)
		}
	})

	t.Run("AddImagesAdmin supports multi-file upload and returns 201", func(t *testing.T) {
		svc := &stubProjectSvc{
			imagesResp: []service.ProjectImageResponse{
				{ID: "i1", ImageURL: "https://signed.example/1.png"},
				{ID: "i2", ImageURL: "https://signed.example/2.png"},
			},
		}
		h := handler.NewProjectHandler(svc, logger)
		mux := http.NewServeMux()
		mux.HandleFunc("POST /api/admin/projects/{id}/images", h.AddImagesAdmin)
		mux.HandleFunc("PATCH /api/admin/projects/{id}/images/{imageId}", h.UpdateImageAdmin)
		mux.HandleFunc("DELETE /api/admin/projects/{id}/images/{imageId}", h.DeleteImageAdmin)

		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		_ = w.WriteField("captions", "First shot")
		_ = w.WriteField("captions", "Second shot")
		f1, _ := w.CreateFormFile("images", "one.png")
		_, _ = f1.Write(makeTestPNGBytes(t))
		f2, _ := w.CreateFormFile("images", "two.png")
		_, _ = f2.Write(makeTestPNGBytes(t))
		_ = w.Close()

		req := httptest.NewRequest(http.MethodPost, "/api/admin/projects/11111111-1111-4111-8111-111111111111/images", &buf)
		req.Header.Set("Content-Type", w.FormDataContentType())
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusCreated {
			t.Fatalf("AddImagesAdmin status = %d, want 201 (body=%s)", rec.Code, rec.Body.String())
		}
		if len(svc.lastImages) != 2 {
			t.Fatalf("expected 2 uploaded images, got %d", len(svc.lastImages))
		}

		// PATCH image metadata
		recPatch := httptest.NewRecorder()
		reqPatch := httptest.NewRequest(http.MethodPatch, "/api/admin/projects/11111111-1111-4111-8111-111111111111/images/22222222-2222-4222-8222-222222222222",
			strings.NewReader(`{"caption":"Updated caption","sort_order":3}`))
		mux.ServeHTTP(recPatch, reqPatch)
		if recPatch.Code != http.StatusOK {
			t.Fatalf("UpdateImageAdmin status = %d, want 200", recPatch.Code)
		}

		// DELETE image
		recDel := httptest.NewRecorder()
		reqDel := httptest.NewRequest(http.MethodDelete, "/api/admin/projects/11111111-1111-4111-8111-111111111111/images/22222222-2222-4222-8222-222222222222", nil)
		mux.ServeHTTP(recDel, reqDel)
		if recDel.Code != http.StatusNoContent {
			t.Fatalf("DeleteImageAdmin status = %d, want 204", recDel.Code)
		}
	})

	t.Run("AddImagesAdmin supports JSON image_object_key batch", func(t *testing.T) {
		svc := &stubProjectSvc{
			imagesResp: []service.ProjectImageResponse{
				{ID: "i1", ImageURL: "https://signed.example/g1.webp"},
			},
		}
		h := handler.NewProjectHandler(svc, logger)
		mux := http.NewServeMux()
		mux.HandleFunc("POST /api/admin/projects/{id}/images", h.AddImagesAdmin)

		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/admin/projects/11111111-1111-4111-8111-111111111111/images",
			strings.NewReader(`{"images":[{"image_object_key":"projects/11111111-1111-4111-8111-111111111111/gallery/g1.webp","image_width":1920,"image_height":1080,"sort_order":1}]}`))
		req.Header.Set("Content-Type", "application/json")
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusCreated {
			t.Fatalf("AddImagesAdmin JSON status = %d, want 201 (body=%s)", rec.Code, rec.Body.String())
		}
		if len(svc.lastImages) != 1 || svc.lastImages[0].ImageObjectKey == nil {
			t.Fatalf("expected ImageObjectKey forwarded to service, got %+v", svc.lastImages)
		}
	})
}
