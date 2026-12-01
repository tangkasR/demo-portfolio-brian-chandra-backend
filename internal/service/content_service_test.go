package service_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"portfolio-brian-backend/internal/repository"
	"portfolio-brian-backend/internal/service"
)

type stubObjectStore struct {
	uploaded map[string][]byte
	deleted  []string
	uploadFn func(key string) error
	signFn   func(key string) (string, error)
}

func newStubObjectStore() *stubObjectStore {
	return &stubObjectStore{
		uploaded: make(map[string][]byte),
	}
}

func (s *stubObjectStore) Upload(ctx context.Context, objectKey string, contentType string, body io.Reader, size int64) error {
	if s.uploadFn != nil {
		if err := s.uploadFn(objectKey); err != nil {
			return err
		}
	}
	data, _ := io.ReadAll(body)
	s.uploaded[objectKey] = data
	return nil
}

func (s *stubObjectStore) Delete(ctx context.Context, objectKey string) error {
	s.deleted = append(s.deleted, objectKey)
	delete(s.uploaded, objectKey)
	return nil
}

func (s *stubObjectStore) GenerateSignedURL(ctx context.Context, objectKey string) (string, error) {
	if s.signFn != nil {
		return s.signFn(objectKey)
	}
	return "https://storage.example/bucket-portfolio-brian-chandra/" + objectKey + "?X-Amz-Signature=sig", nil
}

func (s *stubObjectStore) GeneratePresignedUploadURL(ctx context.Context, objectKey string, contentType string, sizeBytes int64) (string, error) {
	return "https://storage.example/bucket-portfolio-brian-chandra/" + objectKey + "?X-Amz-Algorithm=AWS4-HMAC-SHA256&X-Amz-Signature=uploadsig", nil
}

type stubProfileRepo struct {
	row       *repository.PersonalInformation
	upsertErr error
}

func (r *stubProfileRepo) Get(ctx context.Context) (repository.PersonalInformation, error) {
	if r.row == nil {
		return repository.PersonalInformation{}, repository.ErrNotFound
	}
	return *r.row, nil
}

func (r *stubProfileRepo) Upsert(ctx context.Context, info repository.PersonalInformation) (repository.PersonalInformation, error) {
	if r.upsertErr != nil {
		return repository.PersonalInformation{}, r.upsertErr
	}
	info.UpdatedAt = time.Now().UTC()
	cp := info
	r.row = &cp
	return info, nil
}

type stubGearRepo struct {
	items     []repository.Gear
	createErr error
	updateErr error
}

func (r *stubGearRepo) List(ctx context.Context, activeOnly bool, limit, offset int) ([]repository.Gear, int, error) {
	return r.items, len(r.items), nil
}

func (r *stubGearRepo) GetByID(ctx context.Context, id string) (repository.Gear, error) {
	for _, g := range r.items {
		if g.ID == id {
			return g, nil
		}
	}
	return repository.Gear{}, repository.ErrNotFound
}

func (r *stubGearRepo) Create(ctx context.Context, g repository.Gear) (repository.Gear, error) {
	if r.createErr != nil {
		return repository.Gear{}, r.createErr
	}
	g.ID = "11111111-1111-1111-1111-111111111111"
	g.CreatedAt = time.Now().UTC()
	g.UpdatedAt = g.CreatedAt
	r.items = append(r.items, g)
	return g, nil
}

func (r *stubGearRepo) Update(ctx context.Context, g repository.Gear) (repository.Gear, error) {
	if r.updateErr != nil {
		return repository.Gear{}, r.updateErr
	}
	for i, cur := range r.items {
		if cur.ID == g.ID {
			g.CreatedAt = cur.CreatedAt
			g.UpdatedAt = time.Now().UTC()
			r.items[i] = g
			return g, nil
		}
	}
	return repository.Gear{}, repository.ErrNotFound
}

