// Package app wires application configuration, database pools, object storage,
// repositories, services, handlers, middleware, and HTTP routing for both local servers
// and serverless entrypoints.
package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"portfolio-brian-backend/internal/config"
	"portfolio-brian-backend/internal/database"
	"portfolio-brian-backend/internal/handler"
	"portfolio-brian-backend/internal/middleware"
	"portfolio-brian-backend/internal/repository"
	"portfolio-brian-backend/internal/service"
	"portfolio-brian-backend/internal/storage"
)

// App holds the initialized runtime configuration, HTTP router handler, and shared pool.
type App struct {
	Config  config.Config
	Handler http.Handler
	Pool    *pgxpool.Pool
	Logger  *slog.Logger
}

// Close releases underlying resources such as the PostgreSQL connection pool.
func (a *App) Close() {
	if a != nil && a.Pool != nil {
		a.Pool.Close()
	}
}

var (
	sharedOnce sync.Once
	sharedApp  *App
	sharedErr  error
)

// GetShared returns a process-wide singleton App initialized lazily in a thread-safe manner
// for warm reuse across Vercel Serverless Function invocations.
func GetShared() (*App, error) {
	sharedOnce.Do(func() {
		logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
			Level: slog.LevelInfo,
		}))
		sharedApp, sharedErr = New(context.Background(), logger)
		if sharedErr != nil {
			logger.Error("failed to initialize shared application", "error", sharedErr)
		}
	})
	return sharedApp, sharedErr
}

