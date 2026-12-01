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

type stubProjectRepo struct {
	projects  map[string]repository.Project
	images    map[string][]repository.ProjectImage
	createErr error
	updateErr error
	batchErr  error
	deleteErr error
}

func newStubProjectRepo() *stubProjectRepo {
	return &stubProjectRepo{
		projects: make(map[string]repository.Project),
		images:   make(map[string][]repository.ProjectImage),
	}
}

func (r *stubProjectRepo) List(ctx context.Context, filter repository.ProjectListFilter) ([]repository.Project, int, error) {
	var out []repository.Project
	for _, p := range r.projects {
		if filter.PublishedOnly && !p.IsPublished {
			continue
		}
		if filter.FeaturedOnly != nil && p.IsFeatured != *filter.FeaturedOnly {
			continue
		}
		out = append(out, p)
	}
	return out, len(out), nil
}

func (r *stubProjectRepo) GetBySlug(ctx context.Context, slug string, publishedOnly bool) (repository.Project, error) {
	for _, p := range r.projects {
		if p.Slug == slug && (!publishedOnly || p.IsPublished) {
			return p, nil
		}
	}
	return repository.Project{}, repository.ErrNotFound
}

func (r *stubProjectRepo) GetByID(ctx context.Context, id string) (repository.Project, error) {
	p, ok := r.projects[id]
	if !ok {
		return repository.Project{}, repository.ErrNotFound
	}
	return p, nil
}

func (r *stubProjectRepo) SlugExists(ctx context.Context, slug, excludeID string) (bool, error) {
	for _, p := range r.projects {
		if p.Slug == slug && p.ID != excludeID {
			return true, nil
		}
	}
	return false, nil
}

func (r *stubProjectRepo) Create(ctx context.Context, p repository.Project) (repository.Project, error) {
	if r.createErr != nil {
		return repository.Project{}, r.createErr
	}
	p.CreatedAt = time.Now().UTC()
	p.UpdatedAt = p.CreatedAt
	r.projects[p.ID] = p
	return p, nil
}

func (r *stubProjectRepo) Update(ctx context.Context, p repository.Project) (repository.Project, error) {
	if r.updateErr != nil {
		return repository.Project{}, r.updateErr
	}
	cur, ok := r.projects[p.ID]
	if !ok {
		return repository.Project{}, repository.ErrNotFound
	}
	p.CreatedAt = cur.CreatedAt
	p.UpdatedAt = time.Now().UTC()
	r.projects[p.ID] = p
	return p, nil
}

func (r *stubProjectRepo) DeleteWithMediaKeys(ctx context.Context, id string) (repository.DeletedProjectMedia, error) {
	if r.deleteErr != nil {
		return repository.DeletedProjectMedia{}, r.deleteErr
	}
	p, ok := r.projects[id]
	if !ok {
		return repository.DeletedProjectMedia{}, repository.ErrNotFound
	}
	var galleryKeys []string
	for _, img := range r.images[id] {
		galleryKeys = append(galleryKeys, img.ImageObjectKey)
	}
	delete(r.projects, id)
	delete(r.images, id)
	return repository.DeletedProjectMedia{
		CoverImageObjectKey:    p.CoverImageObjectKey,
		VideoObjectKey:         p.VideoObjectKey,
		GalleryImageObjectKeys: galleryKeys,
	}, nil
}

func (r *stubProjectRepo) ListImagesByProjectID(ctx context.Context, projectID string) ([]repository.ProjectImage, error) {
	return r.images[projectID], nil
}

func (r *stubProjectRepo) GetImageByID(ctx context.Context, projectID, imageID string) (repository.ProjectImage, error) {
	for _, img := range r.images[projectID] {
		if img.ID == imageID {
			return img, nil
		}
	}
	return repository.ProjectImage{}, repository.ErrNotFound
}

func (r *stubProjectRepo) BatchCreateImages(ctx context.Context, projectID string, images []repository.ProjectImage) ([]repository.ProjectImage, error) {
	if r.batchErr != nil {
		return nil, r.batchErr
	}
	var created []repository.ProjectImage
	for i, img := range images {
		img.ID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa" + string(rune('1'+i))
		img.CreatedAt = time.Now().UTC()
		created = append(created, img)
	}
	r.images[projectID] = append(r.images[projectID], created...)
	return created, nil
}

func (r *stubProjectRepo) UpdateImage(ctx context.Context, img repository.ProjectImage) (repository.ProjectImage, error) {
	imgs := r.images[img.ProjectID]
	for i, cur := range imgs {
		if cur.ID == img.ID {
			imgs[i] = img
			r.images[img.ProjectID] = imgs
			return img, nil
		}
	}
	return repository.ProjectImage{}, repository.ErrNotFound
}

