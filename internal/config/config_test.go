package config_test

import (
	"bytes"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"portfolio-brian-backend/internal/config"
)

func setBaseEnv(t *testing.T) {
	t.Helper()
	t.Setenv("APP_ENV", "")
	t.Setenv("PORT", "")
	t.Setenv("HTTP_READ_HEADER_TIMEOUT", "")
	t.Setenv("HTTP_READ_TIMEOUT", "")
	t.Setenv("HTTP_WRITE_TIMEOUT", "")
	t.Setenv("HTTP_IDLE_TIMEOUT", "")
	t.Setenv("HTTP_SHUTDOWN_TIMEOUT", "")
	t.Setenv("HTTP_REQUEST_TIMEOUT", "")
	t.Setenv("DATABASE_URL", "postgres://user:supersecret@ep-demo.neon.tech/neondb?sslmode=require")
	t.Setenv("DB_MAX_CONNS", "")
	t.Setenv("DB_MIN_CONNS", "")
	t.Setenv("DB_MAX_CONN_LIFETIME", "")
	t.Setenv("DB_MAX_CONN_IDLE_TIME", "")
	t.Setenv("DB_HEALTH_CHECK_PERIOD", "")
	t.Setenv("DB_CONNECT_TIMEOUT", "")
	t.Setenv("NEON_BUCKET_NAME", "bucket-portfolio-brian-chandra")
	t.Setenv("NEON_STORAGE_ENDPOINT", "https://main-demo.storage.c-1.ap-southeast-1.aws.neon.tech/")
	t.Setenv("NEON_STORAGE_REGION", "ap-southeast-1")
	t.Setenv("NEON_STORAGE_ACCESS_KEY", "nak_test_key_id")
	t.Setenv("NEON_STORAGE_SECRET_KEY", "nsk_test_secret_key")
	t.Setenv("SIGNED_URL_TTL", "")
	t.Setenv("STORAGE_OP_TIMEOUT", "")
	t.Setenv("JWT_SECRET", "0123456789abcdef0123456789abcdef")
	t.Setenv("JWT_TTL", "")
	t.Setenv("CORS_ALLOWED_ORIGINS", "https://brianchandra.com, http://localhost:3000/")
}

