package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	_ "golang.org/x/image/webp"

	"portfolio-brian-backend/internal/storage"
)

const (
	// MaxImageSizeBytes caps uploaded web-optimized images at 3 MiB.
	MaxImageSizeBytes int64 = 3 * 1024 * 1024
	// MaxImageDimension caps image width and height to prevent pixel-flood payloads.
	MaxImageDimension = 6000
	// MaxVideoSizeBytes caps uploaded project videos at 5 MiB (5,242,880 bytes).
	MaxVideoSizeBytes int64 = 5242880
	// MaxGalleryBatchFiles caps the number of gallery images uploaded in one request.
	MaxGalleryBatchFiles = 20
)

var (
	// ErrInvalidMediaType indicates an unsupported or mismatched media MIME type/extension.
	ErrInvalidMediaType = errors.New("unsupported media type: allowed image/jpeg, image/png, image/webp")
	// ErrMediaTooLarge indicates the uploaded image exceeds the allowed byte limit.
	ErrMediaTooLarge = errors.New("uploaded image exceeds maximum size of 3 MB")
	// ErrInvalidImage indicates empty, corrupted, or out-of-bounds image data.
	ErrInvalidImage = errors.New("invalid image file")
	// ErrVideoTooLarge indicates the uploaded video exceeds 5 MB (5242880 bytes).
	ErrVideoTooLarge = errors.New("uploaded video exceeds maximum size of 5 MB")
	// ErrInvalidVideo indicates empty or malformed video data.
	ErrInvalidVideo = errors.New("invalid video file")
)

// ImageUpload carries raw multipart image input from the HTTP layer to services.
type ImageUpload struct {
	Reader      io.Reader
	Filename    string
	ContentType string
}

// ValidatedImage represents a verified image ready to be persisted to private storage.
type ValidatedImage struct {
	Data        []byte
	Size        int64
	ContentType string
	Extension   string
	Width       int
	Height      int
}

// VideoUpload carries raw multipart video input from the HTTP layer to services.
type VideoUpload struct {
	Reader      io.Reader
	Filename    string
	ContentType string
}

// ValidatedVideo represents a verified video ready to be persisted to private storage.
type ValidatedVideo struct {
	Data        []byte
	Size        int64
	ContentType string
	Extension   string
}

// ValidateImageUpload checks byte limits, magic bytes, extension/Content-Type alignment,
// and decodes image dimensions for JPEG, PNG, and WebP files.
func ValidateImageUpload(r io.Reader, filename, declaredContentType string) (ValidatedImage, error) {
	if r == nil {
		return ValidatedImage{}, ErrInvalidImage
	}

	data, err := io.ReadAll(io.LimitReader(r, MaxImageSizeBytes+1))
	if err != nil {
		return ValidatedImage{}, fmt.Errorf("read uploaded image: %w", err)
	}
	if len(data) == 0 {
		return ValidatedImage{}, ErrInvalidImage
	}
	if int64(len(data)) > MaxImageSizeBytes {
		return ValidatedImage{}, ErrMediaTooLarge
	}

	detectedType, ext, ok := detectAllowedImageType(data)
	if !ok {
		return ValidatedImage{}, ErrInvalidMediaType
	}

	if err := validateFilenameAlignment(filename, detectedType); err != nil {
		return ValidatedImage{}, err
	}
	if err := validateDeclaredContentType(declaredContentType, detectedType); err != nil {
		return ValidatedImage{}, err
	}

	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return ValidatedImage{}, fmt.Errorf("%w: unable to decode image dimensions", ErrInvalidImage)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxImageDimension || cfg.Height > MaxImageDimension {
		return ValidatedImage{}, fmt.Errorf("%w: image dimensions must be between 1x1 and %dx%d", ErrInvalidImage, MaxImageDimension, MaxImageDimension)
	}

	return ValidatedImage{
		Data:        data,
		Size:        int64(len(data)),
		ContentType: detectedType,
		Extension:   ext,
		Width:       cfg.Width,
		Height:      cfg.Height,
	}, nil
}