func (r *stubGearRepo) Delete(ctx context.Context, id string) (string, error) {
	for i, cur := range r.items {
		if cur.ID == id {
			r.items = append(r.items[:i], r.items[i+1:]...)
			return cur.ImageObjectKey, nil
		}
	}
	return "", repository.ErrNotFound
}

type stubAdvantageRepo struct {
	reordered []repository.AdvantageReorderItem
}

func (r *stubAdvantageRepo) List(ctx context.Context, activeOnly bool, limit, offset int) ([]repository.Advantage, int, error) {
	return nil, 0, nil
}
func (r *stubAdvantageRepo) Create(ctx context.Context, a repository.Advantage) (repository.Advantage, error) {
	a.ID = "11111111-1111-1111-1111-111111111111"
	return a, nil
}
func (r *stubAdvantageRepo) Update(ctx context.Context, a repository.Advantage) (repository.Advantage, error) {
	return a, nil
}
func (r *stubAdvantageRepo) Delete(ctx context.Context, id string) error { return nil }
func (r *stubAdvantageRepo) Reorder(ctx context.Context, items []repository.AdvantageReorderItem) error {
	r.reordered = items
	return nil
}

type stubServiceRepo struct{}

func (r *stubServiceRepo) List(ctx context.Context, activeOnly bool, limit, offset int) ([]repository.PhotographyService, int, error) {
	return nil, 0, nil
}
func (r *stubServiceRepo) Create(ctx context.Context, s repository.PhotographyService) (repository.PhotographyService, error) {
	s.ID = "11111111-1111-1111-1111-111111111111"
	return s, nil
}
func (r *stubServiceRepo) Update(ctx context.Context, s repository.PhotographyService) (repository.PhotographyService, error) {
	return s, nil
}
func (r *stubServiceRepo) Delete(ctx context.Context, id string) error { return nil }

type stubWorkflowRepo struct{}

func (r *stubWorkflowRepo) List(ctx context.Context, limit, offset int) ([]repository.WorkflowStep, int, error) {
	return nil, 0, nil
}
func (r *stubWorkflowRepo) Create(ctx context.Context, w repository.WorkflowStep) (repository.WorkflowStep, error) {
	w.ID = "11111111-1111-1111-1111-111111111111"
	return w, nil
}
func (r *stubWorkflowRepo) Update(ctx context.Context, w repository.WorkflowStep) (repository.WorkflowStep, error) {
	return w, nil
}
func (r *stubWorkflowRepo) Delete(ctx context.Context, id string) error { return nil }

func TestProfileServiceLifecycleAndCleanup(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	oldKey := "profile/old-photo.png"
	repo := &stubProfileRepo{
		row: &repository.PersonalInformation{
			BrandName:             "Brian",
			FullName:              "Brian Chandra",
			Bio:                   "Wedding photographer",
			Email:                 "brian@example.com",
			ProfileImageObjectKey: &oldKey,
		},
	}
	store := newStubObjectStore()
	svc, err := service.NewProfileService(repo, store, logger)
	if err != nil {
		t.Fatalf("NewProfileService() error: %v", err)
	}

	// Replace image deletes old object and signs new one.
	pngBytes := encodeTestPNG(t, 100, 90)
	resp, err := svc.Upsert(context.Background(), service.UpsertProfileInput{
		FullName: "Brian Chandra",
		Bio:      "Updated bio",
		Email:    "brian@example.com",
		Image: &service.ImageUpload{
			Reader:      bytes.NewReader(pngBytes),
			Filename:    "avatar.png",
			ContentType: "image/png",
		},
	})
	if err != nil {
		t.Fatalf("Upsert() error: %v", err)
	}
	if resp.ProfileImageURL == nil || !strings.Contains(*resp.ProfileImageURL, "X-Amz-Signature") {
		t.Errorf("expected presigned ProfileImageURL, got %v", resp.ProfileImageURL)
	}
	if resp.ProfileImageWidth == nil || *resp.ProfileImageWidth != 100 || resp.ProfileImageHeight == nil || *resp.ProfileImageHeight != 90 {
		t.Errorf("unexpected dimensions: %v x %v", resp.ProfileImageWidth, resp.ProfileImageHeight)
	}
	if len(store.deleted) != 1 || store.deleted[0] != oldKey {
		t.Errorf("expected old profile key %q to be deleted, deleted=%v", oldKey, store.deleted)
	}

	// DB failure rolls back newly uploaded image.
	repo.upsertErr = errors.New("db error")
	store.deleted = nil
	_, err = svc.Upsert(context.Background(), service.UpsertProfileInput{
		FullName: "Brian Chandra",
		Bio:      "Updated bio",
		Email:    "brian@example.com",
		Image: &service.ImageUpload{
			Reader:      bytes.NewReader(pngBytes),
			Filename:    "avatar2.png",
			ContentType: "image/png",
		},
	})
	if err == nil {
		t.Fatal("expected error on DB upsert failure")
	}
	if len(store.deleted) != 1 || !strings.HasPrefix(store.deleted[0], "profile/") {
		t.Errorf("expected newly uploaded key to be rolled back, deleted=%v", store.deleted)
	}

	// Validation error on bad email/social URL.
	repo.upsertErr = nil
	badURL := "javascript:alert(1)"
	_, err = svc.Upsert(context.Background(), service.UpsertProfileInput{
		FullName:     "Brian",
		Bio:          "Bio",
		Email:        "not-an-email",
		InstagramURL: &badURL,
	})
	var valErr service.ValidationError
	if !errors.As(err, &valErr) {
		t.Errorf("expected ValidationError, got %v", err)
	}
}

