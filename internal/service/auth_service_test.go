package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"portfolio-brian-backend/internal/repository"
	"portfolio-brian-backend/internal/service"
)

type stubAdminRepo struct {
	usersByName map[string]repository.AdminUser
	usersByID   map[string]repository.AdminUser
	rolesByUser map[string][]repository.RoleSummary
	permsByUser map[string][]string
	err         error
	lastLoginAt *time.Time
}

func (s *stubAdminRepo) FindByUsername(ctx context.Context, username string) (repository.AdminUser, error) {
	if s.err != nil {
		return repository.AdminUser{}, s.err
	}
	u, ok := s.usersByName[username]
	if !ok {
		return repository.AdminUser{}, repository.ErrNotFound
	}
	return u, nil
}

func (s *stubAdminRepo) FindByID(ctx context.Context, id string) (repository.AdminUser, error) {
	if s.err != nil {
		return repository.AdminUser{}, s.err
	}
	u, ok := s.usersByID[id]
	if !ok {
		return repository.AdminUser{}, repository.ErrNotFound
	}
	return u, nil
}

func (s *stubAdminRepo) GetActiveRolesAndPermissions(ctx context.Context, userID string) ([]repository.RoleSummary, []string, error) {
	if s.err != nil {
		return nil, nil, s.err
	}
	return s.rolesByUser[userID], s.permsByUser[userID], nil
}

func (s *stubAdminRepo) UpdateLastLoginAt(ctx context.Context, userID string, at time.Time) error {
	s.lastLoginAt = &at
	return nil
}

func (s *stubAdminRepo) IncrementTokenVersion(ctx context.Context, userID string) error {
	u, ok := s.usersByID[userID]
	if !ok {
		return repository.ErrNotFound
	}
	u.TokenVersion++
	s.usersByID[userID] = u
	if _, ok := s.usersByName[u.Username]; ok {
		s.usersByName[u.Username] = u
	}
	return nil
}

const testJWTSecret = "0123456789abcdef0123456789abcdef"

func TestHashAndVerifyPassword(t *testing.T) {
	hash1, err := service.HashPassword("StrongPassphrase!2026")
	if err != nil {
		t.Fatalf("HashPassword() unexpected error: %v", err)
	}
	hash2, err := service.HashPassword("StrongPassphrase!2026")
	if err != nil {
		t.Fatalf("HashPassword() unexpected error: %v", err)
	}
	if hash1 == hash2 {
		t.Fatal("HashPassword() produced identical hashes for the same password (salt not random)")
	}
	if !strings.HasPrefix(hash1, "$argon2id$v=19$") {
		t.Fatalf("unexpected hash prefix: %q", hash1)
	}

	tests := []struct {
		name     string
		password string
		hash     string
		wantOK   bool
		wantErr  bool
	}{
		{
			name:     "matching password",
			password: "StrongPassphrase!2026",
			hash:     hash1,
			wantOK:   true,
		},
		{
			name:     "wrong password",
			password: "WrongPassphrase!2026",
			hash:     hash1,
			wantOK:   false,
		},
		{
			name:     "malformed hash format",
			password: "StrongPassphrase!2026",
			hash:     "$bcrypt$invalid",
			wantErr:  true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ok, err := service.VerifyPassword(tc.password, tc.hash)
			if (err != nil) != tc.wantErr {
				t.Fatalf("VerifyPassword() error = %v, wantErr = %v", err, tc.wantErr)
			}
			if ok != tc.wantOK {
				t.Errorf("VerifyPassword() = %v, want %v", ok, tc.wantOK)
			}
		})
	}

	if _, err := service.HashPassword("short"); !errors.Is(err, service.ErrInvalidPassword) {
		t.Errorf("short password error = %v, want ErrInvalidPassword", err)
	}
	if _, err := service.HashPassword(strings.Repeat("a", 1025)); !errors.Is(err, service.ErrInvalidPassword) {
		t.Errorf("oversized password error = %v, want ErrInvalidPassword", err)
	}
}

