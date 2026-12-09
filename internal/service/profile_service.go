package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"strings"
	"time"

	"portfolio-brian-backend/internal/repository"
	"portfolio-brian-backend/internal/storage"
)

// ProfileRepository defines persistence operations needed by ProfileService.
type ProfileRepository interface {
	Get(ctx context.Context) (repository.PersonalInformation, error)
	Upsert(ctx context.Context, info repository.PersonalInformation) (repository.PersonalInformation, error)
}

// ProfileResponse is the public and admin JSON DTO for personal_information.
type ProfileResponse struct {
	BrandName          string    `json:"brand_name"`
	FullName           string    `json:"full_name"`
	Tagline            *string   `json:"tagline"`
	TaglineAdmin       *string   `json:"tagline_admin"`
	Bio                string    `json:"bio"`
	ProfileImageURL    *string   `json:"profile_image_url"`
	ProfileImageWidth  *int      `json:"profile_image_width"`
	ProfileImageHeight *int      `json:"profile_image_height"`
	Email              string    `json:"email"`
	PhoneWhatsApp      *string   `json:"phone_whatsapp"`
	City               *string   `json:"city"`
	InstagramURL       *string   `json:"instagram_url"`
	YouTubeURL         *string   `json:"youtube_url"`
	TikTokURL          *string   `json:"tiktok_url"`
	UpdatedAt          time.Time `json:"updated_at"`
}

// UpsertProfileInput holds input fields and optional image upload or pre-uploaded object_key for PUT /api/admin/profile.
type UpsertProfileInput struct {
	BrandName             string
	FullName              string
	Tagline               *string
	TaglineAdmin          *string
	Bio                   string
	Email                 string
	PhoneWhatsApp         *string
	City                  *string
	InstagramURL          *string
	YouTubeURL            *string
	TikTokURL             *string
	RemoveProfileImage    bool
	Image                 *ImageUpload
	ProfileImageObjectKey *string
	ProfileImageWidth     *int
	ProfileImageHeight    *int
}

// ProfileService manages Brian's single-row profile and private profile photo.
type ProfileService struct {
	repo   ProfileRepository
	store  storage.ObjectStore
	logger *slog.Logger
}

// NewProfileService constructs a ProfileService.
func NewProfileService(repo ProfileRepository, store storage.ObjectStore, logger *slog.Logger) (*ProfileService, error) {
	if repo == nil {
		return nil, errors.New("profile service: repository is required")
	}
	if store == nil {
		return nil, errors.New("profile service: object store is required")
	}
	return &ProfileService{
		repo:   repo,
		store:  store,
		logger: logger,
	}, nil
}

// GetPublic returns the single-row profile with a short-lived presigned image URL if present.
func (s *ProfileService) GetPublic(ctx context.Context) (ProfileResponse, error) {
	info, err := s.repo.Get(ctx)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return ProfileResponse{}, ErrNotFound
		}
		return ProfileResponse{}, fmt.Errorf("get profile: %w", err)
	}

	return s.toResponse(ctx, info)
}

// Upsert creates or updates the single-row profile, handling image upload and orphan cleanup.
func (s *ProfileService) Upsert(ctx context.Context, input UpsertProfileInput) (ProfileResponse, error) {
	record, err := buildValidatedProfileRecord(input)
	if err != nil {
		return ProfileResponse{}, err
	}

	var existing *repository.PersonalInformation
	if prev, err := s.repo.Get(ctx); err == nil {
		existing = &prev
	} else if !errors.Is(err, repository.ErrNotFound) {
		return ProfileResponse{}, fmt.Errorf("load existing profile: %w", err)
	}

	var uploadedKey string
	var oldKeyToDelete string

	if input.Image != nil {
		validated, err := ValidateImageUpload(input.Image.Reader, input.Image.Filename, input.Image.ContentType)
		if err != nil {
			return ProfileResponse{}, err
		}

		newKey, err := GenerateObjectKey("profile", validated.Extension)
		if err != nil {
			return ProfileResponse{}, err
		}

		if err := s.store.Upload(ctx, newKey, validated.ContentType, bytes.NewReader(validated.Data), validated.Size); err != nil {
			return ProfileResponse{}, fmt.Errorf("upload profile image: %w", err)
		}
		uploadedKey = newKey

		w := validated.Width
		h := validated.Height
		record.ProfileImageObjectKey = &newKey
		record.ProfileImageWidth = &w
		record.ProfileImageHeight = &h

		if existing != nil && existing.ProfileImageObjectKey != nil {
			oldKeyToDelete = *existing.ProfileImageObjectKey
		}
	} else if input.RemoveProfileImage {
		record.ProfileImageObjectKey = nil
		record.ProfileImageWidth = nil
		record.ProfileImageHeight = nil
		if existing != nil && existing.ProfileImageObjectKey != nil {
			oldKeyToDelete = *existing.ProfileImageObjectKey
		}
	} else if input.ProfileImageObjectKey != nil && strings.TrimSpace(*input.ProfileImageObjectKey) != "" {
		cleanKey, err := validatePreuploadedImageObjectKey(*input.ProfileImageObjectKey, "profile")
		if err != nil {
			return ProfileResponse{}, err
		}
		w, err := validateOptionalImageDimension(input.ProfileImageWidth, "profile_image_width")
		if err != nil {
			return ProfileResponse{}, err
		}
		h, err := validateOptionalImageDimension(input.ProfileImageHeight, "profile_image_height")
		if err != nil {
			return ProfileResponse{}, err
		}
		record.ProfileImageObjectKey = &cleanKey
		record.ProfileImageWidth = w
		record.ProfileImageHeight = h
		if existing != nil && existing.ProfileImageObjectKey != nil && *existing.ProfileImageObjectKey != cleanKey {
			oldKeyToDelete = *existing.ProfileImageObjectKey
		}
	} else if existing != nil {
		record.ProfileImageObjectKey = existing.ProfileImageObjectKey
		record.ProfileImageWidth = existing.ProfileImageWidth
		record.ProfileImageHeight = existing.ProfileImageHeight
	}

	saved, err := s.repo.Upsert(ctx, record)
	if err != nil {
		if uploadedKey != "" {
			deleteObjectQuietly(ctx, s.store, s.logger, uploadedKey)
		}
		return ProfileResponse{}, fmt.Errorf("upsert profile: %w", err)
	}

	if oldKeyToDelete != "" && oldKeyToDelete != uploadedKey {
		deleteObjectQuietly(ctx, s.store, s.logger, oldKeyToDelete)
	}

	return s.toResponse(ctx, saved)
}