func TestGearServiceLifecycleAndCleanup(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	repo := &stubGearRepo{}
	store := newStubObjectStore()
	svc, err := service.NewGearService(repo, store, logger)
	if err != nil {
		t.Fatalf("NewGearService() error: %v", err)
	}

	pngBytes := encodeTestPNG(t, 200, 150)
	created, err := svc.Create(context.Background(), service.GearInput{
		Title: "Sony A7 IV",
		Image: &service.ImageUpload{
			Reader:      bytes.NewReader(pngBytes),
			Filename:    "a7iv.png",
			ContentType: "image/png",
		},
	})
	if err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if !strings.Contains(created.ImageURL, "X-Amz-Signature") {
		t.Errorf("expected presigned ImageURL, got %q", created.ImageURL)
	}

	firstKey := repo.items[0].ImageObjectKey

	// Update with replacement image deletes old object.
	jpegBytes := encodeTestJPEG(t, 160, 120)
	updated, err := svc.Update(context.Background(), created.ID, service.GearInput{
		Title: "Sony A7R V",
		Image: &service.ImageUpload{
			Reader:      bytes.NewReader(jpegBytes),
			Filename:    "a7rv.jpg",
			ContentType: "image/jpeg",
		},
	})
	if err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	if updated.Title != "Sony A7R V" {
		t.Errorf("updated title = %q, want Sony A7R V", updated.Title)
	}
	if len(store.deleted) != 1 || store.deleted[0] != firstKey {
		t.Errorf("expected old gear key %q deleted, got %v", firstKey, store.deleted)
	}

	secondKey := repo.items[0].ImageObjectKey
	store.deleted = nil

	// Delete removes DB record and storage object.
	if err := svc.Delete(context.Background(), created.ID); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if len(store.deleted) != 1 || store.deleted[0] != secondKey {
		t.Errorf("expected gear key %q deleted on record removal, got %v", secondKey, store.deleted)
	}

	// Create DB failure cleans up uploaded object.
	repo.createErr = errors.New("insert failed")
	store.deleted = nil
	_, err = svc.Create(context.Background(), service.GearInput{
		Title: "Lens 35mm",
		Image: &service.ImageUpload{
			Reader:      bytes.NewReader(pngBytes),
			Filename:    "lens.png",
			ContentType: "image/png",
		},
	})
	if err == nil {
		t.Fatal("expected Create error on DB failure")
	}
	if len(store.deleted) != 1 {
		t.Errorf("expected uploaded gear image rollback deletion, got %v", store.deleted)
	}
}

