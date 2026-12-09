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
	gears     []repository.Gear
	gearItems []repository.GearItem
	createErr error
	updateErr error
}

func (r *stubGearRepo) List(ctx context.Context, activeOnly bool, limit, offset int) ([]repository.Gear, int, error) {
	out := make([]repository.Gear, 0, len(r.gears))
	for _, g := range r.gears {
		if activeOnly && !g.IsActive {
			continue
		}
		out = append(out, g)
	}
	return out, len(out), nil
}

func (r *stubGearRepo) GetByID(ctx context.Context, id string) (repository.Gear, error) {
	for _, g := range r.gears {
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
	r.gears = append(r.gears, g)
	return g, nil
}

func (r *stubGearRepo) Update(ctx context.Context, g repository.Gear) (repository.Gear, error) {
	if r.updateErr != nil {
		return repository.Gear{}, r.updateErr
	}
	for i, cur := range r.gears {
		if cur.ID == g.ID {
			g.CreatedAt = cur.CreatedAt
			g.UpdatedAt = time.Now().UTC()
			r.gears[i] = g
			return g, nil
		}
	}
	return repository.Gear{}, repository.ErrNotFound
}

func (r *stubGearRepo) DeleteWithMediaKeys(ctx context.Context, id string) ([]string, error) {
	found := false
	for i, cur := range r.gears {
		if cur.ID == id {
			r.gears = append(r.gears[:i], r.gears[i+1:]...)
			found = true
			break
		}
	}
	if !found {
		return nil, repository.ErrNotFound
	}

	keys := make([]string, 0)
	remaining := make([]repository.GearItem, 0, len(r.gearItems))
	for _, item := range r.gearItems {
		if item.GearID == id {
			keys = append(keys, item.ImageObjectKey)
			continue
		}
		remaining = append(remaining, item)
	}
	r.gearItems = remaining
	return keys, nil
}

func (r *stubGearRepo) ListItemsByGearIDs(ctx context.Context, gearIDs []string, activeOnly bool) (map[string][]repository.GearItem, error) {
	allowed := make(map[string]struct{}, len(gearIDs))
	for _, id := range gearIDs {
		allowed[id] = struct{}{}
	}
	grouped := make(map[string][]repository.GearItem, len(gearIDs))
	for _, item := range r.gearItems {
		if _, ok := allowed[item.GearID]; !ok {
			continue
		}
		if activeOnly && !item.IsActive {
			continue
		}
		grouped[item.GearID] = append(grouped[item.GearID], item)
	}
	return grouped, nil
}

func (r *stubGearRepo) GetItemByID(ctx context.Context, gearID, itemID string) (repository.GearItem, error) {
	for _, item := range r.gearItems {
		if item.GearID == gearID && item.ID == itemID {
			return item, nil
		}
	}
	return repository.GearItem{}, repository.ErrNotFound
}

func (r *stubGearRepo) CreateItem(ctx context.Context, item repository.GearItem) (repository.GearItem, error) {
	if r.createErr != nil {
		return repository.GearItem{}, r.createErr
	}
	item.ID = "22222222-2222-4222-8222-22222222222" + string(rune('1'+len(r.gearItems)))
	item.CreatedAt = time.Now().UTC()
	item.UpdatedAt = item.CreatedAt
	r.gearItems = append(r.gearItems, item)
	return item, nil
}

func (r *stubGearRepo) UpdateItem(ctx context.Context, item repository.GearItem) (repository.GearItem, error) {
	if r.updateErr != nil {
		return repository.GearItem{}, r.updateErr
	}
	for i, cur := range r.gearItems {
		if cur.GearID == item.GearID && cur.ID == item.ID {
			item.CreatedAt = cur.CreatedAt
			item.UpdatedAt = time.Now().UTC()
			r.gearItems[i] = item
			return item, nil
		}
	}
	return repository.GearItem{}, repository.ErrNotFound
}

func (r *stubGearRepo) DeleteItem(ctx context.Context, gearID, itemID string) (string, error) {
	for i, cur := range r.gearItems {
		if cur.GearID == gearID && cur.ID == itemID {
			r.gearItems = append(r.gearItems[:i], r.gearItems[i+1:]...)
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
	taglineAdmin := "  Senior Studio Photographer  "
	resp, err := svc.Upsert(context.Background(), service.UpsertProfileInput{
		FullName:     "Brian Chandra",
		TaglineAdmin: &taglineAdmin,
		Bio:          "Updated bio",
		Email:        "brian@example.com",
		Image: &service.ImageUpload{
			Reader:      bytes.NewReader(pngBytes),
			Filename:    "avatar.png",
			ContentType: "image/png",
		},
	})
	if err != nil {
		t.Fatalf("Upsert() error: %v", err)
	}
	if resp.TaglineAdmin == nil || *resp.TaglineAdmin != "Senior Studio Photographer" {
		t.Errorf("expected trimmed TaglineAdmin, got %v", resp.TaglineAdmin)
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

	// Create parent gear category.
	category, err := svc.Create(context.Background(), service.GearInput{
		Title: "Camera",
	})
	if err != nil {
		t.Fatalf("Create() gear category error: %v", err)
	}
	if category.Title != "Camera" || category.Items == nil || len(category.Items) != 0 {
		t.Fatalf("unexpected created category: %+v", category)
	}

	// Create multiple child gear items under the category.
	pngBytes := encodeTestPNG(t, 200, 150)
	item1, err := svc.CreateItem(context.Background(), category.ID, service.GearItemInput{
		Name: "Sony A7 III",
		Image: &service.ImageUpload{
			Reader:      bytes.NewReader(pngBytes),
			Filename:    "a7iii.png",
			ContentType: "image/png",
		},
	})
	if err != nil {
		t.Fatalf("CreateItem(1) error: %v", err)
	}
	if !strings.Contains(item1.ImageURL, "X-Amz-Signature") || item1.GearID != category.ID {
		t.Errorf("expected presigned ImageURL and matching GearID, got %+v", item1)
	}

	item2, err := svc.CreateItem(context.Background(), category.ID, service.GearItemInput{
		Name: "DJI Osmo Pocket 4",
		Image: &service.ImageUpload{
			Reader:      bytes.NewReader(pngBytes),
			Filename:    "osmo.png",
			ContentType: "image/png",
		},
	})
	if err != nil {
		t.Fatalf("CreateItem(2) error: %v", err)
	}

	firstItem1Key := repo.gearItems[0].ImageObjectKey
	item2Key := repo.gearItems[1].ImageObjectKey

	// List returns parent categories with nested signed child items.
	listed, total, err := svc.List(context.Background(), true, 10, 0)
	if err != nil {
		t.Fatalf("List() error: %v", err)
	}
	if total != 1 || len(listed) != 1 || len(listed[0].Items) != 2 {
		t.Fatalf("expected 1 category with 2 items, got total=%d listed=%+v", total, listed)
	}

	// Update child item with replacement image deletes old object.
	jpegBytes := encodeTestJPEG(t, 160, 120)
	updatedItem1, err := svc.UpdateItem(context.Background(), category.ID, item1.ID, service.GearItemInput{
		Name: "Sony A7R V",
		Image: &service.ImageUpload{
			Reader:      bytes.NewReader(jpegBytes),
			Filename:    "a7rv.jpg",
			ContentType: "image/jpeg",
		},
	})
	if err != nil {
		t.Fatalf("UpdateItem() error: %v", err)
	}
	if updatedItem1.Name != "Sony A7R V" {
		t.Errorf("updated name = %q, want Sony A7R V", updatedItem1.Name)
	}
	if len(store.deleted) != 1 || store.deleted[0] != firstItem1Key {
		t.Errorf("expected old gear item key %q deleted, got %v", firstItem1Key, store.deleted)
	}

	secondItem1Key := repo.gearItems[0].ImageObjectKey
	store.deleted = nil

	// Delete single child item removes DB row and its image object.
	if err := svc.DeleteItem(context.Background(), category.ID, item2.ID); err != nil {
		t.Fatalf("DeleteItem() error: %v", err)
	}
	if len(store.deleted) != 1 || store.deleted[0] != item2Key {
		t.Errorf("expected gear item key %q deleted on item removal, got %v", item2Key, store.deleted)
	}

	// Delete parent category cascades and cleans up all remaining child item keys.
	store.deleted = nil
	if err := svc.Delete(context.Background(), category.ID); err != nil {
		t.Fatalf("Delete() parent gear error: %v", err)
	}
	if len(store.deleted) != 1 || store.deleted[0] != secondItem1Key {
		t.Errorf("expected remaining child gear item key %q deleted on parent removal, got %v", secondItem1Key, store.deleted)
	}

	// CreateItem DB failure rolls back uploaded object.
	cat2, err := svc.Create(context.Background(), service.GearInput{Title: "Lens"})
	if err != nil {
		t.Fatalf("Create() second category error: %v", err)
	}
	repo.createErr = errors.New("insert failed")
	store.deleted = nil
	_, err = svc.CreateItem(context.Background(), cat2.ID, service.GearItemInput{
		Name: "Lens 35mm",
		Image: &service.ImageUpload{
			Reader:      bytes.NewReader(pngBytes),
			Filename:    "lens.png",
			ContentType: "image/png",
		},
	})
	if err == nil {
		t.Fatal("expected CreateItem error on DB failure")
	}
	if len(store.deleted) != 1 {
		t.Errorf("expected uploaded gear item image rollback deletion, got %v", store.deleted)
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
	gearKey1 := "gears/11111111-1111-1111-1111-111111111111/items/camera1.webp"
	gearKey2 := "gears/11111111-1111-1111-1111-111111111111/items/camera2.webp"
	store.deleted = nil

	gCategory, err := gearSvc.Create(context.Background(), service.GearInput{
		Title: "Camera",
	})
	if err != nil {
		t.Fatalf("Gear Create error: %v", err)
	}

	item1, err := gearSvc.CreateItem(context.Background(), gCategory.ID, service.GearItemInput{
		Name:           "Sony A7 IV",
		ImageObjectKey: &gearKey1,
		ImageWidth:     &w,
		ImageHeight:    &h,
	})
	if err != nil {
		t.Fatalf("Gear CreateItem with object_key error: %v", err)
	}
	if !strings.Contains(item1.ImageURL, gearKey1) {
		t.Errorf("unexpected gear item ImageURL: %q", item1.ImageURL)
	}

	if _, err := gearSvc.UpdateItem(context.Background(), gCategory.ID, item1.ID, service.GearItemInput{
		Name:           "Sony A7 IV",
		ImageObjectKey: &gearKey2,
	}); err != nil {
		t.Fatalf("Gear UpdateItem with replacement object_key error: %v", err)
	}
	if len(store.deleted) != 1 || store.deleted[0] != gearKey1 {
		t.Errorf("expected old gear item key %q deleted, got %v", gearKey1, store.deleted)
	}
}