func (r *stubProjectRepo) DeleteImage(ctx context.Context, projectID, imageID string) (string, error) {
	imgs := r.images[projectID]
	for i, cur := range imgs {
		if cur.ID == imageID {
			r.images[projectID] = append(imgs[:i], imgs[i+1:]...)
			return cur.ImageObjectKey, nil
		}
	}
	return "", repository.ErrNotFound
}

func TestSlugify(t *testing.T) {
	tests := []struct {
		raw  string
		want string
	}{
		{raw: "Bali Cliffside Wedding 2026!", want: "bali-cliffside-wedding-2026"},
		{raw: "  Andi & Maya's   Engagement  ", want: "andi-mayas-engagement"},
		{raw: "___Corporate_Gala/Night___", want: "corporate-gala-night"},
		{raw: "!!!", want: ""},
	}

	for _, tc := range tests {
		if got := service.Slugify(tc.raw); got != tc.want {
			t.Errorf("Slugify(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestProjectServiceSlugGenerationAndConflict(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	repo := newStubProjectRepo()
	store := newStubObjectStore()
	svc, err := service.NewProjectService(repo, store, logger)
	if err != nil {
		t.Fatalf("NewProjectService: %v", err)
	}

	p1, err := svc.Create(context.Background(), service.CreateProjectInput{Title: "Jakarta Intimate Wedding"})
	if err != nil {
		t.Fatalf("Create p1: %v", err)
	}
	if p1.Slug != "jakarta-intimate-wedding" {
		t.Fatalf("p1.Slug = %q, want jakarta-intimate-wedding", p1.Slug)
	}

	// Same title auto-generates unique suffix -2.
	p2, err := svc.Create(context.Background(), service.CreateProjectInput{Title: "Jakarta Intimate Wedding"})
	if err != nil {
		t.Fatalf("Create p2: %v", err)
	}
	if p2.Slug != "jakarta-intimate-wedding-2" {
		t.Fatalf("p2.Slug = %q, want jakarta-intimate-wedding-2", p2.Slug)
	}

	// Explicit duplicate slug returns ErrConflict.
	dupSlug := "jakarta-intimate-wedding"
	_, err = svc.Create(context.Background(), service.CreateProjectInput{
		Title: "Another Wedding",
		Slug:  &dupSlug,
	})
	if !errors.Is(err, service.ErrConflict) {
		t.Fatalf("expected ErrConflict, got %v", err)
	}
}

func TestProjectServiceMediaValidationKeysPresignedAndCleanup(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	repo := newStubProjectRepo()
	store := newStubObjectStore()
	svc, err := service.NewProjectService(repo, store, logger)
	if err != nil {
		t.Fatalf("NewProjectService: %v", err)
	}

	pngCover := encodeTestPNG(t, 800, 600)
	mp4Video := makeMP4Bytes("mp42", 2048)

	// 1. Oversized video > 5 MB is rejected BEFORE uploading cover or video.
	oversizedVideo := makeMP4Bytes("isom", int(service.MaxVideoSizeBytes)+1)
	_, err = svc.Create(context.Background(), service.CreateProjectInput{
		Title: "Oversized Video Test",
		CoverImage: &service.ImageUpload{
			Reader:      bytes.NewReader(pngCover),
			Filename:    "cover.png",
			ContentType: "image/png",
		},
		Video: &service.VideoUpload{
			Reader:      bytes.NewReader(oversizedVideo),
			Filename:    "huge.mp4",
			ContentType: "video/mp4",
		},
	})
	if !errors.Is(err, service.ErrVideoTooLarge) {
		t.Fatalf("expected ErrVideoTooLarge, got %v", err)
	}
	if len(store.uploaded) != 0 {
		t.Fatalf("expected zero uploads when video exceeds 5 MB, uploaded=%v", len(store.uploaded))
	}

	// 2. Valid create stores structured keys and defaults cover_has_watermark = true.
	created, err := svc.Create(context.Background(), service.CreateProjectInput{
		Title: "Ubud Garden Wedding",
		CoverImage: &service.ImageUpload{
			Reader:      bytes.NewReader(pngCover),
			Filename:    "cover.png",
			ContentType: "image/png",
		},
		Video: &service.VideoUpload{
			Reader:      bytes.NewReader(mp4Video),
			Filename:    "highlight.mp4",
			ContentType: "video/mp4",
		},
	})
	if err != nil {
		t.Fatalf("Create valid project: %v", err)
	}
	if !created.CoverHasWatermark {
		t.Error("expected CoverHasWatermark default true")
	}
	if created.CoverImageURL == nil || !strings.Contains(*created.CoverImageURL, "/projects/"+created.ID+"/cover/") {
		t.Errorf("unexpected CoverImageURL: %v", created.CoverImageURL)
	}
	if created.VideoURL == nil || !strings.Contains(*created.VideoURL, "/projects/"+created.ID+"/video/") {
		t.Errorf("unexpected VideoURL: %v", created.VideoURL)
	}

	storedProj := repo.projects[created.ID]
	oldCoverKey := *storedProj.CoverImageObjectKey
	oldVideoKey := *storedProj.VideoObjectKey

	// 3. Add multiple gallery images under projects/{id}/gallery/{uuid}.webp.
	webpImg := encodeTestLossyWebP(640, 480)
	addedImgs, err := svc.AddImages(context.Background(), created.ID, []service.AddProjectImageInput{
		{
			Image: &service.ImageUpload{
				Reader:      bytes.NewReader(webpImg),
				Filename:    "ceremony.webp",
				ContentType: "image/webp",
			},
			SortOrder: 1,
		},
		{
			Image: &service.ImageUpload{
				Reader:      bytes.NewReader(pngCover),
				Filename:    "reception.png",
				ContentType: "image/png",
			},
			SortOrder: 2,
		},
	})
	if err != nil {
		t.Fatalf("AddImages: %v", err)
	}
	if len(addedImgs) != 2 {
		t.Fatalf("expected 2 gallery images, got %d", len(addedImgs))
	}
	if !strings.Contains(addedImgs[0].ImageURL, "/projects/"+created.ID+"/gallery/") || !addedImgs[0].HasWatermark {
		t.Errorf("unexpected gallery image DTO: %+v", addedImgs[0])
	}

	// 4. GetAdminByID returns project + presigned gallery images, while ListPublic hides video and gallery.
	detail, err := svc.GetAdminByID(context.Background(), created.ID)
	if err != nil {
		t.Fatalf("GetAdminByID: %v", err)
	}
	if len(detail.Images) != 2 {
		t.Fatalf("expected 2 images in detail, got %d", len(detail.Images))
	}

	publicCards, totalPublic, err := svc.ListPublic(context.Background(), nil, 10, 0)
	if err != nil {
		t.Fatalf("ListPublic: %v", err)
	}
	if totalPublic != 1 || len(publicCards) != 1 || publicCards[0].CoverImageURL == nil {
		t.Fatalf("unexpected ListPublic output: total=%d cards=%+v", totalPublic, publicCards)
	}

	// 5. Update replaces cover & video and deletes old cover & video keys.
	store.deleted = nil
	newJPEG := encodeTestJPEG(t, 400, 300)
	newWebM := makeWebMBytes(1024)
	_, err = svc.Update(context.Background(), created.ID, service.UpdateProjectInput{
		Title: "Ubud Garden Wedding (Edited)",
		CoverImage: &service.ImageUpload{
			Reader:      bytes.NewReader(newJPEG),
			Filename:    "new-cover.jpg",
			ContentType: "image/jpeg",
		},
		Video: &service.VideoUpload{
			Reader:      bytes.NewReader(newWebM),
			Filename:    "new-video.webm",
			ContentType: "video/webm",
		},
	})
	if err != nil {
		t.Fatalf("Update project: %v", err)
	}
	if len(store.deleted) != 2 {
		t.Fatalf("expected old cover and old video deleted (2 keys), got %v", store.deleted)
	}
	deletedSet := map[string]bool{store.deleted[0]: true, store.deleted[1]: true}
	if !deletedSet[oldCoverKey] || !deletedSet[oldVideoKey] {
		t.Errorf("expected %q and %q in deleted keys, got %v", oldCoverKey, oldVideoKey, store.deleted)
	}

	// 6. Delete project cleans up replacement cover, replacement video, and all gallery images.
	updatedProj := repo.projects[created.ID]
	expectedCascade := map[string]bool{
		*updatedProj.CoverImageObjectKey:          true,
		*updatedProj.VideoObjectKey:               true,
		repo.images[created.ID][0].ImageObjectKey: true,
		repo.images[created.ID][1].ImageObjectKey: true,
	}
	store.deleted = nil

	if err := svc.Delete(context.Background(), created.ID); err != nil {
		t.Fatalf("Delete project: %v", err)
	}
	if len(store.deleted) != 4 {
		t.Fatalf("expected 4 deleted objects (cover + video + 2 gallery), got %v", store.deleted)
	}
	for _, k := range store.deleted {
		if !expectedCascade[k] {
			t.Errorf("unexpected deleted key: %q", k)
		}
	}
}

func TestProjectServiceRollbackOnDBFailure(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	repo := newStubProjectRepo()
	repo.createErr = errors.New("db insert failure")
	store := newStubObjectStore()
	svc, err := service.NewProjectService(repo, store, logger)
	if err != nil {
		t.Fatalf("NewProjectService: %v", err)
	}

	pngCover := encodeTestPNG(t, 200, 200)
	mp4Video := makeMP4Bytes("mp42", 1024)

	_, err = svc.Create(context.Background(), service.CreateProjectInput{
		Title: "Rollback Test",
		CoverImage: &service.ImageUpload{
			Reader:      bytes.NewReader(pngCover),
			Filename:    "cover.png",
			ContentType: "image/png",
		},
		Video: &service.VideoUpload{
			Reader:      bytes.NewReader(mp4Video),
			Filename:    "teaser.mp4",
			ContentType: "video/mp4",
		},
	})
	if err == nil {
		t.Fatal("expected DB error on Create")
	}
	if len(store.deleted) != 2 || len(store.uploaded) != 0 {
		t.Errorf("expected both uploaded objects rolled back, deleted=%v remaining=%d", store.deleted, len(store.uploaded))
	}
}

func TestProjectServicePreuploadedObjectKeysAndValidation(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	repo := newStubProjectRepo()
	store := newStubObjectStore()
	svc, err := service.NewProjectService(repo, store, logger)
	if err != nil {
		t.Fatalf("NewProjectService: %v", err)
	}

	coverKey1 := "projects/11111111-1111-4111-8111-111111111111/cover/a.webp"
	videoKey1 := "projects/11111111-1111-4111-8111-111111111111/video/a.mp4"
	videoSize := int64(4800000)
	videoMime := "video/mp4"
	cw, ch := 1920, 1080

	created, err := svc.Create(context.Background(), service.CreateProjectInput{
		Title:               "Direct Upload Project",
		CoverImageObjectKey: &coverKey1,
		CoverImageWidth:     &cw,
		CoverImageHeight:    &ch,
		VideoObjectKey:      &videoKey1,
		VideoSizeBytes:      &videoSize,
		VideoMimeType:       &videoMime,
	})
	if err != nil {
		t.Fatalf("Create with preuploaded keys error: %v", err)
	}
	if created.CoverImageURL == nil || !strings.Contains(*created.CoverImageURL, coverKey1) {
		t.Errorf("expected signed cover URL for %s, got %v", coverKey1, created.CoverImageURL)
	}
	if created.VideoURL == nil || !strings.Contains(*created.VideoURL, videoKey1) {
		t.Errorf("expected signed video URL for %s, got %v", videoKey1, created.VideoURL)
	}

	// Reject oversized preuploaded video > 5 MB.
	oversized := service.MaxVideoSizeBytes + 1
	if _, err := svc.Create(context.Background(), service.CreateProjectInput{
		Title:          "Oversized Direct Video",
		VideoObjectKey: &videoKey1,
		VideoSizeBytes: &oversized,
	}); !errors.Is(err, service.ErrVideoTooLarge) {
		t.Fatalf("expected ErrVideoTooLarge, got %v", err)
	}

	// Reject wrong key prefix.
	badPrefix := "gears/wrong.webp"
	var valErr service.ValidationError
	if _, err := svc.Create(context.Background(), service.CreateProjectInput{
		Title:               "Bad Prefix",
		CoverImageObjectKey: &badPrefix,
	}); !errors.As(err, &valErr) {
		t.Fatalf("expected ValidationError for wrong prefix, got %v", err)
	}

	// Replace cover via object_key cleans up old cover.
	coverKey2 := "projects/11111111-1111-4111-8111-111111111111/cover/b.webp"
	if _, err := svc.Update(context.Background(), created.ID, service.UpdateProjectInput{
		Title:               "Direct Upload Project Updated",
		CoverImageObjectKey: &coverKey2,
	}); err != nil {
		t.Fatalf("Update with replacement cover key error: %v", err)
	}
	if len(store.deleted) != 1 || store.deleted[0] != coverKey1 {
		t.Errorf("expected old cover key %q deleted, got %v", coverKey1, store.deleted)
	}

	// Gallery AddImages via pre-uploaded image_object_key.
	galleryKey := "projects/11111111-1111-4111-8111-111111111111/gallery/g1.webp"
	imgs, err := svc.AddImages(context.Background(), created.ID, []service.AddProjectImageInput{{
		ImageObjectKey: &galleryKey,
		ImageWidth:     &cw,
		ImageHeight:    &ch,
		SortOrder:      1,
	}})
	if err != nil {
		t.Fatalf("AddImages with preuploaded key error: %v", err)
	}
	if len(imgs) != 1 || !strings.Contains(imgs[0].ImageURL, galleryKey) {
		t.Errorf("unexpected gallery response: %+v", imgs)
	}
}
