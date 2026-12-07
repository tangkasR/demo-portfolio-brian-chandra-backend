package service_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"strings"
	"testing"
	"time"

	"portfolio-brian-backend/internal/service"
)

func encodeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 255, G: 100, B: 50, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func encodeTestJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	return buf.Bytes()
}

func encodeTestLossyWebP(w, h uint16) []byte {
	// Minimal RIFF/WEBP VP8 keyframe header recognized by golang.org/x/image/webp.DecodeConfig.
	vp8Payload := make([]byte, 10)
	// 3-byte frame tag: keyframe (bit 0 = 0), version 0, show_frame 1.
	vp8Payload[0] = 0x10
	vp8Payload[1] = 0x00
	vp8Payload[2] = 0x00
	// VP8 keyframe start code 0x9d 0x01 0x2a.
	vp8Payload[3] = 0x9d
	vp8Payload[4] = 0x01
	vp8Payload[5] = 0x2a
	binary.LittleEndian.PutUint16(vp8Payload[6:8], w&0x3fff)
	binary.LittleEndian.PutUint16(vp8Payload[8:10], h&0x3fff)

	chunkSize := uint32(len(vp8Payload))
	riffSize := uint32(4 + 8 + len(vp8Payload))

	var buf bytes.Buffer
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, riffSize)
	buf.WriteString("WEBP")
	buf.WriteString("VP8 ")
	_ = binary.Write(&buf, binary.LittleEndian, chunkSize)
	buf.Write(vp8Payload)
	return buf.Bytes()
}

func TestValidateImageUpload(t *testing.T) {
	pngBytes := encodeTestPNG(t, 120, 80)
	jpegBytes := encodeTestJPEG(t, 64, 48)
	webpBytes := encodeTestLossyWebP(320, 240)
	oversized := bytes.Repeat([]byte{0xFF, 0xD8, 0xFF, 0xE0}, int(service.MaxImageSizeBytes/4)+10)

	tests := []struct {
		name        string
		data        []byte
		filename    string
		contentType string
		wantType    string
		wantExt     string
		wantWidth   int
		wantHeight  int
		wantErr     error
	}{
		{
			name:        "valid PNG extracts dimensions",
			data:        pngBytes,
			filename:    "gear.png",
			contentType: "image/png",
			wantType:    "image/png",
			wantExt:     ".png",
			wantWidth:   120,
			wantHeight:  80,
		},
		{
			name:        "valid JPEG extracts dimensions",
			data:        jpegBytes,
			filename:    "profile.jpeg",
			contentType: "image/jpeg",
			wantType:    "image/jpeg",
			wantExt:     ".jpg",
			wantWidth:   64,
			wantHeight:  48,
		},
		{
			name:        "valid WebP extracts dimensions",
			data:        webpBytes,
			filename:    "camera.webp",
			contentType: "image/webp",
			wantType:    "image/webp",
			wantExt:     ".webp",
			wantWidth:   320,
			wantHeight:  240,
		},
		{
			name:        "disallowed SVG/text payload rejected",
			data:        []byte("<svg xmlns='http://www.w3.org/2000/svg'></svg>"),
			filename:    "evil.svg",
			contentType: "image/svg+xml",
			wantErr:     service.ErrInvalidMediaType,
		},
		{
			name:        "extension mismatch rejected",
			data:        pngBytes,
			filename:    "fake.jpg",
			contentType: "image/png",
			wantErr:     service.ErrInvalidMediaType,
		},
		{
			name:        "declared content-type mismatch rejected",
			data:        pngBytes,
			filename:    "gear.png",
			contentType: "image/jpeg",
			wantErr:     service.ErrInvalidMediaType,
		},
		{
			name:        "empty payload rejected",
			data:        nil,
			filename:    "empty.png",
			contentType: "image/png",
			wantErr:     service.ErrInvalidImage,
		},
		{
			name:        "oversized payload > 3MB rejected",
			data:        oversized,
			filename:    "huge.jpg",
			contentType: "image/jpeg",
			wantErr:     service.ErrMediaTooLarge,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := service.ValidateImageUpload(bytes.NewReader(tc.data), tc.filename, tc.contentType)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("ValidateImageUpload() error = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ValidateImageUpload() unexpected error: %v", err)
			}
			if got.ContentType != tc.wantType || got.Extension != tc.wantExt {
				t.Errorf("type/ext = (%q, %q), want (%q, %q)", got.ContentType, got.Extension, tc.wantType, tc.wantExt)
			}
			if got.Width != tc.wantWidth || got.Height != tc.wantHeight {
				t.Errorf("dimensions = %dx%d, want %dx%d", got.Width, got.Height, tc.wantWidth, tc.wantHeight)
			}
		})
	}
}

