package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"portfolio-brian-backend/internal/handler"
	"portfolio-brian-backend/internal/repository"
	"portfolio-brian-backend/internal/service"
)

type stubProfileSvc struct {
	resp      service.ProfileResponse
	err       error
	lastInput service.UpsertProfileInput
}

func (s *stubProfileSvc) GetPublic(ctx context.Context) (service.ProfileResponse, error) {
	return s.resp, s.err
}

func (s *stubProfileSvc) Upsert(ctx context.Context, input service.UpsertProfileInput) (service.ProfileResponse, error) {
	if input.Image != nil && input.Image.Reader != nil {
		_, _ = io.ReadAll(input.Image.Reader)
	}
	s.lastInput = input
	return s.resp, s.err
}

type stubGearSvc struct {
	items    []service.GearResponse
	resp     service.GearResponse
	itemResp service.GearItemResponse
	err      error
}

func (s *stubGearSvc) List(ctx context.Context, activeOnly bool, limit, offset int) ([]service.GearResponse, int, error) {
	return s.items, len(s.items), s.err
}
func (s *stubGearSvc) GetByID(ctx context.Context, id string) (service.GearResponse, error) {
	return s.resp, s.err
}
func (s *stubGearSvc) Create(ctx context.Context, input service.GearInput) (service.GearResponse, error) {
	return s.resp, s.err
}
func (s *stubGearSvc) Update(ctx context.Context, id string, input service.GearInput) (service.GearResponse, error) {
	return s.resp, s.err
}
func (s *stubGearSvc) Delete(ctx context.Context, id string) error { return s.err }
func (s *stubGearSvc) CreateItem(ctx context.Context, gearID string, input service.GearItemInput) (service.GearItemResponse, error) {
	if input.Image != nil && input.Image.Reader != nil {
		_, _ = io.ReadAll(input.Image.Reader)
	}
	return s.itemResp, s.err
}
func (s *stubGearSvc) UpdateItem(ctx context.Context, gearID, itemID string, input service.GearItemInput) (service.GearItemResponse, error) {
	if input.Image != nil && input.Image.Reader != nil {
		_, _ = io.ReadAll(input.Image.Reader)
	}
	return s.itemResp, s.err
}
func (s *stubGearSvc) DeleteItem(ctx context.Context, gearID, itemID string) error { return s.err }

type stubAdvantageSvc struct {
	items []repository.Advantage
	item  repository.Advantage
	err   error
}

func (s *stubAdvantageSvc) List(ctx context.Context, activeOnly bool, limit, offset int) ([]repository.Advantage, int, error) {
	return s.items, len(s.items), s.err
}
func (s *stubAdvantageSvc) Create(ctx context.Context, input service.AdvantageInput) (repository.Advantage, error) {
	return s.item, s.err
}
func (s *stubAdvantageSvc) Update(ctx context.Context, id string, input service.AdvantageInput) (repository.Advantage, error) {
	return s.item, s.err
}
func (s *stubAdvantageSvc) Delete(ctx context.Context, id string) error { return s.err }
func (s *stubAdvantageSvc) Reorder(ctx context.Context, items []service.AdvantageReorderInput) error {
	return s.err
}

type stubPhotoSvc struct{}

func (s stubPhotoSvc) List(ctx context.Context, activeOnly bool, limit, offset int) ([]repository.PhotographyService, int, error) {
	return []repository.PhotographyService{{ID: "1", Title: "Wedding"}}, 1, nil
}
func (s stubPhotoSvc) Create(ctx context.Context, input service.PhotographyServiceInput) (repository.PhotographyService, error) {
	return repository.PhotographyService{ID: "1", Title: input.Title}, nil
}
func (s stubPhotoSvc) Update(ctx context.Context, id string, input service.PhotographyServiceInput) (repository.PhotographyService, error) {
	return repository.PhotographyService{ID: id, Title: input.Title}, nil
}
func (s stubPhotoSvc) Delete(ctx context.Context, id string) error { return nil }