func TestVerifyPasswordBcrypt(t *testing.T) {
	rawBcrypt, err := bcrypt.GenerateFromPassword([]byte("BcryptSecret#2026"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("bcrypt.GenerateFromPassword() unexpected error: %v", err)
	}
	bcrypt2aHash := string(rawBcrypt)
	bcrypt2yHash := "$2y$" + bcrypt2aHash[4:]

	tests := []struct {
		name     string
		password string
		hash     string
		wantOK   bool
		wantErr  bool
	}{
		{
			name:     "matching bcrypt $2a$ hash",
			password: "BcryptSecret#2026",
			hash:     bcrypt2aHash,
			wantOK:   true,
		},
		{
			name:     "wrong password against bcrypt $2a$ hash",
			password: "WrongSecret#2026",
			hash:     bcrypt2aHash,
			wantOK:   false,
		},
		{
			name:     "matching bcrypt $2y$ generator hash",
			password: "BcryptSecret#2026",
			hash:     bcrypt2yHash,
			wantOK:   true,
		},
		{
			name:     "wrong password against bcrypt $2y$ hash",
			password: "WrongSecret#2026",
			hash:     bcrypt2yHash,
			wantOK:   false,
		},
		{
			name:     "password longer than 72 bytes returns false without error",
			password: strings.Repeat("a", 80),
			hash:     bcrypt2aHash,
			wantOK:   false,
		},
		{
			name:     "malformed bcrypt hash returns error",
			password: "BcryptSecret#2026",
			hash:     "$2b$invalid",
			wantErr:  true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ok, err := service.VerifyPassword(tc.password, tc.hash)
			if (err != nil) != tc.wantErr {
				t.Fatalf("VerifyPassword() error = %v, wantErr = %v", err, tc.wantErr)
			}
			if ok != tc.wantOK {
				t.Errorf("VerifyPassword() = %v, want %v", ok, tc.wantOK)
			}
		})
	}
}

func TestIssueAndValidateToken(t *testing.T) {
	svc, err := service.NewAuthService(&stubAdminRepo{}, testJWTSecret, 24*time.Hour)
	if err != nil {
		t.Fatalf("NewAuthService() unexpected error: %v", err)
	}

	adminID := "11111111-1111-1111-1111-111111111111"
	validToken, expiresAt, err := svc.IssueToken(adminID, "brian", 3)
	if err != nil {
		t.Fatalf("IssueToken() unexpected error: %v", err)
	}
	if expiresAt.Before(time.Now().UTC().Add(23 * time.Hour)) {
		t.Fatalf("unexpected expiresAt: %v", expiresAt)
	}

	otherSvc, _ := service.NewAuthService(&stubAdminRepo{}, "fedcba9876543210fedcba9876543210", 24*time.Hour)
	wrongSecretToken, _, _ := otherSvc.IssueToken(adminID, "brian", 1)

	hs512Token, _ := jwt.NewWithClaims(jwt.SigningMethodHS512, struct {
		Username     string `json:"username"`
		TokenVersion int    `json:"tv"`
		jwt.RegisteredClaims
	}{
		Username:     "brian",
		TokenVersion: 1,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   adminID,
			Issuer:    "portfolio-brian-backend",
			Audience:  jwt.ClaimStrings{"portfolio-brian-cms"},
			IssuedAt:  jwt.NewNumericDate(time.Now().UTC()),
			ExpiresAt: jwt.NewNumericDate(time.Now().UTC().Add(time.Hour)),
		},
	}).SignedString([]byte(testJWTSecret))

	expiredToken, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, struct {
		Username     string `json:"username"`
		TokenVersion int    `json:"tv"`
		jwt.RegisteredClaims
	}{
		Username:     "brian",
		TokenVersion: 1,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   adminID,
			Issuer:    "portfolio-brian-backend",
			Audience:  jwt.ClaimStrings{"portfolio-brian-cms"},
			IssuedAt:  jwt.NewNumericDate(time.Now().UTC().Add(-2 * time.Hour)),
			ExpiresAt: jwt.NewNumericDate(time.Now().UTC().Add(-1 * time.Hour)),
		},
	}).SignedString([]byte(testJWTSecret))

	wrongAudToken, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, struct {
		Username     string `json:"username"`
		TokenVersion int    `json:"tv"`
		jwt.RegisteredClaims
	}{
		Username:     "brian",
		TokenVersion: 1,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   adminID,
			Issuer:    "portfolio-brian-backend",
			Audience:  jwt.ClaimStrings{"other-audience"},
			IssuedAt:  jwt.NewNumericDate(time.Now().UTC()),
			ExpiresAt: jwt.NewNumericDate(time.Now().UTC().Add(time.Hour)),
		},
	}).SignedString([]byte(testJWTSecret))

	tests := []struct {
		name    string
		token   string
		wantErr bool
	}{
		{name: "valid token", token: validToken},
		{name: "empty token", token: "", wantErr: true},
		{name: "tampered token", token: validToken + "x", wantErr: true},
		{name: "wrong secret", token: wrongSecretToken, wantErr: true},
		{name: "disallowed HS512 algorithm", token: hs512Token, wantErr: true},
		{name: "expired token", token: expiredToken, wantErr: true},
		{name: "wrong audience", token: wrongAudToken, wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			claims, err := svc.ValidateToken(tc.token)
			if (err != nil) != tc.wantErr {
				t.Fatalf("ValidateToken() error = %v, wantErr = %v", err, tc.wantErr)
			}
			if !tc.wantErr {
				if claims.AdminID != adminID || claims.Username != "brian" || claims.TokenVersion != 3 {
					t.Errorf("unexpected claims: %+v", claims)
				}
			} else if !errors.Is(err, service.ErrInvalidToken) {
				t.Errorf("expected ErrInvalidToken, got %v", err)
			}
		})
	}
}