// ValidateVideoUpload enforces the hard 5 MB server cap, verifies magic bytes for
// video/mp4, video/webm, and video/quicktime, and checks extension/Content-Type alignment.
func ValidateVideoUpload(r io.Reader, filename, declaredContentType string) (ValidatedVideo, error) {
	if r == nil {
		return ValidatedVideo{}, ErrInvalidVideo
	}

	data, err := io.ReadAll(io.LimitReader(r, MaxVideoSizeBytes+1))
	if err != nil {
		return ValidatedVideo{}, fmt.Errorf("read uploaded video: %w", err)
	}
	if len(data) == 0 {
		return ValidatedVideo{}, ErrInvalidVideo
	}
	if int64(len(data)) > MaxVideoSizeBytes {
		return ValidatedVideo{}, ErrVideoTooLarge
	}

	detectedType, ext, ok := detectAllowedVideoType(data)
	if !ok {
		return ValidatedVideo{}, fmt.Errorf("%w: allowed video/mp4, video/webm, video/quicktime", ErrInvalidMediaType)
	}

	if err := validateVideoFilenameAlignment(filename, detectedType); err != nil {
		return ValidatedVideo{}, err
	}
	if err := validateDeclaredContentType(declaredContentType, detectedType); err != nil {
		return ValidatedVideo{}, err
	}

	return ValidatedVideo{
		Data:        data,
		Size:        int64(len(data)),
		ContentType: detectedType,
		Extension:   ext,
	}, nil
}

// GenerateUUIDv4 produces a random RFC 4122 version 4 UUID string.
func GenerateUUIDv4() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate uuid entropy: %w", err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80

	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// GenerateObjectKey generates a random server-owned object key under prefix.
func GenerateObjectKey(prefix, ext string) (string, error) {
	cleanPrefix := strings.Trim(strings.TrimSpace(prefix), "/")
	if cleanPrefix == "" {
		return "", errors.New("object key prefix is required")
	}

	var randBytes [16]byte
	if _, err := rand.Read(randBytes[:]); err != nil {
		return "", fmt.Errorf("generate object key entropy: %w", err)
	}

	return cleanPrefix + "/" + hex.EncodeToString(randBytes[:]) + ext, nil
}

// GenerateProjectObjectKey generates structured keys: projects/{projectID}/{category}/{uuid}{ext}.
func GenerateProjectObjectKey(projectID, category, ext string) (string, error) {
	cleanID := strings.TrimSpace(projectID)
	if !isValidUUID(cleanID) {
		return "", errors.New("invalid project ID for storage key")
	}

	switch category {
	case "cover", "video", "gallery":
	default:
		return "", errors.New("invalid project storage category")
	}

	uid, err := GenerateUUIDv4()
	if err != nil {
		return "", err
	}

	return fmt.Sprintf("projects/%s/%s/%s%s", cleanID, category, uid, ext), nil
}

// GenerateGearItemObjectKey generates structured keys: gears/{gearID}/items/{uuid}{ext}.
func GenerateGearItemObjectKey(gearID, ext string) (string, error) {
	cleanID := strings.TrimSpace(gearID)
	if !isValidUUID(cleanID) {
		return "", errors.New("invalid gear ID for storage key")
	}

	uid, err := GenerateUUIDv4()
	if err != nil {
		return "", err
	}

	return fmt.Sprintf("gears/%s/items/%s%s", cleanID, uid, ext), nil
}

func detectAllowedImageType(data []byte) (contentType string, ext string, ok bool) {
	sniffed := http.DetectContentType(data)

	switch {
	case len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF && sniffed == "image/jpeg":
		return "image/jpeg", ".jpg", true
	case len(data) >= 8 &&
		data[0] == 0x89 && data[1] == 0x50 && data[2] == 0x4E && data[3] == 0x47 &&
		data[4] == 0x0D && data[5] == 0x0A && data[6] == 0x1A && data[7] == 0x0A &&
		sniffed == "image/png":
		return "image/png", ".png", true
	case len(data) >= 12 &&
		string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP" &&
		sniffed == "image/webp":
		return "image/webp", ".webp", true
	default:
		return "", "", false
	}
}

