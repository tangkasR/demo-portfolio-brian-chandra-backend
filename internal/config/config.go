// Package config loads and validates runtime configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	defaultAppEnv            = "development"
	defaultPort              = 8080
	defaultReadHeaderTimeout = 5 * time.Second
	defaultReadTimeout       = 10 * time.Second
	defaultWriteTimeout      = 30 * time.Second
	defaultIdleTimeout       = 60 * time.Second
	defaultShutdownTimeout   = 10 * time.Second
	defaultRequestTimeout    = 15 * time.Second

	defaultDBMaxConns          int32 = 2
	defaultDBMinConns          int32 = 0
	defaultDBMaxConnLifetime         = 15 * time.Minute
	defaultDBMaxConnIdleTime         = 2 * time.Minute
	defaultDBHealthCheckPeriod       = 1 * time.Minute
	defaultDBConnectTimeout          = 10 * time.Second

	defaultStorageSignedURLTTL = 5 * time.Minute
	maxStorageSignedURLTTL     = 15 * time.Minute
	defaultStorageOpTimeout    = 15 * time.Second
	defaultJWTTTL              = 24 * time.Hour
	maxJWTTTL                  = 72 * time.Hour
	minJWTSecretBytes          = 32
	maxDBMaxConns              = 20
)

// Config holds validated application configuration grouped by subsystem.
type Config struct {
	AppEnv   string
	Server   ServerConfig
	Database DatabaseConfig
	Storage  StorageConfig
	Auth     AuthConfig
	CORS     CORSConfig
}

// ServerConfig holds HTTP server network and timeout parameters.
type ServerConfig struct {
	Port              int
	ReadHeaderTimeout time.Duration
	ReadTimeout       time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
	ShutdownTimeout   time.Duration
	RequestTimeout    time.Duration
}

// DatabaseConfig holds PostgreSQL connection string and serverless pool tuning.
type DatabaseConfig struct {
	URL               string
	MaxConns          int32
	MinConns          int32
	MaxConnLifetime   time.Duration
	MaxConnIdleTime   time.Duration
	HealthCheckPeriod time.Duration
	ConnectTimeout    time.Duration
}

// StorageConfig holds private Neon Object Storage (S3-compatible) configuration.
type StorageConfig struct {
	BucketName      string
	EndpointURL     string
	Region          string
	AccessKeyID     string
	SecretAccessKey string
	SignedURLTTL    time.Duration
	OpTimeout       time.Duration
}

// AuthConfig holds authentication secret and token lifetime configuration.
type AuthConfig struct {
	JWTSecret string
	JWTTTL    time.Duration
}

// CORSConfig holds explicit allowed browser origins.
type CORSConfig struct {
	AllowedOrigins []string
}

// LogValue implements slog.LogValuer while redacting sensitive secrets.
func (c Config) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("app_env", c.AppEnv),
		slog.Group("server",
			slog.Int("port", c.Server.Port),
			slog.Duration("read_header_timeout", c.Server.ReadHeaderTimeout),
			slog.Duration("read_timeout", c.Server.ReadTimeout),
			slog.Duration("write_timeout", c.Server.WriteTimeout),
			slog.Duration("idle_timeout", c.Server.IdleTimeout),
			slog.Duration("shutdown_timeout", c.Server.ShutdownTimeout),
			slog.Duration("request_timeout", c.Server.RequestTimeout),
		),
		slog.Group("database",
			slog.String("url", "[REDACTED]"),
			slog.Int("max_conns", int(c.Database.MaxConns)),
			slog.Int("min_conns", int(c.Database.MinConns)),
			slog.Duration("max_conn_lifetime", c.Database.MaxConnLifetime),
			slog.Duration("max_conn_idle_time", c.Database.MaxConnIdleTime),
			slog.Duration("health_check_period", c.Database.HealthCheckPeriod),
			slog.Duration("connect_timeout", c.Database.ConnectTimeout),
		),
		slog.Group("storage",
			slog.String("bucket_name", c.Storage.BucketName),
			slog.String("endpoint_url", c.Storage.EndpointURL),
			slog.String("region", c.Storage.Region),
			slog.String("access_key_id", "[REDACTED]"),
			slog.String("secret_access_key", "[REDACTED]"),
			slog.Duration("signed_url_ttl", c.Storage.SignedURLTTL),
			slog.Duration("op_timeout", c.Storage.OpTimeout),
		),
		slog.Group("auth",
			slog.String("jwt_secret", "[REDACTED]"),
			slog.Duration("jwt_ttl", c.Auth.JWTTTL),
		),
		slog.Group("cors",
			slog.Any("allowed_origins", c.CORS.AllowedOrigins),
		),
	)
}