func TestLoad(t *testing.T) {
	tests := []struct {
		name    string
		setup   func(t *testing.T)
		wantErr bool
		check   func(t *testing.T, cfg config.Config)
	}{
		{
			name:  "valid minimal configuration with defaults",
			setup: func(t *testing.T) {},
			check: func(t *testing.T, cfg config.Config) {
				if cfg.AppEnv != "development" {
					t.Errorf("AppEnv = %q, want %q", cfg.AppEnv, "development")
				}
				if cfg.Server.Port != 8080 {
					t.Errorf("Server.Port = %d, want 8080", cfg.Server.Port)
				}
				if cfg.Server.RequestTimeout != 15*time.Second {
					t.Errorf("Server.RequestTimeout = %v, want 15s", cfg.Server.RequestTimeout)
				}
				if cfg.Database.MaxConns != 2 || cfg.Database.MinConns != 0 {
					t.Errorf("Database pool = (%d, %d), want (2, 0)", cfg.Database.MaxConns, cfg.Database.MinConns)
				}
				if cfg.Storage.BucketName != "bucket-portfolio-brian-chandra" {
					t.Errorf("Storage.BucketName = %q, want bucket-portfolio-brian-chandra", cfg.Storage.BucketName)
				}
				if cfg.Storage.EndpointURL != "https://main-demo.storage.c-1.ap-southeast-1.aws.neon.tech" {
					t.Errorf("Storage.EndpointURL = %q, want trimmed URL", cfg.Storage.EndpointURL)
				}
				if cfg.Storage.SignedURLTTL != 5*time.Minute {
					t.Errorf("Storage.SignedURLTTL = %v, want 5m", cfg.Storage.SignedURLTTL)
				}
				if cfg.Storage.OpTimeout != 15*time.Second {
					t.Errorf("Storage.OpTimeout = %v, want 15s", cfg.Storage.OpTimeout)
				}
				if cfg.Auth.JWTTTL != 24*time.Hour {
					t.Errorf("Auth.JWTTTL = %v, want 24h", cfg.Auth.JWTTTL)
				}
				wantOrigins := []string{"https://brianchandra.com", "http://localhost:3000"}
				if !reflect.DeepEqual(cfg.CORS.AllowedOrigins, wantOrigins) {
					t.Errorf("CORS.AllowedOrigins = %v, want %v", cfg.CORS.AllowedOrigins, wantOrigins)
				}
			},
		},
		{
			name: "custom valid overrides",
			setup: func(t *testing.T) {
				t.Setenv("APP_ENV", "production")
				t.Setenv("PORT", "9090")
				t.Setenv("HTTP_READ_HEADER_TIMEOUT", "3s")
				t.Setenv("HTTP_READ_TIMEOUT", "15s")
				t.Setenv("HTTP_WRITE_TIMEOUT", "45s")
				t.Setenv("HTTP_IDLE_TIMEOUT", "90s")
				t.Setenv("HTTP_SHUTDOWN_TIMEOUT", "12s")
				t.Setenv("HTTP_REQUEST_TIMEOUT", "25s")
				t.Setenv("DB_MAX_CONNS", "6")
				t.Setenv("DB_MIN_CONNS", "1")
				t.Setenv("DB_MAX_CONN_LIFETIME", "20m")
				t.Setenv("DB_MAX_CONN_IDLE_TIME", "3m")
				t.Setenv("DB_HEALTH_CHECK_PERIOD", "30s")
				t.Setenv("DB_CONNECT_TIMEOUT", "8s")
				t.Setenv("SIGNED_URL_TTL", "10m")
				t.Setenv("STORAGE_OP_TIMEOUT", "20s")
				t.Setenv("JWT_TTL", "12h")
			},
			check: func(t *testing.T, cfg config.Config) {
				if cfg.AppEnv != "production" || cfg.Server.Port != 9090 {
					t.Errorf("unexpected server/env config: %+v", cfg)
				}
				if cfg.Server.RequestTimeout != 25*time.Second {
					t.Errorf("Server.RequestTimeout = %v, want 25s", cfg.Server.RequestTimeout)
				}
				if cfg.Database.MaxConns != 6 || cfg.Database.MinConns != 1 {
					t.Errorf("unexpected pool config: %+v", cfg.Database)
				}
				if cfg.Storage.SignedURLTTL != 10*time.Minute {
					t.Errorf("Storage.SignedURLTTL = %v, want 10m", cfg.Storage.SignedURLTTL)
				}
				if cfg.Storage.OpTimeout != 20*time.Second {
					t.Errorf("Storage.OpTimeout = %v, want 20s", cfg.Storage.OpTimeout)
				}
				if cfg.Auth.JWTTTL != 12*time.Hour {
					t.Errorf("Auth.JWTTTL = %v, want 12h", cfg.Auth.JWTTTL)
				}
			},
		},
		{
			name:    "non-positive HTTP_REQUEST_TIMEOUT rejected",
			setup:   func(t *testing.T) { t.Setenv("HTTP_REQUEST_TIMEOUT", "0s") },
			wantErr: true,
		},
		{
			name:    "missing DATABASE_URL",
			setup:   func(t *testing.T) { t.Setenv("DATABASE_URL", "") },
			wantErr: true,
		},
		{
			name:    "missing NEON_BUCKET_NAME",
			setup:   func(t *testing.T) { t.Setenv("NEON_BUCKET_NAME", "") },
			wantErr: true,
		},
		{
			name:    "missing NEON_STORAGE_ENDPOINT",
			setup:   func(t *testing.T) { t.Setenv("NEON_STORAGE_ENDPOINT", "") },
			wantErr: true,
		},
		{
			name:    "invalid NEON_STORAGE_ENDPOINT",
			setup:   func(t *testing.T) { t.Setenv("NEON_STORAGE_ENDPOINT", "ftp://invalid.example?x=1") },
			wantErr: true,
		},
		{
			name:    "missing NEON_STORAGE_REGION",
			setup:   func(t *testing.T) { t.Setenv("NEON_STORAGE_REGION", "") },
			wantErr: true,
		},
		{
			name:    "missing NEON_STORAGE_ACCESS_KEY",
			setup:   func(t *testing.T) { t.Setenv("NEON_STORAGE_ACCESS_KEY", "") },
			wantErr: true,
		},
		{
			name:    "missing NEON_STORAGE_SECRET_KEY",
			setup:   func(t *testing.T) { t.Setenv("NEON_STORAGE_SECRET_KEY", "") },
			wantErr: true,
		},
		{
			name:    "missing JWT_SECRET",
			setup:   func(t *testing.T) { t.Setenv("JWT_SECRET", "") },
			wantErr: true,
		},
		{
			name:    "short JWT_SECRET",
			setup:   func(t *testing.T) { t.Setenv("JWT_SECRET", "too-short-secret") },
			wantErr: true,
		},
		{
			name:    "non-positive JWT_TTL rejected",
			setup:   func(t *testing.T) { t.Setenv("JWT_TTL", "0s") },
			wantErr: true,
		},
		{
			name:    "too long JWT_TTL rejected",
			setup:   func(t *testing.T) { t.Setenv("JWT_TTL", "100h") },
			wantErr: true,
		},
		{
			name:    "missing CORS_ALLOWED_ORIGINS",
			setup:   func(t *testing.T) { t.Setenv("CORS_ALLOWED_ORIGINS", "") },
			wantErr: true,
		},
		{
			name:    "wildcard CORS_ALLOWED_ORIGINS rejected",
			setup:   func(t *testing.T) { t.Setenv("CORS_ALLOWED_ORIGINS", "*") },
			wantErr: true,
		},
		{
			name:    "malformed CORS_ALLOWED_ORIGINS rejected",
			setup:   func(t *testing.T) { t.Setenv("CORS_ALLOWED_ORIGINS", "https://brianchandra.com/admin") },
			wantErr: true,
		},
		{
			name:    "non-positive SIGNED_URL_TTL rejected",
			setup:   func(t *testing.T) { t.Setenv("SIGNED_URL_TTL", "0s") },
			wantErr: true,
		},
		{
			name:    "too long SIGNED_URL_TTL rejected",
			setup:   func(t *testing.T) { t.Setenv("SIGNED_URL_TTL", "20m") },
			wantErr: true,
		},
		{
			name:    "non-positive STORAGE_OP_TIMEOUT rejected",
			setup:   func(t *testing.T) { t.Setenv("STORAGE_OP_TIMEOUT", "0s") },
			wantErr: true,
		},
		{
			name: "DB_MIN_CONNS greater than DB_MAX_CONNS rejected",
			setup: func(t *testing.T) {
				t.Setenv("DB_MAX_CONNS", "3")
				t.Setenv("DB_MIN_CONNS", "4")
			},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			setBaseEnv(t)
			tc.setup(t)

			cfg, err := config.Load()
			if (err != nil) != tc.wantErr {
				t.Fatalf("Load() error = %v, wantErr = %v", err, tc.wantErr)
			}
			if !tc.wantErr && tc.check != nil {
				tc.check(t, cfg)
			}
		})
	}
}

func TestConfigLogValueRedactsSecrets(t *testing.T) {
	setBaseEnv(t)

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}

	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	logger.Info("startup", "config", cfg)

	logged := buf.String()
	for _, secret := range []string{
		"supersecret",
		"0123456789abcdef0123456789abcdef",
		"nak_test_key_id",
		"nsk_test_secret_key",
	} {
		if strings.Contains(logged, secret) {
			t.Fatalf("logged output leaked secret %q: %s", secret, logged)
		}
	}
	if !strings.Contains(logged, "[REDACTED]") {
		t.Fatalf("logged output missing [REDACTED] marker: %s", logged)
	}
}