func detectAllowedVideoType(data []byte) (contentType string, ext string, ok bool) {
	// WebM uses EBML header 0x1A 0x45 0xDF 0xA3 with DocType "webm".
	if len(data) >= 16 && data[0] == 0x1A && data[1] == 0x45 && data[2] == 0xDF && data[3] == 0xA3 {
		headerEnd := len(data)
		if headerEnd > 128 {
			headerEnd = 128
		}
		if bytes.Contains(bytes.ToLower(data[:headerEnd]), []byte("webm")) {
			return "video/webm", ".webm", true
		}
	}

	// ISO Base Media File Format (MP4 / QuickTime MOV): box type "ftyp" at byte offset 4.
	if len(data) >= 12 && string(data[4:8]) == "ftyp" {
		majorBrand := string(data[8:12])
		if majorBrand == "qt  " {
			return "video/quicktime", ".mov", true
		}

		// Check major brand and compatible brands inside the ftyp box.
		boxSize := int(uint32(data[0])<<24 | uint32(data[1])<<16 | uint32(data[2])<<8 | uint32(data[3]))
		if boxSize > len(data) {
			boxSize = len(data)
		}
		if boxSize > 128 {
			boxSize = 128
		}

		mp4Brands := []string{"isom", "iso2", "iso3", "iso4", "iso5", "iso6", "mp41", "mp42", "avc1", "M4V ", "dash", "f4v "}
		if containsBrand(majorBrand, mp4Brands) {
			return "video/mp4", ".mp4", true
		}
		for off := 16; off+4 <= boxSize; off += 4 {
			if containsBrand(string(data[off:off+4]), mp4Brands) {
				return "video/mp4", ".mp4", true
			}
		}
	}

	return "", "", false
}

func containsBrand(brand string, allowed []string) bool {
	for _, b := range allowed {
		if brand == b {
			return true
		}
	}
	return false
}

func validateFilenameAlignment(filename, detectedType string) error {
	ext := strings.ToLower(strings.TrimSpace(filepath.Ext(filename)))
	if ext == "" {
		return nil
	}

	switch detectedType {
	case "image/jpeg":
		if ext == ".jpg" || ext == ".jpeg" {
			return nil
		}
	case "image/png":
		if ext == ".png" {
			return nil
		}
	case "image/webp":
		if ext == ".webp" {
			return nil
		}
	}

	return fmt.Errorf("%w: file extension does not match detected content", ErrInvalidMediaType)
}

func validateVideoFilenameAlignment(filename, detectedType string) error {
	ext := strings.ToLower(strings.TrimSpace(filepath.Ext(filename)))
	if ext == "" {
		return nil
	}

	switch detectedType {
	case "video/mp4":
		if ext == ".mp4" {
			return nil
		}
	case "video/webm":
		if ext == ".webm" {
			return nil
		}
	case "video/quicktime":
		if ext == ".mov" {
			return nil
		}
	}

	return fmt.Errorf("%w: file extension does not match detected video content", ErrInvalidMediaType)
}

func validateDeclaredContentType(declared, detectedType string) error {
	trimmed := strings.TrimSpace(declared)
	if trimmed == "" {
		return nil
	}
	mediaType, _, err := mime.ParseMediaType(trimmed)
	if err != nil {
		return ErrInvalidMediaType
	}
	if mediaType == "application/octet-stream" || mediaType == detectedType {
		return nil
	}
	return fmt.Errorf("%w: declared content type does not match payload", ErrInvalidMediaType)
}

func deleteObjectQuietly(ctx context.Context, store storage.ObjectStore, logger *slog.Logger, objectKey string) {
	if store == nil || strings.TrimSpace(objectKey) == "" {
		return
	}
	if err := store.Delete(ctx, objectKey); err != nil && logger != nil {
		logger.WarnContext(ctx, "failed to delete orphaned storage object", "object_key", objectKey, "error", err)
	}
}

// PresignUploadInput defines client metadata for generating a direct-to-storage presigned PUT URL.
type PresignUploadInput struct {
	Purpose     string  `json:"purpose"`
	ProjectID   *string `json:"project_id"`
	GearID      *string `json:"gear_id"`
	ContentType string  `json:"content_type"`
	SizeBytes   int64   `json:"size_bytes"`
	Filename    *string `json:"filename"`
}

// PresignUploadResponse returns the short-lived S3 presigned PUT URL and target object key.
type PresignUploadResponse struct {
	UploadURL        string            `json:"upload_url"`
	Method           string            `json:"method"`
	ObjectKey        string            `json:"object_key"`
	Headers          map[string]string `json:"headers"`
	MaxSizeBytes     int64             `json:"max_size_bytes"`
	ExpiresInSeconds int64             `json:"expires_in_seconds"`
}

// MediaService issues validated short-lived presigned upload URLs for direct client uploads to Neon Object Storage.
type MediaService struct {
	store        storage.ObjectStore
	signedURLTTL time.Duration
}

// NewMediaService constructs a MediaService.
func NewMediaService(store storage.ObjectStore, signedURLTTL time.Duration) (*MediaService, error) {
	if store == nil {
		return nil, errors.New("media service: object store is required")
	}
	if signedURLTTL <= 0 {
		return nil, errors.New("media service: signed URL TTL must be positive")
	}
	return &MediaService{
		store:        store,
		signedURLTTL: signedURLTTL,
	}, nil
}

