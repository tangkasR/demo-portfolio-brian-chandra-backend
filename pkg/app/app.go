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

func requirePerm(code string, h http.HandlerFunc) http.Handler {
	return middleware.RequirePermission(code)(h)
}

func requireAnyPerm(h http.HandlerFunc, codes ...string) http.Handler {
	return middleware.RequireAnyPermission(codes...)(h)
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
	rbacRepo := repository.NewRBACRepository(pool)
	menuRepo := repository.NewMenuRepository(pool)
	overviewRepo := repository.NewOverviewRepository(pool)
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
	rbacService, err := service.NewRBACService(rbacRepo, logger)
	if err != nil {
		cleanupOnErr()
		return nil, fmt.Errorf("initialize rbac service: %w", err)
	}
	menuService, err := service.NewMenuService(menuRepo, rbacRepo, logger)
	if err != nil {
		cleanupOnErr()
		return nil, fmt.Errorf("initialize menu service: %w", err)
	}
	overviewService, err := service.NewOverviewService(overviewRepo)
	if err != nil {
		cleanupOnErr()
		return nil, fmt.Errorf("initialize overview service: %w", err)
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
	authHandler := handler.NewAuthHandler(authService, menuService, logger)
	rbacHandler := handler.NewRBACHandler(rbacService, logger)
	menuHandler := handler.NewMenuHandler(menuService, logger)
	overviewHandler := handler.NewOverviewHandler(overviewService, logger)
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
	mux.Handle("POST /api/auth/logout", middleware.RequireAdminAuth(authService, logger)(http.HandlerFunc(authHandler.Logout)))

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

	// Protected CMS admin endpoints (authenticated active session + granular RBAC permissions)
	adminMux := http.NewServeMux()
	adminMux.HandleFunc("GET /api/admin/me", authHandler.Me)
	adminMux.HandleFunc("GET /api/admin/navigation", menuHandler.GetNavigation)
	adminMux.Handle("GET /api/admin/overview", requirePerm("dashboard:read", overviewHandler.GetOverview))
	adminMux.HandleFunc("POST /api/admin/media/presign-upload", mediaHandler.PresignUploadAdmin)

	adminMux.Handle("PUT /api/admin/profile", requirePerm("profile:update", profileHandler.UpsertAdmin))

	adminMux.Handle("GET /api/admin/advantages", requirePerm("advantages:read", advantageHandler.ListAdmin))
	adminMux.Handle("POST /api/admin/advantages", requirePerm("advantages:create", advantageHandler.CreateAdmin))
	adminMux.Handle("PATCH /api/admin/advantages/reorder", requirePerm("advantages:update", advantageHandler.ReorderAdmin))
	adminMux.Handle("PUT /api/admin/advantages/{id}", requirePerm("advantages:update", advantageHandler.UpdateAdmin))
	adminMux.Handle("DELETE /api/admin/advantages/{id}", requirePerm("advantages:delete", advantageHandler.DeleteAdmin))

	adminMux.Handle("GET /api/admin/gears", requirePerm("gears:read", gearHandler.ListAdmin))
	adminMux.Handle("GET /api/admin/gears/{id}", requirePerm("gears:read", gearHandler.GetAdminByID))
	adminMux.Handle("POST /api/admin/gears", requirePerm("gears:create", gearHandler.CreateAdmin))
	adminMux.Handle("PUT /api/admin/gears/{id}", requirePerm("gears:update", gearHandler.UpdateAdmin))
	adminMux.Handle("DELETE /api/admin/gears/{id}", requirePerm("gears:delete", gearHandler.DeleteAdmin))
	adminMux.Handle("POST /api/admin/gears/{id}/items", requireAnyPerm(gearHandler.CreateItemAdmin, "gears:create", "gears:update"))
	adminMux.Handle("PUT /api/admin/gears/{id}/items/{itemId}", requirePerm("gears:update", gearHandler.UpdateItemAdmin))
	adminMux.Handle("DELETE /api/admin/gears/{id}/items/{itemId}", requirePerm("gears:delete", gearHandler.DeleteItemAdmin))

	adminMux.Handle("GET /api/admin/services", requirePerm("services:read", photographyHandler.ListAdmin))
	adminMux.Handle("POST /api/admin/services", requirePerm("services:create", photographyHandler.CreateAdmin))
	adminMux.Handle("PUT /api/admin/services/{id}", requirePerm("services:update", photographyHandler.UpdateAdmin))
	adminMux.Handle("DELETE /api/admin/services/{id}", requirePerm("services:delete", photographyHandler.DeleteAdmin))

	adminMux.Handle("GET /api/admin/workflows", requirePerm("workflows:read", workflowHandler.List))
	adminMux.Handle("POST /api/admin/workflows", requirePerm("workflows:create", workflowHandler.CreateAdmin))
	adminMux.Handle("PUT /api/admin/workflows/{id}", requirePerm("workflows:update", workflowHandler.UpdateAdmin))
	adminMux.Handle("DELETE /api/admin/workflows/{id}", requirePerm("workflows:delete", workflowHandler.DeleteAdmin))

	adminMux.Handle("GET /api/admin/projects", requirePerm("projects:read", projectHandler.ListAdmin))
	adminMux.Handle("GET /api/admin/projects/{id}", requirePerm("projects:read", projectHandler.GetAdminByID))
	adminMux.Handle("POST /api/admin/projects", requirePerm("projects:create", projectHandler.CreateAdmin))
	adminMux.Handle("PUT /api/admin/projects/{id}", requirePerm("projects:update", projectHandler.UpdateAdmin))
	adminMux.Handle("DELETE /api/admin/projects/{id}", requirePerm("projects:delete", projectHandler.DeleteAdmin))
	adminMux.Handle("POST /api/admin/projects/{id}/images", requirePerm("projects:update", projectHandler.AddImagesAdmin))
	adminMux.Handle("PATCH /api/admin/projects/{id}/images/{imageId}", requirePerm("projects:update", projectHandler.UpdateImageAdmin))
	adminMux.Handle("DELETE /api/admin/projects/{id}/images/{imageId}", requirePerm("projects:update", projectHandler.DeleteImageAdmin))

	adminMux.Handle("POST /api/admin/share-links", requirePerm("share_links:create", shareLinkHandler.CreateAdmin))
	adminMux.Handle("GET /api/admin/share-links", requirePerm("share_links:read", shareLinkHandler.ListAdmin))
	adminMux.Handle("GET /api/admin/share-links/{id}", requirePerm("share_links:read", shareLinkHandler.GetDetailAdmin))
	adminMux.Handle("PATCH /api/admin/share-links/{id}", requirePerm("share_links:update", shareLinkHandler.UpdateAdmin))
	adminMux.Handle("DELETE /api/admin/share-links/{id}", requirePerm("share_links:delete", shareLinkHandler.DeleteAdmin))
	adminMux.Handle("PATCH /api/admin/share-links/{id}/ips/{ipId}", requirePerm("share_links:update", shareLinkHandler.UpdateIPRuleAdmin))

	// RBAC: Permissions, Roles & Admin Users
	adminMux.Handle("GET /api/admin/permissions", requireAnyPerm(rbacHandler.ListPermissions, "roles:read", "menus:read"))
	adminMux.Handle("GET /api/admin/roles", requireAnyPerm(rbacHandler.ListRoles, "roles:read", "users:read", "menus:read"))
	adminMux.Handle("GET /api/admin/roles/{id}", requirePerm("roles:read", rbacHandler.GetRole))
	adminMux.Handle("POST /api/admin/roles", requirePerm("roles:create", rbacHandler.CreateRole))
	adminMux.Handle("PUT /api/admin/roles/{id}", requirePerm("roles:update", rbacHandler.UpdateRole))
	adminMux.Handle("PUT /api/admin/roles/{id}/permissions", requirePerm("roles:update", rbacHandler.UpdateRolePermissions))
	adminMux.Handle("DELETE /api/admin/roles/{id}", requirePerm("roles:delete", rbacHandler.DeleteRole))

	adminMux.Handle("GET /api/admin/users", requirePerm("users:read", rbacHandler.ListUsers))
	adminMux.Handle("GET /api/admin/users/{id}", requirePerm("users:read", rbacHandler.GetUser))
	adminMux.Handle("POST /api/admin/users", requirePerm("users:create", rbacHandler.CreateUser))
	adminMux.Handle("PUT /api/admin/users/{id}", requirePerm("users:update", rbacHandler.UpdateUser))
	adminMux.Handle("PATCH /api/admin/users/{id}/password", requirePerm("users:update", rbacHandler.ResetUserPassword))
	adminMux.Handle("DELETE /api/admin/users/{id}", requirePerm("users:delete", rbacHandler.DeleteUser))

	// Flexible Admin Menu Configuration
	adminMux.Handle("GET /api/admin/menus", requirePerm("menus:read", menuHandler.ListMenus))
	adminMux.Handle("GET /api/admin/menus/{id}", requirePerm("menus:read", menuHandler.GetMenu))
	adminMux.Handle("POST /api/admin/menus", requirePerm("menus:create", menuHandler.CreateMenu))
	adminMux.Handle("PUT /api/admin/menus/{id}", requirePerm("menus:update", menuHandler.UpdateMenu))
	adminMux.Handle("PATCH /api/admin/menus/reorder", requirePerm("menus:update", menuHandler.ReorderMenus))
	adminMux.Handle("DELETE /api/admin/menus/{id}", requirePerm("menus:delete", menuHandler.DeleteMenu))
	adminMux.Handle("POST /api/admin/menus/reset-defaults", requirePerm("menus:update", menuHandler.ResetDefaults))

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
