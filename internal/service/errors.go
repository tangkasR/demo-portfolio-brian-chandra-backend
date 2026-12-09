package service

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

const (
	defaultListLimit = 50
	maxListLimit     = 100
)

// ErrNotFound indicates a requested domain resource does not exist.
var ErrNotFound = errors.New("resource not found")

// ErrConflict indicates a uniqueness conflict (such as a duplicate project slug).
var ErrConflict = errors.New("resource already exists")

var (
	// ErrForbidden indicates an authenticated user lacks the required permission.
	ErrForbidden = errors.New("forbidden: missing required permission")
	// ErrSessionInvalid indicates a missing, expired, disabled, or revoked admin session.
	ErrSessionInvalid = errors.New("session is invalid or has been revoked")
	// ErrAccountDisabled indicates an admin account is deactivated.
	ErrAccountDisabled = errors.New("account is disabled")
)

var (
	// ErrShareLinkInactive indicates the client share link has been deactivated.
	ErrShareLinkInactive = errors.New("share link is inactive")
	// ErrShareLinkExpired indicates the client share link has passed its expiration timestamp.
	ErrShareLinkExpired = errors.New("share link has expired")
	// ErrIPBlocked indicates the requesting IP address is blocked on this share link.
	ErrIPBlocked = errors.New("access blocked for this IP address")
	// ErrIPExpired indicates the per-IP access window for this IP address has expired.
	ErrIPExpired = errors.New("access expired for this IP address")
	// ErrStrictIPPolicy indicates a new IP attempted to access a strict-policy share link.
	ErrStrictIPPolicy = errors.New("access denied by strict IP policy")
)

// ValidationError represents a client-fixable input validation failure.
type ValidationError struct {
	Message string
}

func (e ValidationError) Error() string {
	return e.Message
}

// ConflictError represents a domain conflict or anti-lockout constraint violation (HTTP 409).
type ConflictError struct {
	Message string
}

func (e ConflictError) Error() string {
	return e.Message
}

func (e ConflictError) Is(target error) bool {
	return target == ErrConflict
}

func normalizePagination(limit, offset int) (int, int) {
	if limit <= 0 {
		limit = defaultListLimit
	}
	if limit > maxListLimit {
		limit = maxListLimit
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

func normalizeOptionalString(val *string, maxLen int, field string) (*string, error) {
	if val == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*val)
	if trimmed == "" {
		return nil, nil
	}
	if len(trimmed) > maxLen {
		return nil, ValidationError{Message: fmt.Sprintf("%s must not exceed %d characters", field, maxLen)}
	}
	return &trimmed, nil
}

func normalizeOptionalHTTPURL(val *string, maxLen int, field string) (*string, error) {
	clean, err := normalizeOptionalString(val, maxLen, field)
	if err != nil || clean == nil {
		return clean, err
	}

	parsed, err := url.Parse(*clean)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, ValidationError{Message: fmt.Sprintf("%s must be a valid http or https URL", field)}
	}

	return clean, nil
}

func boolOrDefault(val *bool, fallback bool) bool {
	if val != nil {
		return *val
	}
	return fallback
}