func (s *ProfileService) toResponse(ctx context.Context, info repository.PersonalInformation) (ProfileResponse, error) {
	var signedURL *string
	if info.ProfileImageObjectKey != nil && strings.TrimSpace(*info.ProfileImageObjectKey) != "" {
		urlStr, err := s.store.GenerateSignedURL(ctx, *info.ProfileImageObjectKey)
		if err != nil {
			return ProfileResponse{}, fmt.Errorf("sign profile image URL: %w", err)
		}
		signedURL = &urlStr
	}

	return ProfileResponse{
		BrandName:          info.BrandName,
		FullName:           info.FullName,
		Tagline:            info.Tagline,
		TaglineAdmin:       info.TaglineAdmin,
		Bio:                info.Bio,
		ProfileImageURL:    signedURL,
		ProfileImageWidth:  info.ProfileImageWidth,
		ProfileImageHeight: info.ProfileImageHeight,
		Email:              info.Email,
		PhoneWhatsApp:      info.PhoneWhatsApp,
		City:               info.City,
		InstagramURL:       info.InstagramURL,
		YouTubeURL:         info.YouTubeURL,
		TikTokURL:          info.TikTokURL,
		UpdatedAt:          info.UpdatedAt,
	}, nil
}

func buildValidatedProfileRecord(input UpsertProfileInput) (repository.PersonalInformation, error) {
	brandName := strings.TrimSpace(input.BrandName)
	if brandName == "" {
		brandName = "Brian"
	}
	if len(brandName) > 100 {
		return repository.PersonalInformation{}, ValidationError{Message: "brand_name must not exceed 100 characters"}
	}

	fullName := strings.TrimSpace(input.FullName)
	if fullName == "" || len(fullName) > 150 {
		return repository.PersonalInformation{}, ValidationError{Message: "full_name is required and must not exceed 150 characters"}
	}

	bio := strings.TrimSpace(input.Bio)
	if bio == "" {
		return repository.PersonalInformation{}, ValidationError{Message: "bio is required"}
	}

	email := strings.TrimSpace(input.Email)
	if email == "" || len(email) > 150 {
		return repository.PersonalInformation{}, ValidationError{Message: "email is required and must not exceed 150 characters"}
	}
	if addr, err := mail.ParseAddress(email); err != nil || addr.Address != email {
		return repository.PersonalInformation{}, ValidationError{Message: "email must be a valid email address"}
	}

	tagline, err := normalizeOptionalString(input.Tagline, 255, "tagline")
	if err != nil {
		return repository.PersonalInformation{}, err
	}
	taglineAdmin, err := normalizeOptionalString(input.TaglineAdmin, 255, "tagline_admin")
	if err != nil {
		return repository.PersonalInformation{}, err
	}
	phoneWhatsApp, err := normalizeOptionalString(input.PhoneWhatsApp, 30, "phone_whatsapp")
	if err != nil {
		return repository.PersonalInformation{}, err
	}
	city, err := normalizeOptionalString(input.City, 100, "city")
	if err != nil {
		return repository.PersonalInformation{}, err
	}
	instagramURL, err := normalizeOptionalHTTPURL(input.InstagramURL, 500, "instagram_url")
	if err != nil {
		return repository.PersonalInformation{}, err
	}
	youtubeURL, err := normalizeOptionalHTTPURL(input.YouTubeURL, 500, "youtube_url")
	if err != nil {
		return repository.PersonalInformation{}, err
	}
	tiktokURL, err := normalizeOptionalHTTPURL(input.TikTokURL, 500, "tiktok_url")
	if err != nil {
		return repository.PersonalInformation{}, err
	}

	return repository.PersonalInformation{
		BrandName:     brandName,
		FullName:      fullName,
		Tagline:       tagline,
		TaglineAdmin:  taglineAdmin,
		Bio:           bio,
		Email:         email,
		PhoneWhatsApp: phoneWhatsApp,
		City:          city,
		InstagramURL:  instagramURL,
		YouTubeURL:    youtubeURL,
		TikTokURL:     tiktokURL,
	}, nil
}