type stubWorkflowSvc struct{}

func (s stubWorkflowSvc) List(ctx context.Context, limit, offset int) ([]repository.WorkflowStep, int, error) {
	return []repository.WorkflowStep{{ID: "1", StepNumber: 1, Title: "Consultation"}}, 1, nil
}
func (s stubWorkflowSvc) Create(ctx context.Context, input service.WorkflowStepInput) (repository.WorkflowStep, error) {
	return repository.WorkflowStep{ID: "1", StepNumber: input.StepNumber, Title: input.Title}, nil
}
func (s stubWorkflowSvc) Update(ctx context.Context, id string, input service.WorkflowStepInput) (repository.WorkflowStep, error) {
	return repository.WorkflowStep{ID: id, StepNumber: input.StepNumber, Title: input.Title}, nil
}
func (s stubWorkflowSvc) Delete(ctx context.Context, id string) error { return nil }

func makeTestPNGBytes(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 10, 10))); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func TestProfileHandlerJSONAndMultipart(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	svc := &stubProfileSvc{
		resp: service.ProfileResponse{
			BrandName: "Brian",
			FullName:  "Brian Chandra",
			Bio:       "Event & wedding photographer",
			Email:     "brian@example.com",
			UpdatedAt: time.Now().UTC(),
		},
	}
	h := handler.NewProfileHandler(svc, logger)

	// GET public
	rec := httptest.NewRecorder()
	h.GetPublic(rec, httptest.NewRequest(http.MethodGet, "/api/public/profile", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GetPublic status = %d, want 200", rec.Code)
	}

	// PUT JSON
	recJSON := httptest.NewRecorder()
	reqJSON := httptest.NewRequest(http.MethodPut, "/api/admin/profile", strings.NewReader(`{"full_name":"Brian Chandra","tagline_admin":"Studio Lead","bio":"Bio","email":"brian@example.com"}`))
	reqJSON.Header.Set("Content-Type", "application/json")
	h.UpsertAdmin(recJSON, reqJSON)
	if recJSON.Code != http.StatusOK {
		t.Fatalf("UpsertAdmin JSON status = %d, want 200", recJSON.Code)
	}
	if svc.lastInput.TaglineAdmin == nil || *svc.lastInput.TaglineAdmin != "Studio Lead" {
		t.Errorf("expected parsed TaglineAdmin from JSON, got %v", svc.lastInput.TaglineAdmin)
	}

	// PUT multipart with file
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	_ = writer.WriteField("full_name", "Brian Chandra")
	_ = writer.WriteField("tagline_admin", "Studio Lead MP")
	_ = writer.WriteField("bio", "Bio")
	_ = writer.WriteField("email", "brian@example.com")
	part, err := writer.CreateFormFile("profile_image", "avatar.png")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	_, _ = part.Write(makeTestPNGBytes(t))
	_ = writer.Close()

	recMP := httptest.NewRecorder()
	reqMP := httptest.NewRequest(http.MethodPut, "/api/admin/profile", &body)
	reqMP.Header.Set("Content-Type", writer.FormDataContentType())
	h.UpsertAdmin(recMP, reqMP)
	if recMP.Code != http.StatusOK {
		t.Fatalf("UpsertAdmin multipart status = %d, want 200 (body=%s)", recMP.Code, recMP.Body.String())
	}
	if svc.lastInput.Image == nil {
		t.Error("expected parsed ImageUpload from multipart request")
	}
	if svc.lastInput.TaglineAdmin == nil || *svc.lastInput.TaglineAdmin != "Studio Lead MP" {
		t.Errorf("expected parsed TaglineAdmin from multipart, got %v", svc.lastInput.TaglineAdmin)
	}
}

func TestGearHandlerErrorMappingAndMultipart(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))

	t.Run("creates parent gear category via JSON", func(t *testing.T) {
		h := handler.NewGearHandler(&stubGearSvc{
			resp: service.GearResponse{
				ID:    "11111111-1111-1111-1111-111111111111",
				Title: "Camera",
				Items: []service.GearItemResponse{},
			},
		}, logger)

		req := httptest.NewRequest(http.MethodPost, "/api/admin/gears", strings.NewReader(`{"title":"Camera","sort_order":1}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.CreateAdmin(rec, req)

		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, want 201 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("maps invalid media type to 415 on gear item upload", func(t *testing.T) {
		h := handler.NewGearHandler(&stubGearSvc{err: service.ErrInvalidMediaType}, logger)

		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		_ = writer.WriteField("name", "Sony A7 IV")
		part, _ := writer.CreateFormFile("image", "bad.svg")
		_, _ = part.Write([]byte("<svg/>"))
		_ = writer.Close()

		req := httptest.NewRequest(http.MethodPost, "/api/admin/gears/11111111-1111-1111-1111-111111111111/items", &body)
		req.SetPathValue("id", "11111111-1111-1111-1111-111111111111")
		req.Header.Set("Content-Type", writer.FormDataContentType())
		rec := httptest.NewRecorder()
		h.CreateItemAdmin(rec, req)

		if rec.Code != http.StatusUnsupportedMediaType {
			t.Fatalf("status = %d, want 415", rec.Code)
		}
	})

	t.Run("lists gears with nested items and metadata envelope", func(t *testing.T) {
		h := handler.NewGearHandler(&stubGearSvc{
			items: []service.GearResponse{
				{
					ID:    "1",
					Title: "Camera",
					Items: []service.GearItemResponse{
						{ID: "item-1", GearID: "1", Name: "Sony A7 III", ImageURL: "https://signed.example/gear.webp"},
					},
				},
			},
		}, logger)
		rec := httptest.NewRecorder()
		h.ListPublic(rec, httptest.NewRequest(http.MethodGet, "/api/public/gears?limit=10&offset=0", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		var payload struct {
			Data []service.GearResponse `json:"data"`
			Meta struct {
				Limit int `json:"limit"`
				Total int `json:"total"`
			} `json:"meta"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if len(payload.Data) != 1 || len(payload.Data[0].Items) != 1 || payload.Meta.Limit != 10 || payload.Meta.Total != 1 {
			t.Errorf("unexpected response: %+v", payload)
		}
	})
}

func TestAdvantageAndCatalogHandlers(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))

	advHandler := handler.NewAdvantageHandler(&stubAdvantageSvc{
		items: []repository.Advantage{{ID: "1", PointText: "Fast Delivery", IsActive: true}},
	}, logger)
	rec := httptest.NewRecorder()
	advHandler.ReorderAdmin(rec, httptest.NewRequest(http.MethodPatch, "/api/admin/advantages/reorder",
		strings.NewReader(`{"items":[{"id":"11111111-1111-1111-1111-111111111111","sort_order":1}]}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("ReorderAdmin status = %d, want 200", rec.Code)
	}

	svcHandler := handler.NewPhotographyServiceHandler(stubPhotoSvc{}, logger)
	recSvc := httptest.NewRecorder()
	svcHandler.CreateAdmin(recSvc, httptest.NewRequest(http.MethodPost, "/api/admin/services",
		strings.NewReader(`{"title":"Wedding","description":"Full day"}`)))
	if recSvc.Code != http.StatusCreated {
		t.Fatalf("CreateAdmin service status = %d, want 201", recSvc.Code)
	}

	wfHandler := handler.NewWorkflowHandler(stubWorkflowSvc{}, logger)
	recWF := httptest.NewRecorder()
	wfHandler.List(recWF, httptest.NewRequest(http.MethodGet, "/api/public/workflows", nil))
	if recWF.Code != http.StatusOK {
		t.Fatalf("Workflow List status = %d, want 200", recWF.Code)
	}
}
