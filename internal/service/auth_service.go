package service

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/bcrypt"

	"portfolio-brian-backend/internal/repository"
)

const (
	jwtIssuer   = "portfolio-brian-backend"
	jwtAudience = "portfolio-brian-cms"

	argonMemory      uint32 = 64 * 1024
	argonIterations  uint32 = 3
	argonParallelism uint8  = 2
	argonSaltLen            = 16
	argonKeyLen      uint32 = 32

	minPasswordLen = 8
	maxPasswordLen = 1024

	// Precomputed Argon2id PHC string (16-byte salt, 32-byte digest) used for timing-safe
	// unknown-username login verification without paying Argon2id CPU/RAM cost on cold start.
	dummyArgon2idHash = "$argon2id$v=19$m=65536,t=3,p=2$MDEyMzQ1Njc4OWFiY2RlZg$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
)

var (
	// ErrInvalidCredentials indicates missing or non-matching login credentials.
	ErrInvalidCredentials = errors.New("invalid username or password")
	// ErrInvalidToken indicates a malformed, expired, or invalidly signed JWT.
	ErrInvalidToken = errors.New("invalid or expired token")
	// ErrAdminNotFound indicates the authenticated admin account no longer exists.
	ErrAdminNotFound = errors.New("admin account not found")
	// ErrInvalidPassword indicates a password fails minimum or maximum length bounds.
	ErrInvalidPassword = errors.New("password length must be between 8 and 1024 bytes")
)

// AdminUserRepository defines data access needed by AuthService.
type AdminUserRepository interface {
	FindByUsername(ctx context.Context, username string) (repository.AdminUser, error)
	FindByID(ctx context.Context, id string) (repository.AdminUser, error)
}

