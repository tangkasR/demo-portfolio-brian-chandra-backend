---
name: portfolio-brian-backend
description: Backend Golang architecture, Neon PostgreSQL schema, private Neon Object Storage (S3-compatible) presigned URL media rules, security, scalability, and best practices for portfolio_brian_chandra/backend. Use whenever creating, editing, reviewing, or debugging backend code, SQL migrations, media handlers, or deployments.
---

# Portfolio Brian Chandra — Backend Guidelines

## Product & Domain Context
- **Brand:** Brian (freelance event and wedding photographer).
- **CMS & Public Entities (PostgreSQL on Neon):**
  - `personal_information`: single-row profile and contact details (`id = TRUE`).
  - `advantages`: value propositions / selling points.
  - `gears`: photography equipment (`title`, `description`, `image_object_key`, dimensions, watermark flag).
  - `services`: photography services (`title`, `description`).
  - `workflows`: step-by-step project process (`step_number`, `title`, `description`).
  - `projects`: main projects (`title`, `description`, optional cover, and **at most 1 video** with `video_size_bytes <= 5242880` / 5 MB).
  - `project_images`: multi-image gallery linked via `project_id` (`ON DELETE CASCADE`).
  - `admin_users`: CMS authentication credentials.

## Architecture (`Handler -> Service -> Repository`)
- **Handlers (`internal/handler`):** Parse and validate HTTP requests, enforce body/file size limits, map errors to safe HTTP status codes, and return clean JSON responses. Keep business logic and SQL out of handlers.
- **Services (`internal/service`):** Enforce domain rules (single-row profile upsert, max 1 video per project, max 5 MB video cap, web-optimized image sizing and subtle watermark metadata, presigned upload URL generation via `MediaService`, and cascade/orphan media cleanup).
- **Repositories (`internal/repository`):** Execute parameterized SQL queries via `pgxpool` with `context.Context`. Never interpolate user input into SQL strings.
- **Storage (`internal/storage`):** Interact with the private Neon Object Storage bucket (`bucket-portfolio-brian-chandra`) via the S3-compatible API (`UsePathStyle: true` + SigV4) to upload, delete, issue short-lived presigned GET URLs, and issue short-lived presigned PUT upload URLs (`POST /api/admin/media/presign-upload` + direct `object_key` persistence to stay well under Vercel's 4.5 MB body limit).

## Security Best Practices
- **Private Media & Short-Lived Presigned URLs:** Keep the Neon Object Storage bucket private and never expose permanent public media URLs for protected assets. Generate short-lived SigV4 presigned GET/PUT URLs (e.g., 5–15 minutes) only for authorized/valid requests, validate `object_key` prefixes/extensions, and enforce web-appropriate dimensions plus subtle watermarks.
- **Strict File & Input Validation:** Validate MIME types, magic bytes/extension alignment, and hard size limits (video max `5242880` bytes, image max `3145728` bytes) both during multipart uploads and when issuing presigned PUT URLs / accepting pre-uploaded `object_key` inputs.
- **CMS Auth & Access Control:** Hash passwords with a strong adaptive algorithm (`bcrypt` or `argon2id`), sign JWT/session tokens using environment secrets, enforce authorization middleware on all write/CMS routes, and never return `password_hash` or internal stack traces in responses.
- **CORS, IP & Headers:** Restrict allowed origins explicitly to the Next.js frontend domain(s); set safe security headers and explicit request timeouts; extract client IP from `X-Real-IP` / `X-Forwarded-For` (validated via `net.ParseIP`) for Vercel Serverless Functions.

## Scalability & Serverless Efficiency (Vercel Serverless Functions + Neon Postgres & Neon Object Storage)
- **Stateless & Cold-Start Ready:** Deploy as Vercel Go Serverless Functions (`api/index.go` + `vercel.json`) sharing a thread-safe `sync.Once`-initialized `internal/app` router (`App`) alongside local server entrypoint `cmd/api/main.go`. Configure conservative `pgxpool` limits (`MaxConns=2`, `MinConns=0`, short `MaxConnIdleTime`) with `pgx.QueryExecModeExec` (Neon pooled connection string) and `context.WithTimeout` on DB/storage calls so concurrent cold starts do not exhaust Neon connections or `100 CU-hours/month`.
- **Clean Media Lifecycle:** Always delete orphaned or removed Neon Object Storage objects (`*_object_key`) when updating or deleting records so storage and the 1 GB Neon Postgres tier stay lean.
- **Pagination & Selective Columns:** Paginate list endpoints (`limit`/`offset` or cursor) and select only needed columns rather than `SELECT *` on hot paths.

## Go Best Practices
- Propagate `context.Context` across HTTP handlers, services, repositories, and storage calls.
- Wrap errors with context (`fmt.Errorf("...: %w", err)`) and use `errors.Is` / `errors.As`.
- Keep changes scoped to the task, update `.agents/docs/ARCHITECTURE.md` when structure changes, and append an entry to `.agents/docs/AI_WORKLOG.md` after every change.