func TestCatalogServicesValidation(t *testing.T) {
	advSvc, _ := service.NewAdvantageService(&stubAdvantageRepo{})
	if err := advSvc.Reorder(context.Background(), []service.AdvantageReorderInput{
		{ID: "11111111-1111-1111-1111-111111111111", SortOrder: 1},
		{ID: "11111111-1111-1111-1111-111111111111", SortOrder: 2},
	}); err == nil {
		t.Error("expected duplicate ID reorder validation error")
	}

	photoSvc, _ := service.NewPhotographyServiceManager(&stubServiceRepo{})
	if _, err := photoSvc.Create(context.Background(), service.PhotographyServiceInput{
		Title:       "",
		Description: "desc",
	}); err == nil {
		t.Error("expected empty title validation error")
	}

	wfSvc, _ := service.NewWorkflowService(&stubWorkflowRepo{})
	if _, err := wfSvc.Create(context.Background(), service.WorkflowStepInput{
		StepNumber:  0,
		Title:       "Step",
		Description: "desc",
	}); err == nil {
		t.Error("expected step_number < 1 validation error")
	}
}

func TestProfileAndGearServicesAcceptPreuploadedObjectKey(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	store := newStubObjectStore()

	profileRepo := &stubProfileRepo{}
	profileSvc, _ := service.NewProfileService(profileRepo, store, logger)
	profileKey1 := "profile/avatar1.webp"
	profileKey2 := "profile/avatar2.webp"
	w, h := 800, 800

	p1, err := profileSvc.Upsert(context.Background(), service.UpsertProfileInput{
		FullName:              "Brian Chandra",
		Bio:                   "Photographer",
		Email:                 "brian@example.com",
		ProfileImageObjectKey: &profileKey1,
		ProfileImageWidth:     &w,
		ProfileImageHeight:    &h,
	})
	if err != nil {
		t.Fatalf("Profile Upsert with object_key error: %v", err)
	}
	if p1.ProfileImageURL == nil || !strings.Contains(*p1.ProfileImageURL, profileKey1) {
		t.Errorf("unexpected ProfileImageURL: %v", p1.ProfileImageURL)
	}

	if _, err := profileSvc.Upsert(context.Background(), service.UpsertProfileInput{
		FullName:              "Brian Chandra",
		Bio:                   "Photographer",
		Email:                 "brian@example.com",
		ProfileImageObjectKey: &profileKey2,
	}); err != nil {
		t.Fatalf("Profile replacement Upsert error: %v", err)
	}
	if len(store.deleted) != 1 || store.deleted[0] != profileKey1 {
		t.Errorf("expected old profile key %q deleted, got %v", profileKey1, store.deleted)
	}

	gearRepo := &stubGearRepo{}
	gearSvc, _ := service.NewGearService(gearRepo, store, logger)
	gearKey1 := "gears/camera1.webp"
	gearKey2 := "gears/camera2.webp"
	store.deleted = nil

	g1, err := gearSvc.Create(context.Background(), service.GearInput{
		Title:          "Sony A7 IV",
		ImageObjectKey: &gearKey1,
		ImageWidth:     &w,
		ImageHeight:    &h,
	})
	if err != nil {
		t.Fatalf("Gear Create with object_key error: %v", err)
	}
	if !strings.Contains(g1.ImageURL, gearKey1) {
		t.Errorf("unexpected gear ImageURL: %q", g1.ImageURL)
	}

	if _, err := gearSvc.Update(context.Background(), g1.ID, service.GearInput{
		Title:          "Sony A7 IV",
		ImageObjectKey: &gearKey2,
	}); err != nil {
		t.Fatalf("Gear Update with replacement object_key error: %v", err)
	}
	if len(store.deleted) != 1 || store.deleted[0] != gearKey1 {
		t.Errorf("expected old gear key %q deleted, got %v", gearKey1, store.deleted)
	}
}