// AdminProfile represents sanitized admin information safe to return in HTTP responses.
type AdminProfile struct {
	ID        string    `json:"id"`
	Username  string    `json:"username"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// LoginResult is returned on successful admin authentication.
type LoginResult struct {
	AccessToken string       `json:"access_token"`
	TokenType   string       `json:"token_type"`
	ExpiresAt   time.Time    `json:"expires_at"`
	Admin       AdminProfile `json:"admin"`
}

// TokenClaims holds verified claims extracted from a CMS admin JWT.
type TokenClaims struct {
	AdminID   string
	Username  string
	ExpiresAt time.Time
}

type adminJWTClaims struct {
	Username string `json:"username"`
	jwt.RegisteredClaims
}

// AuthService manages admin password verification, JWT issuance/validation, and profile retrieval.
type AuthService struct {
	repo      AdminUserRepository
	jwtSecret []byte
	tokenTTL  time.Duration
	dummyHash string
}

// NewAuthService constructs an AuthService with validated signing configuration.
func NewAuthService(repo AdminUserRepository, jwtSecret string, tokenTTL time.Duration) (*AuthService, error) {
	if repo == nil {
		return nil, errors.New("auth service: repository is required")
	}
	if len(jwtSecret) < 32 {
		return nil, errors.New("auth service: jwt secret must be at least 32 characters")
	}
	if tokenTTL <= 0 {
		return nil, errors.New("auth service: token TTL must be positive")
	}

	return &AuthService{
		repo:      repo,
		jwtSecret: []byte(jwtSecret),
		tokenTTL:  tokenTTL,
		dummyHash: dummyArgon2idHash,
	}, nil
}

// HashPassword hashes a plaintext password with Argon2id using a random 16-byte salt
// and returns a standard PHC string.
func HashPassword(password string) (string, error) {
	if len(password) < minPasswordLen || len(password) > maxPasswordLen {
		return "", ErrInvalidPassword
	}

	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}

	hash := argon2.IDKey([]byte(password), salt, argonIterations, argonMemory, argonParallelism, argonKeyLen)

	b64Salt := base64.RawStdEncoding.EncodeToString(salt)
	b64Hash := base64.RawStdEncoding.EncodeToString(hash)

	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonIterations, argonParallelism, b64Salt, b64Hash), nil
}

// VerifyPassword verifies a plaintext password against an Argon2id PHC hash or a bcrypt ($2a$/$2b$/$2y$) hash.
func VerifyPassword(password, encodedHash string) (bool, error) {
	if password == "" || len(password) > maxPasswordLen {
		return false, nil
	}

	switch {
	case strings.HasPrefix(encodedHash, "$argon2id$"):
		return verifyArgon2idPassword(password, encodedHash)
	case strings.HasPrefix(encodedHash, "$2a$"),
		strings.HasPrefix(encodedHash, "$2b$"),
		strings.HasPrefix(encodedHash, "$2y$"):
		return verifyBcryptPassword(password, encodedHash)
	default:
		return false, errors.New("unsupported password hash format")
	}
}

func verifyBcryptPassword(password, encodedHash string) (bool, error) {
	normalized := encodedHash
	if strings.HasPrefix(normalized, "$2y$") {
		// Normalize PHP/generator $2y$ prefix so golang.org/x/crypto/bcrypt accepts it identically.
		normalized = "$2b$" + normalized[4:]
	}

	err := bcrypt.CompareHashAndPassword([]byte(normalized), []byte(password))
	if err == nil {
		return true, nil
	}
	if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) || errors.Is(err, bcrypt.ErrPasswordTooLong) {
		return false, nil
	}
	return false, fmt.Errorf("verify bcrypt hash: %w", err)
}

func verifyArgon2idPassword(password, encodedHash string) (bool, error) {
	parts := strings.Split(encodedHash, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return false, errors.New("invalid argon2id hash format")
	}

	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false, errors.New("unsupported argon2id version")
	}

	var memory, iterations uint32
	var parallelism uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &iterations, &parallelism); err != nil {
		return false, errors.New("invalid argon2id parameters")
	}
	if memory == 0 || iterations == 0 || parallelism == 0 {
		return false, errors.New("invalid argon2id parameter values")
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) == 0 {
		return false, errors.New("invalid argon2id salt encoding")
	}

	expectedHash, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(expectedHash) == 0 {
		return false, errors.New("invalid argon2id digest encoding")
	}

	computed := argon2.IDKey([]byte(password), salt, iterations, memory, parallelism, uint32(len(expectedHash)))
	if subtle.ConstantTimeCompare(computed, expectedHash) == 1 {
		return true, nil
	}
	return false, nil
}

// IssueToken signs an HS256 JWT for the authenticated admin user.
func (s *AuthService) IssueToken(adminID, username string) (string, time.Time, error) {
	if strings.TrimSpace(adminID) == "" || strings.TrimSpace(username) == "" {
		return "", time.Time{}, errors.New("issue token: adminID and username are required")
	}

	now := time.Now().UTC()
	expiresAt := now.Add(s.tokenTTL)

	claims := adminJWTClaims{
		Username: username,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   adminID,
			Issuer:    jwtIssuer,
			Audience:  jwt.ClaimStrings{jwtAudience},
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(s.jwtSecret)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("sign jwt: %w", err)
	}

	return signed, expiresAt, nil
}

// ValidateToken verifies the signature, HS256 algorithm, issuer, audience, and timestamps of a JWT.
func (s *AuthService) ValidateToken(tokenString string) (TokenClaims, error) {
	if strings.TrimSpace(tokenString) == "" {
		return TokenClaims{}, ErrInvalidToken
	}

	var parsedClaims adminJWTClaims
	token, err := jwt.ParseWithClaims(
		tokenString,
		&parsedClaims,
		func(t *jwt.Token) (any, error) {
			return s.jwtSecret, nil
		},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(jwtIssuer),
		jwt.WithAudience(jwtAudience),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
	)
	if err != nil || token == nil || !token.Valid {
		return TokenClaims{}, ErrInvalidToken
	}

	if strings.TrimSpace(parsedClaims.Subject) == "" ||
		parsedClaims.ExpiresAt == nil ||
		parsedClaims.IssuedAt == nil ||
		!parsedClaims.ExpiresAt.After(parsedClaims.IssuedAt.Time) {
		return TokenClaims{}, ErrInvalidToken
	}

	return TokenClaims{
		AdminID:   parsedClaims.Subject,
		Username:  parsedClaims.Username,
		ExpiresAt: parsedClaims.ExpiresAt.Time,
	}, nil
}

// Login authenticates an admin user by username and password without leaking which field failed.
func (s *AuthService) Login(ctx context.Context, username, password string) (LoginResult, error) {
	cleanUsername := strings.TrimSpace(username)
	if cleanUsername == "" || password == "" || len(password) > maxPasswordLen {
		return LoginResult{}, ErrInvalidCredentials
	}

	admin, err := s.repo.FindByUsername(ctx, cleanUsername)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			_, _ = VerifyPassword(password, s.dummyHash)
			return LoginResult{}, ErrInvalidCredentials
		}
		return LoginResult{}, fmt.Errorf("lookup admin user: %w", err)
	}

	ok, err := VerifyPassword(password, admin.PasswordHash)
	if err != nil {
		return LoginResult{}, fmt.Errorf("verify admin password: %w", err)
	}
	if !ok {
		return LoginResult{}, ErrInvalidCredentials
	}

	token, expiresAt, err := s.IssueToken(admin.ID, admin.Username)
	if err != nil {
		return LoginResult{}, fmt.Errorf("issue admin token: %w", err)
	}

	return LoginResult{
		AccessToken: token,
		TokenType:   "Bearer",
		ExpiresAt:   expiresAt,
		Admin: AdminProfile{
			ID:        admin.ID,
			Username:  admin.Username,
			CreatedAt: admin.CreatedAt,
			UpdatedAt: admin.UpdatedAt,
		},
	}, nil
}

// GetProfile returns the sanitized profile of the authenticated admin user.
func (s *AuthService) GetProfile(ctx context.Context, adminID string) (AdminProfile, error) {
	cleanID := strings.TrimSpace(adminID)
	if !isValidUUID(cleanID) {
		return AdminProfile{}, ErrAdminNotFound
	}

	admin, err := s.repo.FindByID(ctx, cleanID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return AdminProfile{}, ErrAdminNotFound
		}
		return AdminProfile{}, fmt.Errorf("get admin profile: %w", err)
	}

	return AdminProfile{
		ID:        admin.ID,
		Username:  admin.Username,
		CreatedAt: admin.CreatedAt,
		UpdatedAt: admin.UpdatedAt,
	}, nil
}

func isValidUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := 0; i < len(s); i++ {
		switch i {
		case 8, 13, 18, 23:
			if s[i] != '-' {
				return false
			}
		default:
			c := s[i]
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
				return false
			}
		}
	}
	return true
}
