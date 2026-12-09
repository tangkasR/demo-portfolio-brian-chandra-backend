# Backend Architecture — `portfolio_brian_chandra/backend`

## Module & Runtime
- **Go Module:** `portfolio-brian-backend` (`go.mod` / `go.sum`, primary dependencies: `github.com/jackc/pgx/v5`, `github.com/aws/aws-sdk-go-v2/service/s3`, `github.com/golang-jwt/jwt/v5`, `golang.org/x/crypto`, `golang.org/x/image`)
- **Architectural Pattern:** `HTTP Handler -> Business Service -> Repository / Storage`
- **Target Runtime:** Vercel Serverless Functions (Free Tier via `api/index.go` + `vercel.json`) and local HTTP server (`cmd/api/main.go`), backed by PostgreSQL on Neon (`pgxpool`) and a private Neon Object Storage bucket (`bucket-portfolio-brian-chandra`, S3-compatible).

## Directory Layout
- `api/index.go`: Vercel Go Serverless entrypoint (`package handler`, `func Handler(w http.ResponseWriter, r *http.Request)`) delegating all requests to the `sync.Once`-initialized `pkg/app.GetShared()` router.
- `vercel.json`: Vercel deployment config (`"framework": null` to bypass Go Framework Preset detection of `cmd/api/main.go`) routing `/(.*)` to `/api/index.go` with `maxDuration: 30`.
- `cmd/api/main.go`: Local HTTP server entrypoint calling `app.New(ctx, logger)` with `http.Server` timeouts and graceful shutdown (`SIGINT`/`SIGTERM`).
- `cmd/seed-admin/main.go`: Idempotent CLI tool to seed the initial `admin_users` account (`-username`/`-password` flags or `ADMIN_USERNAME`/`ADMIN_PASSWORD` env vars) using Argon2id hashing and `ON CONFLICT (username) DO NOTHING`.
- `pkg/app/app.go`: Thread-safe shared bootstrap (`New`, `GetShared` via `sync.Once`, `Close`) assembling config, `pgxpool`, Neon Storage client, repositories, services, handlers, middleware (`Recover`, `RequestLogger`, `SecurityHeaders`, `CORS`, `Timeout`, `LoginRateLimiter`, `RequireAdminAuth`), and HTTP mux routes.
- `internal/config/`:
  - `config.go`: Environment loading and strict validation for `APP_ENV`, `PORT`, `HTTP_*` timeouts (`HTTP_REQUEST_TIMEOUT` default `15s`), `DATABASE_URL` + `DB_*` pool limits (`DB_MAX_CONNS=2`, `DB_MIN_CONNS=0`, `DB_MAX_CONN_LIFETIME=15m`, `DB_MAX_CONN_IDLE_TIME=2m`), Neon Object Storage (`NEON_BUCKET_NAME`, `NEON_STORAGE_ENDPOINT`, `NEON_STORAGE_REGION`, `NEON_STORAGE_ACCESS_KEY`, `NEON_STORAGE_SECRET_KEY`, `SIGNED_URL_TTL` default `5m` max `15m`, `STORAGE_OP_TIMEOUT` default `15s`), `JWT_SECRET` (min 32 chars), `JWT_TTL` (default `24h`, max `72h`), and `CORS_ALLOWED_ORIGINS` (explicit `http`/`https` origins, wildcard `*` rejected), plus `slog.LogValuer` secret redaction.
  - `config_test.go`, `dotenv.go`, `dotenv_test.go`: Config tests and local `.env` loader.
- `internal/database/`:
  - `postgres.go`: Serverless-optimized `pgxpool` setup (`MinConns=0`, `MaxConns=2` default, `MaxConnLifetime=15m` with jitter, `MaxConnIdleTime=2m`, `HealthCheckPeriod=1m`, `ConnectTimeout=10s`, `pgx.QueryExecModeExec` for PgBouncer transaction-pooling compatibility) and startup `Ping`.
- `internal/middleware/`:
  - `middleware.go`, `middleware_test.go`: `Chain`, `Recover`, `RequestLogger`, `SecurityHeaders`, `CORS`, and `Timeout`.
  - `auth_middleware.go`, `auth_middleware_test.go`: `RequireAdminAuth` (`SessionAuthenticator` verifying JWT signature + DB `is_active` + `token_version` -> `AuthContext` in context), `RequirePermission`, `RequireAnyPermission`, `LoginRateLimiter`, and `ExtractClientIP` (Vercel `X-Real-IP` first, then `X-Forwarded-For` first valid `net.ParseIP`, with `RemoteAddr` fallback).