// PresignUpload validates MIME type, size limit (<= 3 MB images, <= 5 MB videos), and purpose
// before issuing a short-lived SigV4 PUT presigned URL and server-owned object_key.
func (s *MediaService) PresignUpload(ctx context.Context, input PresignUploadInput) (PresignUploadResponse, error) {
	purpose := strings.ToLower(strings.TrimSpace(input.Purpose))
	mediaType, _, err := mime.ParseMediaType(strings.TrimSpace(input.ContentType))
	if err != nil || mediaType == "" {
		return PresignUploadResponse{}, ValidationError{Message: "content_type must be a valid MIME type"}
	}
	mediaType = strings.ToLower(mediaType)

	if input.SizeBytes <= 0 {
		return PresignUploadResponse{}, ValidationError{Message: "size_bytes must be greater than zero"}
	}

	var filename string
	if input.Filename != nil {
		filename = strings.TrimSpace(*input.Filename)
	}

	var (
		ext      string
		maxBytes int64
		key      string
	)

	switch purpose {
	case "profile":
		ext, maxBytes, err = validatePresignImageParams(mediaType, input.SizeBytes, filename)
		if err != nil {
			return PresignUploadResponse{}, err
		}
		key, err = GenerateObjectKey("profile", ext)
		if err != nil {
			return PresignUploadResponse{}, err
		}
	case "gear", "gear_item":
		ext, maxBytes, err = validatePresignImageParams(mediaType, input.SizeBytes, filename)
		if err != nil {
			return PresignUploadResponse{}, err
		}
		if input.GearID != nil && strings.TrimSpace(*input.GearID) != "" {
			cleanGearID := strings.TrimSpace(*input.GearID)
			if !isValidUUID(cleanGearID) {
				return PresignUploadResponse{}, ValidationError{Message: "gear_id must be a valid UUID"}
			}
			key, err = GenerateGearItemObjectKey(cleanGearID, ext)
		} else {
			key, err = GenerateObjectKey("gears", ext)
		}
		if err != nil {
			return PresignUploadResponse{}, err
		}
	case "project_cover", "project_gallery":
		ext, maxBytes, err = validatePresignImageParams(mediaType, input.SizeBytes, filename)
		if err != nil {
			return PresignUploadResponse{}, err
		}
		category := "cover"
		if purpose == "project_gallery" {
			category = "gallery"
		}
		projectID, err := resolvePresignProjectID(input.ProjectID)
		if err != nil {
			return PresignUploadResponse{}, err
		}
		key, err = GenerateProjectObjectKey(projectID, category, ext)
		if err != nil {
			return PresignUploadResponse{}, err
		}
	case "project_video":
		ext, maxBytes, err = validatePresignVideoParams(mediaType, input.SizeBytes, filename)
		if err != nil {
			return PresignUploadResponse{}, err
		}
		projectID, err := resolvePresignProjectID(input.ProjectID)
		if err != nil {
			return PresignUploadResponse{}, err
		}
		key, err = GenerateProjectObjectKey(projectID, "video", ext)
		if err != nil {
			return PresignUploadResponse{}, err
		}
	default:
		return PresignUploadResponse{}, ValidationError{Message: "purpose must be one of: profile, gear, gear_item, project_cover, project_gallery, project_video"}
	}

	uploadURL, err := s.store.GeneratePresignedUploadURL(ctx, key, mediaType, input.SizeBytes)
	if err != nil {
		return PresignUploadResponse{}, fmt.Errorf("generate presigned upload url: %w", err)
	}

	return PresignUploadResponse{
		UploadURL: uploadURL,
		Method:    http.MethodPut,
		ObjectKey: key,
		Headers: map[string]string{
			"Content-Type": mediaType,
		},
		MaxSizeBytes:     maxBytes,
		ExpiresInSeconds: int64(s.signedURLTTL.Seconds()),
	}, nil
}

func validatePresignImageParams(mediaType string, sizeBytes int64, filename string) (string, int64, error) {
	var ext string
	switch mediaType {
	case "image/jpeg":
		ext = ".jpg"
	case "image/png":
		ext = ".png"
	case "image/webp":
		ext = ".webp"
	default:
		return "", 0, ErrInvalidMediaType
	}
	if sizeBytes > MaxImageSizeBytes {
		return "", 0, ErrMediaTooLarge
	}
	if err := validateFilenameAlignment(filename, mediaType); err != nil {
		return "", 0, err
	}
	return ext, MaxImageSizeBytes, nil
}