func TestGenerateObjectKey(t *testing.T) {
	k1, err := service.GenerateObjectKey("gears", ".webp")
	if err != nil {
		t.Fatalf("GenerateObjectKey() error = %v", err)
	}
	k2, err := service.GenerateObjectKey("gears", ".webp")
	if err != nil {
		t.Fatalf("GenerateObjectKey() error = %v", err)
	}
	if !strings.HasPrefix(k1, "gears/") || !strings.HasSuffix(k1, ".webp") {
		t.Errorf("unexpected key format: %q", k1)
	}
	if k1 == k2 {
		t.Errorf("expected unique random keys, got %q twice", k1)
	}
}

func makeMP4Bytes(brand string, totalSize int) []byte {
	if totalSize < 16 {
		totalSize = 16
	}
	buf := make([]byte, totalSize)
	binary.BigEndian.PutUint32(buf[0:4], 16)
	copy(buf[4:8], "ftyp")
	copy(buf[8:12], brand)
	copy(buf[12:16], "isom")
	return buf
}

func makeMOVBytes(totalSize int) []byte {
	if totalSize < 16 {
		totalSize = 16
	}
	buf := make([]byte, totalSize)
	binary.BigEndian.PutUint32(buf[0:4], 16)
	copy(buf[4:8], "ftyp")
	copy(buf[8:12], "qt  ")
	return buf
}

func makeWebMBytes(totalSize int) []byte {
	if totalSize < 32 {
		totalSize = 32
	}
	buf := make([]byte, totalSize)
	buf[0] = 0x1A
	buf[1] = 0x45
	buf[2] = 0xDF
	buf[3] = 0xA3
	copy(buf[8:], []byte("\x42\x82\x84webm"))
	return buf
}

func TestValidateVideoUpload(t *testing.T) {
	mp4Valid := makeMP4Bytes("mp42", 128)
	mp4ExactLimit := makeMP4Bytes("isom", int(service.MaxVideoSizeBytes))
	mp4OverLimit := makeMP4Bytes("isom", int(service.MaxVideoSizeBytes)+1)
	movValid := makeMOVBytes(128)
	webmValid := makeWebMBytes(128)
	heicInvalid := makeMP4Bytes("heic", 128)
	// Clear compatible brand "isom" from heic fixture so it is rejected.
	copy(heicInvalid[12:16], "mif1")

	tests := []struct {
		name        string
		data        []byte
		filename    string
		contentType string
		wantType    string
		wantExt     string
		wantErr     error
	}{
		{
			name:        "valid MP4",
			data:        mp4Valid,
			filename:    "highlight.mp4",
			contentType: "video/mp4",
			wantType:    "video/mp4",
			wantExt:     ".mp4",
		},
		{
			name:        "valid QuickTime MOV",
			data:        movValid,
			filename:    "teaser.mov",
			contentType: "video/quicktime",
			wantType:    "video/quicktime",
			wantExt:     ".mov",
		},
		{
			name:        "valid WebM",
			data:        webmValid,
			filename:    "clip.webm",
			contentType: "video/webm",
			wantType:    "video/webm",
			wantExt:     ".webm",
		},
		{
			name:        "exact 5 MB (5242880 bytes) accepted",
			data:        mp4ExactLimit,
			filename:    "exact.mp4",
			contentType: "video/mp4",
			wantType:    "video/mp4",
			wantExt:     ".mp4",
		},
		{
			name:        "over 5 MB (5242881 bytes) rejected",
			data:        mp4OverLimit,
			filename:    "toolarge.mp4",
			contentType: "video/mp4",
			wantErr:     service.ErrVideoTooLarge,
		},
		{
			name:        "disallowed ISO BMFF brand rejected",
			data:        heicInvalid,
			filename:    "photo.mp4",
			contentType: "video/mp4",
			wantErr:     service.ErrInvalidMediaType,
		},
		{
			name:        "extension mismatch rejected",
			data:        mp4Valid,
			filename:    "clip.webm",
			contentType: "video/mp4",
			wantErr:     service.ErrInvalidMediaType,
		},
		{
			name:        "declared content-type mismatch rejected",
			data:        mp4Valid,
			filename:    "clip.mp4",
			contentType: "video/webm",
			wantErr:     service.ErrInvalidMediaType,
		},
		{
			name:        "empty video rejected",
			data:        nil,
			filename:    "empty.mp4",
			contentType: "video/mp4",
			wantErr:     service.ErrInvalidVideo,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := service.ValidateVideoUpload(bytes.NewReader(tc.data), tc.filename, tc.contentType)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("ValidateVideoUpload() error = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ValidateVideoUpload() unexpected error: %v", err)
			}
			if got.ContentType != tc.wantType || got.Extension != tc.wantExt || got.Size != int64(len(tc.data)) {
				t.Errorf("got = (%q, %q, %d), want (%q, %q, %d)",
					got.ContentType, got.Extension, got.Size, tc.wantType, tc.wantExt, len(tc.data))
			}
		})
	}
}