// Load reads configuration from environment variables and validates all constraints.
func Load() (Config, error) {
	var errs []error

	appEnv := strings.TrimSpace(os.Getenv("APP_ENV"))
	if appEnv == "" {
		appEnv = defaultAppEnv
	}

	port := parseIntEnv("PORT", defaultPort, &errs)
	if port < 1 || port > 65535 {
		errs = append(errs, errors.New("PORT must be between 1 and 65535"))
	}

	readHeaderTimeout := parsePositiveDurationEnv("HTTP_READ_HEADER_TIMEOUT", defaultReadHeaderTimeout, &errs)
	readTimeout := parsePositiveDurationEnv("HTTP_READ_TIMEOUT", defaultReadTimeout, &errs)
	writeTimeout := parsePositiveDurationEnv("HTTP_WRITE_TIMEOUT", defaultWriteTimeout, &errs)
	idleTimeout := parsePositiveDurationEnv("HTTP_IDLE_TIMEOUT", defaultIdleTimeout, &errs)
	shutdownTimeout := parsePositiveDurationEnv("HTTP_SHUTDOWN_TIMEOUT", defaultShutdownTimeout, &errs)
	requestTimeout := parsePositiveDurationEnv("HTTP_REQUEST_TIMEOUT", defaultRequestTimeout, &errs)

	dbURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dbURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}

	dbMaxConns := parseInt32Env("DB_MAX_CONNS", defaultDBMaxConns, &errs)
	if dbMaxConns < 1 || dbMaxConns > maxDBMaxConns {
		errs = append(errs, fmt.Errorf("DB_MAX_CONNS must be between 1 and %d", maxDBMaxConns))
	}

	dbMinConns := parseInt32Env("DB_MIN_CONNS", defaultDBMinConns, &errs)
	if dbMinConns < 0 || dbMinConns > dbMaxConns {
		errs = append(errs, errors.New("DB_MIN_CONNS must be between 0 and DB_MAX_CONNS"))
	}

	dbMaxConnLifetime := parsePositiveDurationEnv("DB_MAX_CONN_LIFETIME", defaultDBMaxConnLifetime, &errs)
	dbMaxConnIdleTime := parsePositiveDurationEnv("DB_MAX_CONN_IDLE_TIME", defaultDBMaxConnIdleTime, &errs)
	dbHealthCheckPeriod := parsePositiveDurationEnv("DB_HEALTH_CHECK_PERIOD", defaultDBHealthCheckPeriod, &errs)
	dbConnectTimeout := parsePositiveDurationEnv("DB_CONNECT_TIMEOUT", defaultDBConnectTimeout, &errs)

	storageBucket := strings.TrimSpace(os.Getenv("NEON_BUCKET_NAME"))
	if storageBucket == "" {
		errs = append(errs, errors.New("NEON_BUCKET_NAME is required"))
	}

	storageEndpoint := parseStorageEndpointEnv("NEON_STORAGE_ENDPOINT", &errs)

	storageRegion := strings.TrimSpace(os.Getenv("NEON_STORAGE_REGION"))
	if storageRegion == "" {
		errs = append(errs, errors.New("NEON_STORAGE_REGION is required"))
	}

	storageAccessKeyID := strings.TrimSpace(os.Getenv("NEON_STORAGE_ACCESS_KEY"))
	if storageAccessKeyID == "" {
		errs = append(errs, errors.New("NEON_STORAGE_ACCESS_KEY is required"))
	}

	storageSecretAccessKey := strings.TrimSpace(os.Getenv("NEON_STORAGE_SECRET_KEY"))
	if storageSecretAccessKey == "" {
		errs = append(errs, errors.New("NEON_STORAGE_SECRET_KEY is required"))
	}

	signedURLTTL := parsePositiveDurationEnv("SIGNED_URL_TTL", defaultStorageSignedURLTTL, &errs)
	if signedURLTTL > maxStorageSignedURLTTL {
		errs = append(errs, fmt.Errorf("SIGNED_URL_TTL must not exceed %s", maxStorageSignedURLTTL))
	}

	storageOpTimeout := parsePositiveDurationEnv("STORAGE_OP_TIMEOUT", defaultStorageOpTimeout, &errs)

	jwtSecret := strings.TrimSpace(os.Getenv("JWT_SECRET"))
	if jwtSecret == "" {
		errs = append(errs, errors.New("JWT_SECRET is required"))
	} else if len(jwtSecret) < minJWTSecretBytes {
		errs = append(errs, fmt.Errorf("JWT_SECRET must be at least %d characters", minJWTSecretBytes))
	}

	jwtTTL := parsePositiveDurationEnv("JWT_TTL", defaultJWTTTL, &errs)
	if jwtTTL > maxJWTTTL {
		errs = append(errs, fmt.Errorf("JWT_TTL must not exceed %s", maxJWTTTL))
	}

	allowedOrigins := parseAllowedOrigins(os.Getenv("CORS_ALLOWED_ORIGINS"), &errs)

	if len(errs) > 0 {
		return Config{}, fmt.Errorf("load configuration: %w", errors.Join(errs...))
	}

	return Config{
		AppEnv: appEnv,
		Server: ServerConfig{
			Port:              port,
			ReadHeaderTimeout: readHeaderTimeout,
			ReadTimeout:       readTimeout,
			WriteTimeout:      writeTimeout,
			IdleTimeout:       idleTimeout,
			ShutdownTimeout:   shutdownTimeout,
			RequestTimeout:    requestTimeout,
		},
		Database: DatabaseConfig{
			URL:               dbURL,
			MaxConns:          dbMaxConns,
			MinConns:          dbMinConns,
			MaxConnLifetime:   dbMaxConnLifetime,
			MaxConnIdleTime:   dbMaxConnIdleTime,
			HealthCheckPeriod: dbHealthCheckPeriod,
			ConnectTimeout:    dbConnectTimeout,
		},
		Storage: StorageConfig{
			BucketName:      storageBucket,
			EndpointURL:     storageEndpoint,
			Region:          storageRegion,
			AccessKeyID:     storageAccessKeyID,
			SecretAccessKey: storageSecretAccessKey,
			SignedURLTTL:    signedURLTTL,
			OpTimeout:       storageOpTimeout,
		},
		Auth: AuthConfig{
			JWTSecret: jwtSecret,
			JWTTTL:    jwtTTL,
		},
		CORS: CORSConfig{
			AllowedOrigins: allowedOrigins,
		},
	}, nil
}