func TestAuthServiceLoginAuthenticateLogoutAndGetProfile(t *testing.T) {
	hash, err := service.HashPassword("CorrectPassword#2026")
	if err != nil {
		t.Fatalf("HashPassword() unexpected error: %v", err)
	}

	adminID := "22222222-2222-4222-8222-222222222222"
	editorID := "33333333-3333-4333-8333-333333333333"
	now := time.Now().UTC()
	user := repository.AdminUser{
		ID:           adminID,
		Username:     "brian",
		PasswordHash: hash,
		IsActive:     true,
		IsSuperAdmin: true,
		TokenVersion: 1,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	editor := repository.AdminUser{
		ID:           editorID,
		Username:     "editor",
		PasswordHash: hash,
		IsActive:     false,
		IsSuperAdmin: false,
		TokenVersion: 1,
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	repo := &stubAdminRepo{
		usersByName: map[string]repository.AdminUser{"brian": user, "editor": editor},
		usersByID:   map[string]repository.AdminUser{adminID: user, editorID: editor},
		rolesByUser: map[string][]repository.RoleSummary{
			adminID: {{ID: "r1", Code: "super_admin", Name: "Super Admin", IsSystem: true, IsActive: true}},
		},
		permsByUser: map[string][]string{
			adminID: {"projects:read"},
		},
	}

	svc, err := service.NewAuthService(repo, testJWTSecret, 24*time.Hour)
	if err != nil {
		t.Fatalf("NewAuthService() unexpected error: %v", err)
	}

	t.Run("successful login issues valid JWT with roles and wildcard permission", func(t *testing.T) {
		res, err := svc.Login(context.Background(), " brian ", "CorrectPassword#2026")
		if err != nil {
			t.Fatalf("Login() unexpected error: %v", err)
		}
		if res.TokenType != "Bearer" || res.AccessToken == "" {
			t.Fatalf("unexpected token result: %+v", res)
		}
		if res.Admin.ID != adminID || res.Admin.Username != "brian" || !res.Admin.IsSuperAdmin || res.Admin.Role != "super_admin" {
			t.Errorf("unexpected admin profile: %+v", res.Admin)
		}
		if len(res.Permissions) != 1 || res.Permissions[0] != "*" {
			t.Errorf("expected wildcard permission for super admin, got %v", res.Permissions)
		}
		authCtx, err := svc.AuthenticateToken(context.Background(), res.AccessToken)
		if err != nil || authCtx.UserID != adminID || !authCtx.IsSuperAdmin {
			t.Fatalf("AuthenticateToken failed: ctx=%+v err=%v", authCtx, err)
		}

		// Logout increments token_version and invalidates previous JWT immediately.
		if err := svc.Logout(context.Background(), adminID); err != nil {
			t.Fatalf("Logout() error: %v", err)
		}
		if _, err := svc.AuthenticateToken(context.Background(), res.AccessToken); !errors.Is(err, service.ErrSessionInvalid) {
			t.Fatalf("expected ErrSessionInvalid after logout, got %v", err)
		}
	})

	t.Run("disabled user cannot login", func(t *testing.T) {
		_, err := svc.Login(context.Background(), "editor", "CorrectPassword#2026")
		if !errors.Is(err, service.ErrAccountDisabled) {
			t.Fatalf("expected ErrAccountDisabled, got %v", err)
		}
	})

	t.Run("unknown username returns ErrInvalidCredentials", func(t *testing.T) {
		_, err := svc.Login(context.Background(), "unknown", "CorrectPassword#2026")
		if !errors.Is(err, service.ErrInvalidCredentials) {
			t.Fatalf("expected ErrInvalidCredentials, got %v", err)
		}
	})

	t.Run("wrong password returns ErrInvalidCredentials", func(t *testing.T) {
		_, err := svc.Login(context.Background(), "brian", "WrongPassword#2026")
		if !errors.Is(err, service.ErrInvalidCredentials) {
			t.Fatalf("expected ErrInvalidCredentials, got %v", err)
		}
	})

	t.Run("GetProfile returns profile, roles, and permissions for valid admin", func(t *testing.T) {
		profile, roles, perms, err := svc.GetProfile(context.Background(), adminID)
		if err != nil {
			t.Fatalf("GetProfile() unexpected error: %v", err)
		}
		if profile.ID != adminID || profile.Username != "brian" || len(roles) != 1 || len(perms) != 1 || perms[0] != "*" {
			t.Errorf("unexpected profile/roles/perms: %+v %+v %v", profile, roles, perms)
		}
	})

	t.Run("GetProfile rejects invalid UUID", func(t *testing.T) {
		_, _, _, err := svc.GetProfile(context.Background(), "not-a-uuid")
		if !errors.Is(err, service.ErrAdminNotFound) {
			t.Fatalf("expected ErrAdminNotFound, got %v", err)
		}
	})

	t.Run("GetProfile returns ErrAdminNotFound when missing", func(t *testing.T) {
		_, _, _, err := svc.GetProfile(context.Background(), "44444444-4444-4444-8444-444444444444")
		if !errors.Is(err, service.ErrAdminNotFound) {
			t.Fatalf("expected ErrAdminNotFound, got %v", err)
		}
	})

	t.Run("Login succeeds with bcrypt $2y$ password hash", func(t *testing.T) {
		rawBcrypt, err := bcrypt.GenerateFromPassword([]byte("GeneratorPass!2026"), bcrypt.MinCost)
		if err != nil {
			t.Fatalf("bcrypt.GenerateFromPassword() unexpected error: %v", err)
		}
		bcrypt2y := "$2y$" + string(rawBcrypt)[4:]
		bcryptUser := repository.AdminUser{
			ID:           adminID,
			Username:     "brian-bcrypt",
			PasswordHash: bcrypt2y,
			IsActive:     true,
			TokenVersion: 1,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		bcryptRepo := &stubAdminRepo{
			usersByName: map[string]repository.AdminUser{"brian-bcrypt": bcryptUser},
			usersByID:   map[string]repository.AdminUser{adminID: bcryptUser},
		}
		bcryptSvc, err := service.NewAuthService(bcryptRepo, testJWTSecret, 24*time.Hour)
		if err != nil {
			t.Fatalf("NewAuthService() unexpected error: %v", err)
		}

		res, err := bcryptSvc.Login(context.Background(), "brian-bcrypt", "GeneratorPass!2026")
		if err != nil {
			t.Fatalf("Login() unexpected error: %v", err)
		}
		if res.AccessToken == "" || res.Admin.Username != "brian-bcrypt" {
			t.Errorf("unexpected login result: %+v", res)
		}
	})
}