- `internal/handler/`:
  - `response.go`: Shared JSON response envelopes (`data`, `meta`, `error`), strict JSON decoding (`DisallowUnknownFields` + body limit), pagination (`page`/`limit`/`offset`), multipart helpers, and safe service error mapping (`400`, `403`, `404`, `409`, `413`, `415`, `500`).
  - `health.go`, `health_test.go`: `GET /health`.
  - `auth_handler.go`, `auth_handler_test.go`: `POST /api/auth/login`, `POST /api/auth/logout` (bumps `token_version`), and `GET /api/admin/me` (returns `{ admin, roles, permissions, menus }`).
  - `rbac_handler.go`, `menu_handler.go`, `overview_handler.go`, `rbac_menu_handler_test.go`: CMS RBAC management (`/api/admin/permissions`, `/api/admin/roles*`, `/api/admin/users*`), flexible menu tree & sidebar navigation (`/api/admin/navigation`, `/api/admin/menus*`), and permission-scoped dashboard metrics (`/api/admin/overview`).
  - `media_handler.go`, `media_handler_test.go`: `POST /api/admin/media/presign-upload` with dynamic RBAC permission enforcement by `purpose`, issuing direct-to-Neon presigned PUT URLs (bypassing Vercel's 4.5 MB payload limit).
  - `profile_handler.go`: `GET /api/public/profile` and `PUT /api/admin/profile` (JSON incl. `profile_image_object_key` or `multipart/form-data` with optional image upload).
  - `advantage_handler.go`: Public and admin endpoints for `advantages`, including `PATCH /api/admin/advantages/reorder`.
  - `gear_handler.go`: Public and admin endpoints for parent `gears` categories (`POST`/`PUT` JSON) and child `gear_items` (`/api/admin/gears/{id}/items*` supporting `multipart/form-data` or `application/json` with `image_object_key`) with nested presigned URL responses.
  - `catalog_handler.go`: Public and admin CRUD handlers for `services` (`PhotographyServiceHandler`) and `workflows` (`WorkflowHandler`).
  - `project_handler.go`, `project_handler_test.go`: Public card list (`GET /api/public/projects` without video or gallery) and admin CRUD endpoints for `projects` (`multipart/form-data` or JSON including `cover_image_object_key` / `video_object_key`) and `project_images` (multi-file upload or JSON `images[].image_object_key` batch, `PATCH` metadata, `DELETE` single image).
  - `share_link_handler.go`, `share_link_handler_test.go`: Private client share endpoints (`GET /api/share/{token}`, `GET /api/share/{token}/projects/{slug}`) and admin share-link / per-IP management endpoints (`/api/admin/share-links*`).
  - `content_handler_test.go`: Unit tests for Stage 3 handlers.
- `internal/service/`:
  - `doc.go`, `errors.go`: Shared `ErrNotFound`, `ErrConflict`, share/IP access errors (`ErrShareLinkInactive`, `ErrShareLinkExpired`, `ErrIPBlocked`, `ErrIPExpired`, `ErrStrictIPPolicy`), `ValidationError`, pagination, and input normalization helpers.
  - `auth_service.go`, `auth_service_test.go`: Argon2id hashing, Argon2id + bcrypt (`$2a$`/`$2b$`/`$2y$`) verification, HS256 JWT issuance/validation with `tv` (`token_version`), stateless DB session validation (`AuthenticateToken`), `Logout`, role/permission resolution (`["*"]` wildcard for super admin), and `AuthContext` permission checks.
  - `rbac_service.go`, `rbac_service_test.go`: Role CRUD & atomic permission assignment, admin user lifecycle & password reset (`token_version` bump), non-super-admin privilege-escalation guards, anti-lockout invariants (self-delete/deactivate, last active super admin, `is_system` protection), and audit logging.
  - `menu_service.go`, `menu_service_test.go`: Two-level admin sidebar navigation resolver (`GetNavigation` filtering by `is_visible`, `required_permission_code`, and `menu_roles`, pruning empty `'group'` nodes) and CMS menu management (icon whitelist, max depth 2, anti-cycle reorder, `reset-defaults`).
  - `overview_service.go`: RBAC-scoped dashboard counts (`GET /api/admin/overview`) returning `null` for unauthorized modules.
  - `media.go`, `media_test.go`: Server-side image validation (`image/jpeg`, `image/png`, `image/webp` magic bytes + extension/Content-Type alignment, max `3 MiB`, max `6000x6000` dimensions, `width`/`height` extraction), video validation (`video/mp4`, `video/webm`, `video/quicktime` magic bytes + extension/Content-Type alignment, hard server cap `5242880` bytes / 5 MB), `MediaService.PresignUpload` (direct PUT upload URL generation + size/MIME validation for `profile`, `gear`, `gear_item`, `project_cover`, `project_gallery`, `project_video`), pre-uploaded `*_object_key` validation helpers, UUIDv4 & structured key generation (`projects/{project_id}/{cover|video|gallery}/{uuid}{ext}`, `gears/{gear_id}/items/{uuid}{ext}`), and orphan cleanup helper.
  - `profile_service.go`, `advantage_service.go`, `gear_service.go`, `photography_service.go`, `workflow_service.go`, `content_service_test.go`: Stage 3 domain logic (`GearService` refactored to 1-to-many parent `gears` categories + nested `gear_items` with presigned `image_url`), supporting multipart uploads & pre-uploaded `*_object_key`, short-lived presigned GET URL generation on reads, and orphan/old/cascade object cleanup on update/delete/failure.
  - `project_service.go`, `project_service_test.go`: Stage 4 & Stage 5 project domain logic (`PublicProjectCardResponse` omitting video/gallery for public home, `Slugify`, auto-unique slug generation, max 1 video <= 5 MB per project via multipart or pre-uploaded `video_object_key`, default `has_watermark=true`, multi-image gallery batch upload via multipart or `image_object_key`, presigned URL generation, rollback on DB failure, and cascade cleanup).
  - `share_link_service.go`, `share_link_service_test.go`: Stage 5 client share token generation (`crypto/rand` 32 bytes), link active/expiry validation, per-IP `status` (`allowed`/`blocked`) and per-IP `expires_at` enforcement, `strict`/`monitor` IP policy, access audit logging, `has_multi_ip_warning` detection (`unique_ip_count > 1`), presigned full project video + gallery delivery, and admin management including `OptionalTime` null clearing on per-IP expiry.
- `internal/repository/`:
  - `doc.go`: Package overview.
  - `auth_repository.go`: Parameterized queries for `admin_users`, active roles/permissions lookup, `last_login_at`, and `token_version` increment.
  - `rbac_repository.go`, `menu_repository.go`, `overview_repository.go`: Transactional parameterized queries for `permissions`, `roles`, `role_permissions`, `admin_user_roles`, `admin_menus`, `menu_roles`, `admin_audit_logs`, and conditional dashboard aggregate counts.
  - `profile_repository.go`: Single-row `personal_information` get & upsert (`id = TRUE`, `ON CONFLICT (id) DO UPDATE`).
  - `advantage_repository.go`: Paginated CRUD & transactional reorder for `advantages`.
  - `gear_repository.go`: Parameterized CRUD for parent `gears` categories and child `gear_items` (`ListItemsByGearIDs` batch lookup, transactional `DeleteWithMediaKeys` returning all child `image_object_key` before `ON DELETE CASCADE`, `CreateItem`, `UpdateItem`, `DeleteItem`).
  - `service_repository.go`: Paginated CRUD for `services`.
  - `workflow_repository.go`: Paginated CRUD ordered by `step_number` for `workflows`.
  - `project_repository.go`: Parameterized CRUD for `projects` and `project_images` (filtered/paginated listing, `ListPublishedByIDs`, `ListImagesByProjectIDs`, `GetBySlug`, `GetByID`, `SlugExists`, transactional `DeleteWithMediaKeys`, `pgx.Batch` `BatchCreateImages`, `UpdateImage`, `DeleteImage`).
  - `share_link_repository.go`: Parameterized queries for `client_share_links`, `client_share_ip_rules` (`INET` IP via `host(ip_address)` / `$2::inet`), and `client_share_access_logs` (`endpoint_accessed`, `ListSummaries` with `COUNT(DISTINCT ip_address)`).
- `internal/storage/`:
  - `doc.go`, `neon.go`, `neon_test.go`: `ObjectStore` interface and `NeonClient` (`UsePathStyle: true`, SigV4, strict relative `objectKey` validation, presigned GET & PUT URLs, bounded timeouts) for `bucket-portfolio-brian-chandra`.
- `migrations/001_rbac_and_menus.sql`: Idempotent Neon PostgreSQL migration + seed for RBAC (`admin_users` columns, `roles`, `permissions`, `admin_user_roles`, `role_permissions`, `admin_menus`, `menu_roles`, `admin_audit_logs`), 39 canonical permissions, 4 starter roles, bootstrap super admin promotion, and default menus.
- `.agents/skills/references/schema.sql`: PostgreSQL schema reference including `client_share_*` and RBAC / flexible menu tables.
- `.env.example` & `.gitignore`: Environment template and ignore rules.
- `api_contract.md`: AI-readable backend HTTP API contract targeting `https://demo-portfolio-brian-chandra-backen.vercel.app`, executable frontend integration directive, TypeScript DTOs, all 71 routes, presigned upload guide, and frontend audit checklist.
- `rbac_menu_analysis.md`: Architecture specification and implementation plan for Multi-User RBAC & Flexible Admin Menu.
- `.agents/docs/ARCHITECTURE.md` & `.agents/docs/AI_WORKLOG.md`: Architecture reference and chronological AI change log.

## Registered HTTP Routes
### Public Home Routes (Restricted — No Video or `project_images`)
- `GET /health`
- `POST /api/auth/login` (rate-limited)
- `GET /api/public/profile`
- `GET /api/public/advantages` (`is_active = true`, ordered by `sort_order`)
- `GET /api/public/gears` (`is_active = true`, nested active `items[]` with presigned `image_url`)
- `GET /api/public/services` (`is_active = true`, ordered by `sort_order`)
- `GET /api/public/workflows` (ordered by `step_number`)
- `GET /api/public/projects` (`is_published = true`, supports `page`, `limit`, `offset`, `featured=true|false`, presigned `cover_image_url` only — omits `video_url` and `images`)

### Private Client Share Routes (Token + Per-IP Access Control & Expiry)
- `GET /api/share/{token}` (returns authorized projects with presigned cover, video, and ordered `images`)
- `GET /api/share/{token}/projects/{slug}` (returns one authorized project with presigned cover, video, and ordered `images`)

### Protected CMS Admin Routes (`RequireAdminAuth`)
- `POST /api/auth/logout` *(Authenticated active session — bumps `token_version`)*
- `GET /api/admin/me` (`admin`, `roles`, `permissions`, `menus`)
- `GET /api/admin/navigation` (filtered 2-level sidebar tree with empty group pruning)
- `GET /api/admin/overview` (`dashboard:read` — module totals scoped by permissions)
- `GET /api/admin/permissions` (`roles:read` | `menus:read`)
- `GET /api/admin/roles` (`roles:read` | `users:read` | `menus:read`), `GET /api/admin/roles/{id}`, `POST /api/admin/roles`, `PUT /api/admin/roles/{id}`, `PUT /api/admin/roles/{id}/permissions`, `DELETE /api/admin/roles/{id}`
- `GET /api/admin/users`, `GET /api/admin/users/{id}`, `POST /api/admin/users`, `PUT /api/admin/users/{id}`, `PATCH /api/admin/users/{id}/password`, `DELETE /api/admin/users/{id}`
- `GET /api/admin/menus`, `GET /api/admin/menus/{id}`, `POST /api/admin/menus`, `PUT /api/admin/menus/{id}`, `PATCH /api/admin/menus/reorder`, `DELETE /api/admin/menus/{id}`, `POST /api/admin/menus/reset-defaults`
- `POST /api/admin/media/presign-upload` (dynamic RBAC by `purpose`; generates short-lived presigned PUT URL & `object_key`)
- `PUT /api/admin/profile` (`application/json` incl. `profile_image_object_key` or `multipart/form-data`)
- `GET /api/admin/advantages`, `POST /api/admin/advantages`, `PATCH /api/admin/advantages/reorder`, `PUT /api/admin/advantages/{id}`, `DELETE /api/admin/advantages/{id}`
- `GET /api/admin/gears`, `GET /api/admin/gears/{id}`, `POST /api/admin/gears`, `PUT /api/admin/gears/{id}`, `DELETE /api/admin/gears/{id}`, `POST /api/admin/gears/{id}/items`, `PUT /api/admin/gears/{id}/items/{itemId}`, `DELETE /api/admin/gears/{id}/items/{itemId}` (`multipart/form-data` or JSON `image_object_key`)
- `GET /api/admin/services`, `POST /api/admin/services`, `PUT /api/admin/services/{id}`, `DELETE /api/admin/services/{id}`
- `GET /api/admin/workflows`, `POST /api/admin/workflows`, `PUT /api/admin/workflows/{id}`, `DELETE /api/admin/workflows/{id}`
- `GET /api/admin/projects`, `GET /api/admin/projects/{id}`, `POST /api/admin/projects`, `PUT /api/admin/projects/{id}`, `DELETE /api/admin/projects/{id}`
- `POST /api/admin/projects/{id}/images` (`multipart/form-data` or JSON `images[].image_object_key`), `PATCH /api/admin/projects/{id}/images/{imageId}`, `DELETE /api/admin/projects/{id}/images/{imageId}`
- `POST /api/admin/share-links`, `GET /api/admin/share-links`, `GET /api/admin/share-links/{id}`, `PATCH /api/admin/share-links/{id}`, `DELETE /api/admin/share-links/{id}`, `PATCH /api/admin/share-links/{id}/ips/{ipId}` (`{ipId}` accepts IP rule UUID or IP address)
