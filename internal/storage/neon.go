package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"portfolio-brian-backend/internal/config"
)

// ObjectStore defines operations for storing, deleting, and signing private media objects.
type ObjectStore interface {
	Upload(ctx context.Context, objectKey string, contentType string, body io.Reader, size int64) error
	Delete(ctx context.Context, objectKey string) error
	GenerateSignedURL(ctx context.Context, objectKey string) (string, error)
	GeneratePresignedUploadURL(ctx context.Context, objectKey string, contentType string, sizeBytes int64) (string, error)
}

// NeonClient implements ObjectStore against Neon Object Storage using S3 path-style SigV4 requests.
type NeonClient struct {
	bucket       string
	signedURLTTL time.Duration
	opTimeout    time.Duration
	client       *s3.Client
	presign      *s3.PresignClient
}

// NewNeonClient creates a Neon Object Storage client configured for path-style S3 access.
func NewNeonClient(cfg config.StorageConfig) (*NeonClient, error) {
	return NewNeonClientWithHTTPClient(cfg, nil)
}

// NewNeonClientWithHTTPClient creates a Neon Object Storage client with an optional custom HTTP client.
func NewNeonClientWithHTTPClient(cfg config.StorageConfig, httpClient s3.HTTPClient) (*NeonClient, error) {
	if strings.TrimSpace(cfg.BucketName) == "" {
		return nil, errors.New("neon storage client: bucket name is required")
	}
	if strings.TrimSpace(cfg.EndpointURL) == "" {
		return nil, errors.New("neon storage client: endpoint URL is required")
	}
	if strings.TrimSpace(cfg.Region) == "" {
		return nil, errors.New("neon storage client: region is required")
	}
	if strings.TrimSpace(cfg.AccessKeyID) == "" || strings.TrimSpace(cfg.SecretAccessKey) == "" {
		return nil, errors.New("neon storage client: credentials are required")
	}
	if cfg.SignedURLTTL <= 0 {
		return nil, errors.New("neon storage client: signed URL TTL must be positive")
	}
	if cfg.OpTimeout <= 0 {
		return nil, errors.New("neon storage client: operation timeout must be positive")
	}

	if httpClient == nil {
		httpClient = &http.Client{
			Timeout: cfg.OpTimeout,
		}
	}

	s3Client := s3.New(s3.Options{
		Region:                     cfg.Region,
		BaseEndpoint:               aws.String(strings.TrimRight(cfg.EndpointURL, "/")),
		Credentials:                credentials.NewStaticCredentialsProvider(cfg.AccessKeyID, cfg.SecretAccessKey, ""),
		UsePathStyle:               true,
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		HTTPClient:                 httpClient,
	})

	return &NeonClient{
		bucket:       strings.TrimSpace(cfg.BucketName),
		signedURLTTL: cfg.SignedURLTTL,
		opTimeout:    cfg.OpTimeout,
		client:       s3Client,
		presign:      s3.NewPresignClient(s3Client),
	}, nil
}

// BucketName returns the configured private Neon Object Storage bucket name.
func (c *NeonClient) BucketName() string {
	return c.bucket
}

// Upload stores an object in the private Neon Object Storage bucket under objectKey.
func (c *NeonClient) Upload(ctx context.Context, objectKey string, contentType string, body io.Reader, size int64) error {
	cleanKey, err := validateObjectKey(objectKey)
	if err != nil {
		return err
	}
	if body == nil {
		return errors.New("upload object: body is required")
	}
	ct := strings.TrimSpace(contentType)
	if ct == "" {
		return errors.New("upload object: content type is required")
	}
	if size <= 0 {
		return errors.New("upload object: size must be greater than zero")
	}

	opCtx, cancel := context.WithTimeout(ctx, c.opTimeout)
	defer cancel()

	_, err = c.client.PutObject(opCtx, &s3.PutObjectInput{
		Bucket:        aws.String(c.bucket),
		Key:           aws.String(cleanKey),
		Body:          body,
		ContentType:   aws.String(ct),
		ContentLength: aws.Int64(size),
	})
	if err != nil {
		return fmt.Errorf("upload object %q to neon storage: %w", cleanKey, err)
	}
	return nil
}

// Delete removes an object from the private Neon Object Storage bucket.
func (c *NeonClient) Delete(ctx context.Context, objectKey string) error {
	cleanKey, err := validateObjectKey(objectKey)
	if err != nil {
		return err
	}

	opCtx, cancel := context.WithTimeout(ctx, c.opTimeout)
	defer cancel()

	_, err = c.client.DeleteObject(opCtx, &s3.DeleteObjectInput{
		Bucket: aws.String(c.bucket),
		Key:    aws.String(cleanKey),
	})
	if err != nil {
		return fmt.Errorf("delete object %q from neon storage: %w", cleanKey, err)
	}
	return nil
}

// GenerateSignedURL issues a short-lived SigV4 presigned GET URL for a private object.
func (c *NeonClient) GenerateSignedURL(ctx context.Context, objectKey string) (string, error) {
	cleanKey, err := validateObjectKey(objectKey)
	if err != nil {
		return "", err
	}

	req, err := c.presign.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(c.bucket),
		Key:    aws.String(cleanKey),
	}, s3.WithPresignExpires(c.signedURLTTL))
	if err != nil {
		return "", fmt.Errorf("presign object %q from neon storage: %w", cleanKey, err)
	}

	return req.URL, nil
}

// GeneratePresignedUploadURL issues a short-lived SigV4 presigned PUT URL for direct client uploads.
func (c *NeonClient) GeneratePresignedUploadURL(ctx context.Context, objectKey string, contentType string, sizeBytes int64) (string, error) {
	cleanKey, err := validateObjectKey(objectKey)
	if err != nil {
		return "", err
	}
	ct := strings.TrimSpace(contentType)
	if ct == "" {
		return "", errors.New("presign upload object: content type is required")
	}
	if sizeBytes <= 0 {
		return "", errors.New("presign upload object: size must be greater than zero")
	}

	req, err := c.presign.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(c.bucket),
		Key:           aws.String(cleanKey),
		ContentType:   aws.String(ct),
		ContentLength: aws.Int64(sizeBytes),
	}, s3.WithPresignExpires(c.signedURLTTL))
	if err != nil {
		return "", fmt.Errorf("presign upload object %q from neon storage: %w", cleanKey, err)
	}

	return req.URL, nil
}

func validateObjectKey(key string) (string, error) {
	trimmed := strings.TrimSpace(key)
	if trimmed == "" {
		return "", errors.New("invalid object key: key must not be empty")
	}
	if strings.HasPrefix(trimmed, "/") || strings.Contains(trimmed, `\`) {
		return "", errors.New("invalid object key: must be a relative slash-delimited key")
	}
	for _, seg := range strings.Split(trimmed, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", errors.New("invalid object key: contains disallowed path segment")
		}
	}
	return trimmed, nil
}