func validatePresignVideoParams(mediaType string, sizeBytes int64, filename string) (string, int64, error) {
	var ext string
	switch mediaType {
	case "video/mp4":
		ext = ".mp4"
	case "video/webm":
		ext = ".webm"
	case "video/quicktime":
		ext = ".mov"
	default:
		return "", 0, fmt.Errorf("%w: allowed video/mp4, video/webm, video/quicktime", ErrInvalidMediaType)
	}
	if sizeBytes > MaxVideoSizeBytes {
		return "", 0, ErrVideoTooLarge
	}
	if err := validateVideoFilenameAlignment(filename, mediaType); err != nil {
		return "", 0, err
	}
	return ext, MaxVideoSizeBytes, nil
}

func resolvePresignProjectID(projectID *string) (string, error) {
	if projectID == nil || strings.TrimSpace(*projectID) == "" {
		return GenerateUUIDv4()
	}
	clean := strings.TrimSpace(*projectID)
	if !isValidUUID(clean) {
		return "", ValidationError{Message: "project_id must be a valid UUID"}
	}
	return clean, nil
}

func validatePreuploadedRelativeKey(raw, allowedPrefix string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 512 {
		return "", ValidationError{Message: "object_key is invalid"}
	}
	if strings.HasPrefix(trimmed, "/") || strings.Contains(trimmed, `\`) {
		return "", ValidationError{Message: "object_key must be a relative slash-delimited key"}
	}
	for _, seg := range strings.Split(trimmed, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", ValidationError{Message: "object_key contains disallowed path segment"}
		}
	}
	prefix := strings.Trim(strings.TrimSpace(allowedPrefix), "/") + "/"
	if !strings.HasPrefix(trimmed, prefix) {
		return "", ValidationError{Message: fmt.Sprintf("object_key must start with %s", prefix)}
	}
	return trimmed, nil
}

func validatePreuploadedImageObjectKey(raw, allowedPrefix string) (string, error) {
	clean, err := validatePreuploadedRelativeKey(raw, allowedPrefix)
	if err != nil {
		return "", err
	}
	switch strings.ToLower(filepath.Ext(clean)) {
	case ".jpg", ".jpeg", ".png", ".webp":
		return clean, nil
	default:
		return "", ErrInvalidMediaType
	}
}

func validatePreuploadedVideoObjectKey(raw, allowedPrefix string, sizeBytes *int64, mimeType *string) (string, *int64, *string, error) {
	clean, err := validatePreuploadedRelativeKey(raw, allowedPrefix)
	if err != nil {
		return "", nil, nil, err
	}

	var inferredMime string
	switch strings.ToLower(filepath.Ext(clean)) {
	case ".mp4":
		inferredMime = "video/mp4"
	case ".webm":
		inferredMime = "video/webm"
	case ".mov":
		inferredMime = "video/quicktime"
	default:
		return "", nil, nil, fmt.Errorf("%w: allowed video/mp4, video/webm, video/quicktime", ErrInvalidMediaType)
	}

	if sizeBytes != nil {
		if *sizeBytes <= 0 {
			return "", nil, nil, ValidationError{Message: "video_size_bytes must be greater than zero"}
		}
		if *sizeBytes > MaxVideoSizeBytes {
			return "", nil, nil, ErrVideoTooLarge
		}
	}

	finalMime := inferredMime
	if mimeType != nil && strings.TrimSpace(*mimeType) != "" {
		parsedMime, _, err := mime.ParseMediaType(strings.TrimSpace(*mimeType))
		if err != nil {
			return "", nil, nil, fmt.Errorf("%w: invalid video_mime_type", ErrInvalidMediaType)
		}
		parsedMime = strings.ToLower(parsedMime)
		if parsedMime != inferredMime {
			return "", nil, nil, fmt.Errorf("%w: video_mime_type does not match object_key extension", ErrInvalidMediaType)
		}
		finalMime = parsedMime
	}

	var sizeCopy *int64
	if sizeBytes != nil {
		v := *sizeBytes
		sizeCopy = &v
	}
	return clean, sizeCopy, &finalMime, nil
}

func validateOptionalImageDimension(dim *int, field string) (*int, error) {
	if dim == nil {
		return nil, nil
	}
	if *dim <= 0 || *dim > MaxImageDimension {
		return nil, ValidationError{Message: fmt.Sprintf("%s must be between 1 and %d", field, MaxImageDimension)}
	}
	v := *dim
	return &v, nil
}