// New initializes configuration, Neon Postgres pool, private Neon Object Storage client,
// repositories, domain services, HTTP handlers, and middleware.
func New(ctx context.Context, logger *slog.Logger) (*App, error) {
	if logger == nil {
		logger = slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
			Level: slog.LevelInfo,
		}))
	}

	if err := config.LoadDotEnv(".env"); err != nil {
		return nil, fmt.Errorf("load .env file: %w", err)
	}

	cfg, err := config.Load()
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}

	logger.InfoContext(ctx, "configuration loaded", "config", cfg)

	pool, err := database.NewPool(ctx, cfg.Database)
	if err != nil {
		return nil, fmt.Errorf("initialize database pool: %w", err)
	}

	cleanupOnErr := func() {
		pool.Close()
	}

	storageClient, err := storage.NewNeonClient(cfg.Storage)
	if err != nil {
		cleanupOnErr()
		return nil, fmt.Errorf("initialize storage client: %w", err)
	}
	logger.InfoContext(ctx, "storage client initialized", "bucket", storageClient.BucketName())

	authRepo := repository.NewAuthRepository(pool)
	profileRepo := repository.NewProfileRepository(pool)
	advantageRepo := repository.NewAdvantageRepository(pool)
	gearRepo := repository.NewGearRepository(pool)
	serviceRepo := repository.NewServiceRepository(pool)
	workflowRepo := repository.NewWorkflowRepository(pool)
	projectRepo := repository.NewProjectRepository(pool)
	shareLinkRepo := repository.NewShareLinkRepository(pool)

	authService, err := service.NewAuthService(authRepo, cfg.Auth.JWTSecret, cfg.Auth.JWTTTL)
	if err != nil {
		cleanupOnErr()
		return nil, fmt.Errorf("initialize auth service: %w", err)
	}
	mediaService, err := service.NewMediaService(storageClient, cfg.Storage.SignedURLTTL)
	if err != nil {
		cleanupOnErr()
		return nil, fmt.Errorf("initialize media service: %w", err)
	}
	profileService, err := service.NewProfileService(profileRepo, storageClient, logger)
	if err != nil {
		cleanupOnErr()
		return nil, fmt.Errorf("initialize profile service: %w", err)
	}
	advantageService, err := service.NewAdvantageService(advantageRepo)
	if err != nil {
		cleanupOnErr()
		return nil, fmt.Errorf("initialize advantage service: %w", err)
	}
	gearService, err := service.NewGearService(gearRepo, storageClient, logger)
	if err != nil {
		cleanupOnErr()
		return nil, fmt.Errorf("initialize gear service: %w", err)
	}
	photographyService, err := service.NewPhotographyServiceManager(serviceRepo)
	if err != nil {
		cleanupOnErr()
		return nil, fmt.Errorf("initialize photography service: %w", err)
	}
	workflowService, err := service.NewWorkflowService(workflowRepo)
	if err != nil {
		cleanupOnErr()
		return nil, fmt.Errorf("initialize workflow service: %w", err)
	}
	projectService, err := service.NewProjectService(projectRepo, storageClient, logger)
	if err != nil {
		cleanupOnErr()
		return nil, fmt.Errorf("initialize project service: %w", err)
	}
	shareLinkService, err := service.NewShareLinkService(shareLinkRepo, projectRepo, storageClient, logger)
	if err != nil {
		cleanupOnErr()
		return nil, fmt.Errorf("initialize share link service: %w", err)
	}

	healthHandler := handler.NewHealthHandler(pool, logger, cfg.Database.ConnectTimeout)
	authHandler := handler.NewAuthHandler(authService, logger)
	mediaHandler := handler.NewMediaHandler(mediaService, logger)
	profileHandler := handler.NewProfileHandler(profileService, logger)
	advantageHandler := handler.NewAdvantageHandler(advantageService, logger)
	gearHandler := handler.NewGearHandler(gearService, logger)
	photographyHandler := handler.NewPhotographyServiceHandler(photographyService, logger)
	workflowHandler := handler.NewWorkflowHandler(workflowService, logger)
	projectHandler := handler.NewProjectHandler(projectService, logger)
	shareLinkHandler := handler.NewShareLinkHandler(shareLinkService, logger)
	loginLimiter := middleware.NewLoginRateLimiter(10, 5*time.Minute)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", healthHandler.Check)
	mux.Handle("POST /api/auth/login", loginLimiter.Middleware(http.HandlerFunc(authHandler.Login)))

	// Public portfolio endpoints (strictly no video URLs or project_images)
	mux.HandleFunc("GET /api/public/profile", profileHandler.GetPublic)
	mux.HandleFunc("GET /api/public/advantages", advantageHandler.ListPublic)
	mux.HandleFunc("GET /api/public/gears", gearHandler.ListPublic)
	mux.HandleFunc("GET /api/public/services", photographyHandler.ListPublic)
	mux.HandleFunc("GET /api/public/workflows", workflowHandler.List)
	mux.HandleFunc("GET /api/public/projects", projectHandler.ListPublic)

	// Private client share endpoints (validated by secret token + IP rules)
	mux.HandleFunc("GET /api/share/{token}", shareLinkHandler.GetSharedPortfolio)
	mux.HandleFunc("GET /api/share/{token}/projects/{slug}", shareLinkHandler.GetSharedProjectBySlug)

	// Protected CMS admin endpoints
	adminMux := http.NewServeMux()
	adminMux.HandleFunc("GET /api/admin/me", authHandler.Me)
	adminMux.HandleFunc("POST /api/admin/media/presign-upload", mediaHandler.PresignUploadAdmin)
	adminMux.HandleFunc("PUT /api/admin/profile", profileHandler.UpsertAdmin)

	adminMux.HandleFunc("GET /api/admin/advantages", advantageHandler.ListAdmin)
	adminMux.HandleFunc("POST /api/admin/advantages", advantageHandler.CreateAdmin)
	adminMux.HandleFunc("PATCH /api/admin/advantages/reorder", advantageHandler.ReorderAdmin)
	adminMux.HandleFunc("PUT /api/admin/advantages/{id}", advantageHandler.UpdateAdmin)
	adminMux.HandleFunc("DELETE /api/admin/advantages/{id}", advantageHandler.DeleteAdmin)

	adminMux.HandleFunc("GET /api/admin/gears", gearHandler.ListAdmin)
	adminMux.HandleFunc("GET /api/admin/gears/{id}", gearHandler.GetAdminByID)
	adminMux.HandleFunc("POST /api/admin/gears", gearHandler.CreateAdmin)
	adminMux.HandleFunc("PUT /api/admin/gears/{id}", gearHandler.UpdateAdmin)
	adminMux.HandleFunc("DELETE /api/admin/gears/{id}", gearHandler.DeleteAdmin)
	adminMux.HandleFunc("POST /api/admin/gears/{id}/items", gearHandler.CreateItemAdmin)
	adminMux.HandleFunc("PUT /api/admin/gears/{id}/items/{itemId}", gearHandler.UpdateItemAdmin)
	adminMux.HandleFunc("DELETE /api/admin/gears/{id}/items/{itemId}", gearHandler.DeleteItemAdmin)

	adminMux.HandleFunc("GET /api/admin/services", photographyHandler.ListAdmin)
	adminMux.HandleFunc("POST /api/admin/services", photographyHandler.CreateAdmin)
	adminMux.HandleFunc("PUT /api/admin/services/{id}", photographyHandler.UpdateAdmin)
	adminMux.HandleFunc("DELETE /api/admin/services/{id}", photographyHandler.DeleteAdmin)

	adminMux.HandleFunc("GET /api/admin/workflows", workflowHandler.List)
	adminMux.HandleFunc("POST /api/admin/workflows", workflowHandler.CreateAdmin)
	adminMux.HandleFunc("PUT /api/admin/workflows/{id}", workflowHandler.UpdateAdmin)
	adminMux.HandleFunc("DELETE /api/admin/workflows/{id}", workflowHandler.DeleteAdmin)

	adminMux.HandleFunc("GET /api/admin/projects", projectHandler.ListAdmin)
	adminMux.HandleFunc("GET /api/admin/projects/{id}", projectHandler.GetAdminByID)
	adminMux.HandleFunc("POST /api/admin/projects", projectHandler.CreateAdmin)
	adminMux.HandleFunc("PUT /api/admin/projects/{id}", projectHandler.UpdateAdmin)
	adminMux.HandleFunc("DELETE /api/admin/projects/{id}", projectHandler.DeleteAdmin)
	adminMux.HandleFunc("POST /api/admin/projects/{id}/images", projectHandler.AddImagesAdmin)
	adminMux.HandleFunc("PATCH /api/admin/projects/{id}/images/{imageId}", projectHandler.UpdateImageAdmin)
	adminMux.HandleFunc("DELETE /api/admin/projects/{id}/images/{imageId}", projectHandler.DeleteImageAdmin)

	adminMux.HandleFunc("POST /api/admin/share-links", shareLinkHandler.CreateAdmin)
	adminMux.HandleFunc("GET /api/admin/share-links", shareLinkHandler.ListAdmin)
	adminMux.HandleFunc("GET /api/admin/share-links/{id}", shareLinkHandler.GetDetailAdmin)
	adminMux.HandleFunc("PATCH /api/admin/share-links/{id}", shareLinkHandler.UpdateAdmin)
	adminMux.HandleFunc("DELETE /api/admin/share-links/{id}", shareLinkHandler.DeleteAdmin)
	adminMux.HandleFunc("PATCH /api/admin/share-links/{id}/ips/{ipId}", shareLinkHandler.UpdateIPRuleAdmin)

	mux.Handle("/api/admin/", middleware.RequireAdminAuth(authService, logger)(adminMux))

	httpHandler := middleware.Chain(
		mux,
		middleware.Recover(logger),
		middleware.RequestLogger(logger),
		middleware.SecurityHeaders,
		middleware.CORS(cfg.CORS.AllowedOrigins),
		middleware.Timeout(cfg.Server.RequestTimeout),
	)

	return &App{
		Config:  cfg,
		Handler: httpHandler,
		Pool:    pool,
		Logger:  logger,
	}, nil
}
