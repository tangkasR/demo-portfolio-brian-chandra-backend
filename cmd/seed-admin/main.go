// Package main provides an idempotent CLI utility to seed the initial CMS admin account.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"portfolio-brian-backend/internal/config"
	"portfolio-brian-backend/internal/database"
	"portfolio-brian-backend/internal/repository"
	"portfolio-brian-backend/internal/service"
)

const (
	minUsernameLen = 3
	maxUsernameLen = 80
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))

	var flagUser string
	var flagPass string
	flag.StringVar(&flagUser, "username", "", "initial admin username (falls back to ADMIN_USERNAME)")
	flag.StringVar(&flagPass, "password", "", "initial admin password (falls back to ADMIN_PASSWORD)")
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	if err := run(ctx, logger, flagUser, flagPass); err != nil {
		logger.Error("seed-admin failed", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger, flagUser, flagPass string) error {
	if err := config.LoadDotEnv(".env"); err != nil {
		return fmt.Errorf("load .env file: %w", err)
	}

	dbURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dbURL == "" {
		return errors.New("DATABASE_URL is required")
	}

	username := strings.TrimSpace(flagUser)
	if username == "" {
		username = strings.TrimSpace(os.Getenv("ADMIN_USERNAME"))
	}
	if len(username) < minUsernameLen || len(username) > maxUsernameLen {
		return fmt.Errorf("admin username length must be between %d and %d characters", minUsernameLen, maxUsernameLen)
	}

	password := flagPass
	if password == "" {
		password = os.Getenv("ADMIN_PASSWORD")
	}
	if password == "" {
		return errors.New("admin password is required via -password or ADMIN_PASSWORD")
	}

	passwordHash, err := service.HashPassword(password)
	if err != nil {
		return fmt.Errorf("hash admin password: %w", err)
	}

	pool, err := database.NewPool(ctx, config.DatabaseConfig{
		URL:               dbURL,
		MaxConns:          1,
		MinConns:          0,
		MaxConnLifetime:   5 * time.Minute,
		MaxConnIdleTime:   time.Minute,
		HealthCheckPeriod: time.Minute,
		ConnectTimeout:    10 * time.Second,
	})
	if err != nil {
		return fmt.Errorf("connect database: %w", err)
	}
	defer pool.Close()

	repo := repository.NewAuthRepository(pool)
	created, err := repo.CreateIfNotExists(ctx, username, passwordHash)
	if err != nil {
		return fmt.Errorf("seed admin user: %w", err)
	}

	if created {
		logger.InfoContext(ctx, "initial admin user created", "username", username)
	} else {
		logger.InfoContext(ctx, "admin user already exists, skipping", "username", username)
	}

	return nil
}
