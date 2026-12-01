package storage_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"portfolio-brian-backend/internal/config"
	"portfolio-brian-backend/internal/storage"
)

type recordingHTTPClient struct {
	fn func(req *http.Request) (*http.Response, error)
}

func (c recordingHTTPClient) Do(req *http.Request) (*http.Response, error) {
	return c.fn(req)
}

func testStorageConfig(endpoint string) config.StorageConfig {
	return config.StorageConfig{
		BucketName:      "bucket-portfolio-brian-chandra",
		EndpointURL:     endpoint,
		Region:          "ap-southeast-1",
		AccessKeyID:     "nak_test_access_key",
		SecretAccessKey: "nsk_test_secret_key",
		SignedURLTTL:    5 * time.Minute,
		OpTimeout:       5 * time.Second,
	}
}

func TestNewNeonClientValidation(t *testing.T) {
	tests := []struct {
		name   string
		modify func(cfg *config.StorageConfig)
	}{
		{
			name:   "missing bucket",
			modify: func(cfg *config.StorageConfig) { cfg.BucketName = "" },
		},
		{
			name:   "missing endpoint",
			modify: func(cfg *config.StorageConfig) { cfg.EndpointURL = "" },
		},
		{
			name:   "missing region",
			modify: func(cfg *config.StorageConfig) { cfg.Region = "" },
		},
		{
			name:   "missing access key",
			modify: func(cfg *config.StorageConfig) { cfg.AccessKeyID = "" },
		},
		{
			name:   "missing secret key",
			modify: func(cfg *config.StorageConfig) { cfg.SecretAccessKey = "" },
		},
		{
			name:   "non-positive signed URL TTL",
			modify: func(cfg *config.StorageConfig) { cfg.SignedURLTTL = 0 },
		},
		{
			name:   "non-positive operation timeout",
			modify: func(cfg *config.StorageConfig) { cfg.OpTimeout = 0 },
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := testStorageConfig("https://main-demo.storage.c-1.ap-southeast-1.aws.neon.tech")
			tc.modify(&cfg)

			if _, err := storage.NewNeonClient(cfg); err == nil {
				t.Fatal("NewNeonClient() expected error, got nil")
			}
		})
	}
}

func TestNeonClientGenerateSignedURL(t *testing.T) {
	client, err := storage.NewNeonClient(testStorageConfig("https://main-demo.storage.c-1.ap-southeast-1.aws.neon.tech"))
	if err != nil {
		t.Fatalf("NewNeonClient() unexpected error: %v", err)
	}

	signedURL, err := client.GenerateSignedURL(context.Background(), "projects/123/cover.webp")
	if err != nil {
		t.Fatalf("GenerateSignedURL() unexpected error: %v", err)
	}

	parsed, err := url.Parse(signedURL)
	if err != nil {
		t.Fatalf("url.Parse(%q) unexpected error: %v", signedURL, err)
	}

	wantPath := "/bucket-portfolio-brian-chandra/projects/123/cover.webp"
	if parsed.Path != wantPath {
		t.Errorf("signed URL path = %q, want %q (path-style required)", parsed.Path, wantPath)
	}

	q := parsed.Query()
	if got := q.Get("X-Amz-Algorithm"); got != "AWS4-HMAC-SHA256" {
		t.Errorf("X-Amz-Algorithm = %q, want AWS4-HMAC-SHA256", got)
	}
	if got := q.Get("X-Amz-Expires"); got != "300" {
		t.Errorf("X-Amz-Expires = %q, want 300", got)
	}
	if got := q.Get("X-Amz-Signature"); got == "" {
		t.Error("X-Amz-Signature must not be empty")
	}
}

func TestNeonClientGeneratePresignedUploadURL(t *testing.T) {
	client, err := storage.NewNeonClient(testStorageConfig("https://main-demo.storage.c-1.ap-southeast-1.aws.neon.tech"))
	if err != nil {
		t.Fatalf("NewNeonClient() unexpected error: %v", err)
	}

	uploadURL, err := client.GeneratePresignedUploadURL(context.Background(), "projects/123/video/clip.mp4", "video/mp4", 1048576)
	if err != nil {
		t.Fatalf("GeneratePresignedUploadURL() unexpected error: %v", err)
	}

	parsed, err := url.Parse(uploadURL)
	if err != nil {
		t.Fatalf("url.Parse(%q) unexpected error: %v", uploadURL, err)
	}

	wantPath := "/bucket-portfolio-brian-chandra/projects/123/video/clip.mp4"
	if parsed.Path != wantPath {
		t.Errorf("presigned upload URL path = %q, want %q", parsed.Path, wantPath)
	}

	q := parsed.Query()
	if got := q.Get("X-Amz-Algorithm"); got != "AWS4-HMAC-SHA256" {
		t.Errorf("X-Amz-Algorithm = %q, want AWS4-HMAC-SHA256", got)
	}
	if got := q.Get("X-Amz-Expires"); got != "300" {
		t.Errorf("X-Amz-Expires = %q, want 300", got)
	}
	if got := q.Get("X-Amz-Signature"); got == "" {
		t.Error("X-Amz-Signature must not be empty")
	}
	signedHeaders := q.Get("X-Amz-SignedHeaders")
	if !strings.Contains(signedHeaders, "content-type") || !strings.Contains(signedHeaders, "content-length") {
		t.Errorf("X-Amz-SignedHeaders = %q, expected content-type and content-length", signedHeaders)
	}

	if _, err := client.GeneratePresignedUploadURL(context.Background(), "../bad.mp4", "video/mp4", 1024); err == nil {
		t.Error("expected error for invalid object key")
	}
	if _, err := client.GeneratePresignedUploadURL(context.Background(), "projects/123/video/clip.mp4", "", 1024); err == nil {
		t.Error("expected error for empty content type")
	}
	if _, err := client.GeneratePresignedUploadURL(context.Background(), "projects/123/video/clip.mp4", "video/mp4", 0); err == nil {
		t.Error("expected error for non-positive size")
	}
}