func parseStorageEndpointEnv(key string, errs *[]error) string {
	raw := strings.TrimRight(strings.TrimSpace(os.Getenv(key)), "/")
	if raw == "" {
		*errs = append(*errs, fmt.Errorf("%s is required", key))
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		*errs = append(*errs, fmt.Errorf("%s must be a valid http or https endpoint URL", key))
		return ""
	}
	return raw
}

func parseIntEnv(key string, fallback int, errs *[]error) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		*errs = append(*errs, fmt.Errorf("%s must be a valid integer", key))
		return fallback
	}
	return v
}

func parseInt32Env(key string, fallback int32, errs *[]error) int32 {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.ParseInt(raw, 10, 32)
	if err != nil {
		*errs = append(*errs, fmt.Errorf("%s must be a valid 32-bit integer", key))
		return fallback
	}
	return int32(v)
}

func parsePositiveDurationEnv(key string, fallback time.Duration, errs *[]error) time.Duration {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		*errs = append(*errs, fmt.Errorf("%s must be a positive duration", key))
		return fallback
	}
	return d
}

func parseAllowedOrigins(raw string, errs *[]error) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		*errs = append(*errs, errors.New("CORS_ALLOWED_ORIGINS is required"))
		return nil
	}

	parts := strings.Split(trimmed, ",")
	origins := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))

	for _, part := range parts {
		origin := strings.TrimRight(strings.TrimSpace(part), "/")
		if origin == "" {
			*errs = append(*errs, errors.New("CORS_ALLOWED_ORIGINS contains an empty origin entry"))
			continue
		}
		if origin == "*" {
			*errs = append(*errs, errors.New("CORS_ALLOWED_ORIGINS must not contain wildcard '*'"))
			continue
		}
		parsed, err := url.Parse(origin)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
			*errs = append(*errs, fmt.Errorf("CORS_ALLOWED_ORIGINS contains invalid origin %q", origin))
			continue
		}
		normalized := parsed.Scheme + "://" + parsed.Host
		if _, exists := seen[normalized]; !exists {
			seen[normalized] = struct{}{}
			origins = append(origins, normalized)
		}
	}

	return origins
}
