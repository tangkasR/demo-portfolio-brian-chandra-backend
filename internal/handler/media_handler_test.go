package handler_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"portfolio-brian-backend/internal/handler"
	"portfolio-brian-backend/internal/middleware"
	"portfolio-brian-backend/internal/service"
)

type stubMediaPresignSvc struct {
	resp service.PresignUploadResponse
	err  error
}

func (s *stubMediaPresignSvc) PresignUpload(ctx context.Context, input service.PresignUploadInput) (service.PresignUploadResponse, error) {
	return s.resp, s.err
}

func TestMediaHandlerPresignUpload(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	superCtx := service.AuthContext{
		UserID:       "11111111-1111-4111-8111-111111111111",
		Username:     "brian",
		IsSuperAdmin: true,
	}

	withAuth := func(req *http.Request, authCtx service.AuthContext) *http.Request {
		return req.WithContext(middleware.WithAuthContext(req.Context(), authCtx))
	}

	t.Run("returns presigned PUT URL payload on valid request", func(t *testing.T) {
		h := handler.NewMediaHandler(&stubMediaPresignSvc{
			resp: service.PresignUploadResponse{
				UploadURL:        "https://storage.example/bucket-portfolio-brian-chandra/projects/111/video/a.mp4?X-Amz-Signature=abc",
				Method:           http.MethodPut,
				ObjectKey:        "projects/111/video/a.mp4",
				Headers:          map[string]string{"Content-Type": "video/mp4"},
				MaxSizeBytes:     service.MaxVideoSizeBytes,
				ExpiresInSeconds: 300,
			},
		}, logger)

		req := withAuth(httptest.NewRequest(http.MethodPost, "/api/admin/media/presign-upload",
			strings.NewReader(`{"purpose":"project_video","content_type":"video/mp4","size_bytes":1048576}`)), superCtx)
		rec := httptest.NewRecorder()
		h.PresignUploadAdmin(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		var body struct {
			Data service.PresignUploadResponse `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if body.Data.Method != http.MethodPut || body.Data.ObjectKey != "projects/111/video/a.mp4" {
			t.Errorf("unexpected response data: %+v", body.Data)
		}
	})

	t.Run("rejects 403 when user lacks permission for purpose", func(t *testing.T) {
		viewerCtx := service.AuthContext{
			UserID:   "22222222-2222-4222-8222-222222222222",
			Username: "viewer",
			PermissionSet: map[string]struct{}{
				"projects:read": {},
			},
		}
		h := handler.NewMediaHandler(&stubMediaPresignSvc{}, logger)

		for _, tc := range []struct {
			purpose string
			body    string
		}{
			{"profile", `{"purpose":"profile","content_type":"image/webp","size_bytes":1000}`},
			{"gear_item", `{"purpose":"gear_item","content_type":"image/webp","size_bytes":1000}`},
			{"project_video", `{"purpose":"project_video","content_type":"video/mp4","size_bytes":1000}`},
		} {
			req := withAuth(httptest.NewRequest(http.MethodPost, "/api/admin/media/presign-upload", strings.NewReader(tc.body)), viewerCtx)
			rec := httptest.NewRecorder()
			h.PresignUploadAdmin(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Errorf("purpose %s status = %d, want 403", tc.purpose, rec.Code)
			}
		}
	})

	t.Run("maps ErrVideoTooLarge to 413", func(t *testing.T) {
		h := handler.NewMediaHandler(&stubMediaPresignSvc{err: service.ErrVideoTooLarge}, logger)
		req := withAuth(httptest.NewRequest(http.MethodPost, "/api/admin/media/presign-upload",
			strings.NewReader(`{"purpose":"project_video","content_type":"video/mp4","size_bytes":6000000}`)), superCtx)
		rec := httptest.NewRecorder()
		h.PresignUploadAdmin(rec, req)

		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("status = %d, want 413", rec.Code)
		}
	})

	t.Run("maps ErrInvalidMediaType to 415", func(t *testing.T) {
		h := handler.NewMediaHandler(&stubMediaPresignSvc{err: service.ErrInvalidMediaType}, logger)
		req := withAuth(httptest.NewRequest(http.MethodPost, "/api/admin/media/presign-upload",
			strings.NewReader(`{"purpose":"gear","content_type":"image/svg+xml","size_bytes":1000}`)), superCtx)
		rec := httptest.NewRecorder()
		h.PresignUploadAdmin(rec, req)

		if rec.Code != http.StatusUnsupportedMediaType {
			t.Fatalf("status = %d, want 415", rec.Code)
		}
	})

	t.Run("maps ValidationError to 400", func(t *testing.T) {
		h := handler.NewMediaHandler(&stubMediaPresignSvc{err: service.ValidationError{Message: "invalid purpose"}}, logger)
		req := withAuth(httptest.NewRequest(http.MethodPost, "/api/admin/media/presign-upload",
			strings.NewReader(`{"purpose":"other","content_type":"image/webp","size_bytes":1000}`)), superCtx)
		rec := httptest.NewRecorder()
		h.PresignUploadAdmin(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", rec.Code)
		}
	})
}