func TestNeonClientRejectsInvalidObjectKeys(t *testing.T) {
	client, err := storage.NewNeonClient(testStorageConfig("https://main-demo.storage.c-1.ap-southeast-1.aws.neon.tech"))
	if err != nil {
		t.Fatalf("NewNeonClient() unexpected error: %v", err)
	}

	badKeys := []string{
		"",
		"   ",
		"/leading-slash.webp",
		"../escape.webp",
		"projects/../escape.webp",
		`projects\backslash.webp`,
		"projects//double-slash.webp",
	}

	for _, key := range badKeys {
		t.Run("key_"+key, func(t *testing.T) {
			if _, err := client.GenerateSignedURL(context.Background(), key); err == nil {
				t.Errorf("GenerateSignedURL(%q) expected error, got nil", key)
			}
			if err := client.Delete(context.Background(), key); err == nil {
				t.Errorf("Delete(%q) expected error, got nil", key)
			}
			if err := client.Upload(context.Background(), key, "image/webp", bytes.NewReader([]byte("abc")), 3); err == nil {
				t.Errorf("Upload(%q) expected error, got nil", key)
			}
		})
	}
}

func TestNeonClientUploadAndDeleteUsePathStyleAndSigV4(t *testing.T) {
	var (
		gotMethod      string
		gotPath        string
		gotContentType string
		gotAuth        string
		gotBody        []byte
	)

	mockHTTP := recordingHTTPClient{
		fn: func(r *http.Request) (*http.Response, error) {
			gotMethod = r.Method
			gotPath = r.URL.Path
			gotContentType = r.Header.Get("Content-Type")
			gotAuth = r.Header.Get("Authorization")
			if r.Body != nil {
				body, _ := io.ReadAll(r.Body)
				gotBody = body
			} else {
				gotBody = nil
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader("")),
				Request:    r,
			}, nil
		},
	}

	client, err := storage.NewNeonClientWithHTTPClient(
		testStorageConfig("https://main-demo.storage.c-1.ap-southeast-1.aws.neon.tech"),
		mockHTTP,
	)
	if err != nil {
		t.Fatalf("NewNeonClientWithHTTPClient() unexpected error: %v", err)
	}

	payload := []byte("webp-binary-data")
	if err := client.Upload(context.Background(), "gears/camera.webp", "image/webp", bytes.NewReader(payload), int64(len(payload))); err != nil {
		t.Fatalf("Upload() unexpected error: %v", err)
	}

	if gotMethod != http.MethodPut {
		t.Errorf("Upload HTTP method = %q, want PUT", gotMethod)
	}
	if gotPath != "/bucket-portfolio-brian-chandra/gears/camera.webp" {
		t.Errorf("Upload HTTP path = %q, want path-style key", gotPath)
	}
	if gotContentType != "image/webp" {
		t.Errorf("Upload Content-Type = %q, want image/webp", gotContentType)
	}
	if !strings.HasPrefix(gotAuth, "AWS4-HMAC-SHA256 ") {
		t.Errorf("Upload Authorization = %q, want AWS4-HMAC-SHA256", gotAuth)
	}
	if !bytes.Equal(gotBody, payload) {
		t.Errorf("Upload body = %q, want %q", gotBody, payload)
	}

	if err := client.Delete(context.Background(), "gears/camera.webp"); err != nil {
		t.Fatalf("Delete() unexpected error: %v", err)
	}
	if gotMethod != http.MethodDelete {
		t.Errorf("Delete HTTP method = %q, want DELETE", gotMethod)
	}
	if gotPath != "/bucket-portfolio-brian-chandra/gears/camera.webp" {
		t.Errorf("Delete HTTP path = %q, want path-style key", gotPath)
	}
	if !strings.HasPrefix(gotAuth, "AWS4-HMAC-SHA256 ") {
		t.Errorf("Delete Authorization = %q, want AWS4-HMAC-SHA256", gotAuth)
	}
}