func TestGenerateProjectObjectKey(t *testing.T) {
	projectID := "11111111-1111-4111-8111-111111111111"

	coverKey, err := service.GenerateProjectObjectKey(projectID, "cover", ".webp")
	if err != nil {
		t.Fatalf("GenerateProjectObjectKey cover error: %v", err)
	}
	if !strings.HasPrefix(coverKey, "projects/"+projectID+"/cover/") || !strings.HasSuffix(coverKey, ".webp") {
		t.Errorf("unexpected cover key: %q", coverKey)
	}

	videoKey, err := service.GenerateProjectObjectKey(projectID, "video", ".mp4")
	if err != nil {
		t.Fatalf("GenerateProjectObjectKey video error: %v", err)
	}
	if !strings.HasPrefix(videoKey, "projects/"+projectID+"/video/") || !strings.HasSuffix(videoKey, ".mp4") {
		t.Errorf("unexpected video key: %q", videoKey)
	}

	galleryKey, err := service.GenerateProjectObjectKey(projectID, "gallery", ".jpg")
	if err != nil {
		t.Fatalf("GenerateProjectObjectKey gallery error: %v", err)
	}
	if !strings.HasPrefix(galleryKey, "projects/"+projectID+"/gallery/") || !strings.HasSuffix(galleryKey, ".jpg") {
		t.Errorf("unexpected gallery key: %q", galleryKey)
	}

	if _, err := service.GenerateProjectObjectKey("not-uuid", "cover", ".webp"); err == nil {
		t.Error("expected error for invalid project UUID")
	}
	if _, err := service.GenerateProjectObjectKey(projectID, "other", ".webp"); err == nil {
		t.Error("expected error for invalid category")
	}
}

