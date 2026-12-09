package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PersonalInformation represents the single-row profile stored in personal_information.
type PersonalInformation struct {
	BrandName             string
	FullName              string
	Tagline               *string
	TaglineAdmin          *string
	Bio                   string
	ProfileImageObjectKey *string
	ProfileImageWidth     *int
	ProfileImageHeight    *int
	Email                 string
	PhoneWhatsApp         *string
	City                  *string
	InstagramURL          *string
	YouTubeURL            *string
	TikTokURL             *string
	UpdatedAt             time.Time
}

// ProfileRepository performs parameterized SQL operations on personal_information.
type ProfileRepository struct {
	pool *pgxpool.Pool
}

// NewProfileRepository constructs a ProfileRepository backed by a pgxpool.Pool.
func NewProfileRepository(pool *pgxpool.Pool) *ProfileRepository {
	return &ProfileRepository{pool: pool}
}

func scanPersonalInformation(scanner interface{ Scan(dest ...any) error }) (PersonalInformation, error) {
	var info PersonalInformation
	err := scanner.Scan(
		&info.BrandName,
		&info.FullName,
		&info.Tagline,
		&info.TaglineAdmin,
		&info.Bio,
		&info.ProfileImageObjectKey,
		&info.ProfileImageWidth,
		&info.ProfileImageHeight,
		&info.Email,
		&info.PhoneWhatsApp,
		&info.City,
		&info.InstagramURL,
		&info.YouTubeURL,
		&info.TikTokURL,
		&info.UpdatedAt,
	)
	return info, err
}

// Get retrieves the single-row personal_information record.
func (r *ProfileRepository) Get(ctx context.Context) (PersonalInformation, error) {
	const query = `
		SELECT brand_name, full_name, tagline, tagline_admin, bio,
		       profile_image_object_key, profile_image_width, profile_image_height,
		       email, phone_whatsapp, city, instagram_url, youtube_url, tiktok_url, updated_at
		FROM personal_information
		WHERE id = TRUE
	`

	info, err := scanPersonalInformation(r.pool.QueryRow(ctx, query))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PersonalInformation{}, ErrNotFound
		}
		return PersonalInformation{}, fmt.Errorf("get personal information: %w", err)
	}

	return info, nil
}

// Upsert inserts or updates the single-row personal_information record (id = TRUE).
func (r *ProfileRepository) Upsert(ctx context.Context, info PersonalInformation) (PersonalInformation, error) {
	const query = `
		INSERT INTO personal_information (
			id, brand_name, full_name, tagline, tagline_admin, bio,
			profile_image_object_key, profile_image_width, profile_image_height,
			email, phone_whatsapp, city, instagram_url, youtube_url, tiktok_url
		)
		VALUES (TRUE, $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
		ON CONFLICT (id) DO UPDATE SET
			brand_name = EXCLUDED.brand_name,
			full_name = EXCLUDED.full_name,
			tagline = EXCLUDED.tagline,
			tagline_admin = EXCLUDED.tagline_admin,
			bio = EXCLUDED.bio,
			profile_image_object_key = EXCLUDED.profile_image_object_key,
			profile_image_width = EXCLUDED.profile_image_width,
			profile_image_height = EXCLUDED.profile_image_height,
			email = EXCLUDED.email,
			phone_whatsapp = EXCLUDED.phone_whatsapp,
			city = EXCLUDED.city,
			instagram_url = EXCLUDED.instagram_url,
			youtube_url = EXCLUDED.youtube_url,
			tiktok_url = EXCLUDED.tiktok_url
		RETURNING brand_name, full_name, tagline, tagline_admin, bio,
		          profile_image_object_key, profile_image_width, profile_image_height,
		          email, phone_whatsapp, city, instagram_url, youtube_url, tiktok_url, updated_at
	`

	saved, err := scanPersonalInformation(r.pool.QueryRow(
		ctx,
		query,
		info.BrandName,
		info.FullName,
		info.Tagline,
		info.TaglineAdmin,
		info.Bio,
		info.ProfileImageObjectKey,
		info.ProfileImageWidth,
		info.ProfileImageHeight,
		info.Email,
		info.PhoneWhatsApp,
		info.City,
		info.InstagramURL,
		info.YouTubeURL,
		info.TikTokURL,
	))
	if err != nil {
		return PersonalInformation{}, fmt.Errorf("upsert personal information: %w", err)
	}

	return saved, nil
}