func TestMediaServicePresignUpload(t *testing.T) {
	store := newStubObjectStore()
	svc, err := service.NewMediaService(store, 5*time.Minute)
	if err != nil {
		t.Fatalf("NewMediaService: %v", err)
	}

	projID := "11111111-1111-4111-8111-111111111111"
	videoFile := "teaser.mp4"
	gearFile := "camera.webp"

	t.Run("issues presigned PUT URL for project video <= 5 MB", func(t *testing.T) {
		resp, err := svc.PresignUpload(context.Background(), service.PresignUploadInput{
			Purpose:     "project_video",
			ProjectID:   &projID,
			ContentType: "video/mp4",
			SizeBytes:   service.MaxVideoSizeBytes,
			Filename:    &videoFile,
		})
		if err != nil {
			t.Fatalf("PresignUpload video error: %v", err)
		}
		if resp.Method != http.MethodPut || resp.MaxSizeBytes != service.MaxVideoSizeBytes || resp.ExpiresInSeconds != 300 {
			t.Errorf("unexpected response metadata: %+v", resp)
		}
		if !strings.HasPrefix(resp.ObjectKey, "projects/"+projID+"/video/") || !strings.HasSuffix(resp.ObjectKey, ".mp4") {
			t.Errorf("unexpected object_key: %q", resp.ObjectKey)
		}
		if !strings.Contains(resp.UploadURL, "X-Amz-Signature") || resp.Headers["Content-Type"] != "video/mp4" {
			t.Errorf("unexpected URL/headers: url=%q headers=%v", resp.UploadURL, resp.Headers)
		}
	})

	t.Run("issues presigned PUT URL for gear image <= 3 MB", func(t *testing.T) {
		resp, err := svc.PresignUpload(context.Background(), service.PresignUploadInput{
			Purpose:     "gear",
			ContentType: "image/webp",
			SizeBytes:   1024 * 500,
			Filename:    &gearFile,
		})
		if err != nil {
			t.Fatalf("PresignUpload gear error: %v", err)
		}
		if !strings.HasPrefix(resp.ObjectKey, "gears/") || !strings.HasSuffix(resp.ObjectKey, ".webp") {
			t.Errorf("unexpected gear object_key: %q", resp.ObjectKey)
		}
		if resp.MaxSizeBytes != service.MaxImageSizeBytes {
			t.Errorf("MaxSizeBytes = %d, want %d", resp.MaxSizeBytes, service.MaxImageSizeBytes)
		}
	})

	t.Run("issues presigned PUT URL for gear_item image with gear_id <= 3 MB", func(t *testing.T) {
		gearID := "22222222-2222-4222-8222-222222222222"
		resp, err := svc.PresignUpload(context.Background(), service.PresignUploadInput{
			Purpose:     "gear_item",
			GearID:      &gearID,
			ContentType: "image/webp",
			SizeBytes:   1024 * 500,
			Filename:    &gearFile,
		})
		if err != nil {
			t.Fatalf("PresignUpload gear_item error: %v", err)
		}
		if !strings.HasPrefix(resp.ObjectKey, "gears/"+gearID+"/items/") || !strings.HasSuffix(resp.ObjectKey, ".webp") {
			t.Errorf("unexpected gear_item object_key: %q", resp.ObjectKey)
		}
		if resp.MaxSizeBytes != service.MaxImageSizeBytes {
			t.Errorf("MaxSizeBytes = %d, want %d", resp.MaxSizeBytes, service.MaxImageSizeBytes)
		}

		badGearID := "not-a-uuid"
		var valErr service.ValidationError
		if _, err := svc.PresignUpload(context.Background(), service.PresignUploadInput{
			Purpose:     "gear_item",
			GearID:      &badGearID,
			ContentType: "image/webp",
			SizeBytes:   1024,
		}); !errors.As(err, &valErr) {
			t.Fatalf("expected ValidationError for invalid gear_id, got %v", err)
		}
	})

	t.Run("rejects video > 5 MB", func(t *testing.T) {
		_, err := svc.PresignUpload(context.Background(), service.PresignUploadInput{
			Purpose:     "project_video",
			ContentType: "video/mp4",
			SizeBytes:   service.MaxVideoSizeBytes + 1,
		})
		if !errors.Is(err, service.ErrVideoTooLarge) {
			t.Fatalf("error = %v, want ErrVideoTooLarge", err)
		}
	})

	t.Run("rejects image > 3 MB", func(t *testing.T) {
		_, err := svc.PresignUpload(context.Background(), service.PresignUploadInput{
			Purpose:     "project_cover",
			ContentType: "image/jpeg",
			SizeBytes:   service.MaxImageSizeBytes + 1,
		})
		if !errors.Is(err, service.ErrMediaTooLarge) {
			t.Fatalf("error = %v, want ErrMediaTooLarge", err)
		}
	})

	t.Run("rejects unsupported MIME type", func(t *testing.T) {
		_, err := svc.PresignUpload(context.Background(), service.PresignUploadInput{
			Purpose:     "project_video",
			ContentType: "video/x-msvideo",
			SizeBytes:   1024,
		})
		if !errors.Is(err, service.ErrInvalidMediaType) {
			t.Fatalf("error = %v, want ErrInvalidMediaType", err)
		}
	})

	t.Run("rejects invalid purpose and invalid project_id", func(t *testing.T) {
		var valErr service.ValidationError
		if _, err := svc.PresignUpload(context.Background(), service.PresignUploadInput{
			Purpose:     "unknown",
			ContentType: "image/png",
			SizeBytes:   1024,
		}); !errors.As(err, &valErr) {
			t.Fatalf("expected ValidationError for unknown purpose, got %v", err)
		}

		badID := "not-a-uuid"
		if _, err := svc.PresignUpload(context.Background(), service.PresignUploadInput{
			Purpose:     "project_gallery",
			ProjectID:   &badID,
			ContentType: "image/png",
			SizeBytes:   1024,
		}); !errors.As(err, &valErr) {
			t.Fatalf("expected ValidationError for invalid project_id, got %v", err)
		}
	})
}
