# AI Worklog — `portfolio_brian_chandra/backend`

Format tiap entri baru:
- **Tanggal & Waktu:** `YYYY-MM-DD HH:MM`
- **Ringkasan Perubahan:** ...
- **File Dibuat / Diubah:** ...
- **Keamanan, Skalabilitas & Dampak DB/GCS:** ...
- **Verifikasi:** ...

---

## [Initial Setup] - Persiapan Skill, Workflow, Arsitektur & Skema DB
- **Tanggal & Waktu:** 2026-11-30 11:39 WIB
- **Ringkasan Perubahan:** Menyiapkan skill proyek, referensi skema PostgreSQL Neon, workflow perubahan backend, peta arsitektur, dan worklog awal.
- **File Dibuat / Diubah:**
  - `.agents/skills/portfolio-brian-backend/SKILL.md` (dibuat)
  - `.agents/skills/portfolio-brian-backend/references/schema.sql` (dibuat)
  - `.agents/workflows/backend-change-workflow.md` (dibuat)
  - `docs/ARCHITECTURE.md` (dibuat)
  - `docs/AI_WORKLOG.md` (dibuat)
- **Keamanan, Skalabilitas & Dampak DB/GCS:** Menetapkan aturan private GCS bucket dengan short-lived signed URL, batas video maksimal 5 MB per project, galeri multi-image pada `project_images`, `pgxpool` ramah serverless/Neon, dan pembersihan objek media saat data dihapus.
- **Verifikasi:** Dokumen dan skema awal siap digunakan sebagai acuan kerja AI.

---

## [Foundation] - Inisialisasi Modul Go, Config, Neon Pool, Middleware & `/health`
- **Tanggal & Waktu:** 2026-11-30 17:36 WIB
- **Ringkasan Perubahan:** Menginisialisasi proyek Go `portfolio-brian-backend` dengan `github.com/jackc/pgx/v5`, membuat struktur paket sesuai arsitektur berlapis, menerapkan loader/validator konfigurasi environment dengan redaksi secret, menyiapkan `pgxpool` hemat koneksi untuk Neon serverless, middleware keamanan/CORS/logging/recovery, endpoint `GET /health`, dan template `.env.example`.
- **File Dibuat / Diubah:**
  - `go.mod`, `go.sum` (dibuat)
  - `cmd/api/main.go` (dibuat)
  - `internal/config/config.go`, `internal/config/config_test.go` (dibuat)
  - `internal/database/postgres.go` (dibuat)
  - `internal/middleware/middleware.go`, `internal/middleware/middleware_test.go` (dibuat)
  - `internal/handler/health.go`, `internal/handler/health_test.go` (dibuat)
  - `internal/service/doc.go`, `internal/repository/doc.go`, `internal/storage/doc.go` (dibuat)
  - `.env.example` (dibuat)
  - `.agents/docs/ARCHITECTURE.md` (diperbarui)
  - `.agents/docs/AI_WORKLOG.md` (diperbarui)
- **Keamanan, Skalabilitas & Dampak DB/GCS:**
  - Konfigurasi mewajibkan `DATABASE_URL`, `GCS_BUCKET_NAME`, `JWT_SECRET` (>= 32 karakter), dan `CORS_ALLOWED_ORIGINS` eksplisit tanpa wildcard `*`, serta membatasi `GCS_SIGNED_URL_TTL` maksimal 15 menit (default 5 menit) dan meredaksi `DATABASE_URL` serta `JWT_SECRET` pada log (`LogValue`).
  - `pgxpool` dikonfigurasi hemat koneksi untuk Cloud Run (`min-instances = 0`) dan Neon (`MinConns=0`, `MaxConns=4`, `MaxConnIdleTime=5m`, `MaxConnLifetime=30m` + jitter, `QueryExecModeExec` aman untuk transaction pooling PgBouncer) serta ping timeout terikat konteks.
  - Middleware menerapkan `Recover` tanpa membocorkan stack/detail panic ke klien, `SecurityHeaders`, dan validasi `CORS`; `/health` tidak membocorkan detail error database saat `503`.
- **Verifikasi:**
  - `gofmt -l .`: bersih (tidak ada file yang belum terformat).
  - `go vet ./...`: lolos (exit code 0).
  - `go test -v ./...`: seluruh unit test pada `internal/config`, `internal/handler`, dan `internal/middleware` lolos (`PASS`, exit code 0). Catatan: `go test -race ./...` tidak dijalankan karena CGO tidak aktif (`CGO_ENABLED` memerlukan gcc).
  - `go build ./...`: lolos (exit code 0).

---

## [Storage Migration] - Migrasi Penyimpanan Media dari GCS ke Neon Object Storage
- **Tanggal & Waktu:** 2026-11-30 18:12 WIB
- **Ringkasan Perubahan:** Mengganti konfigurasi dan layer penyimpanan media dari Google Cloud Storage (GCS) menjadi Neon Object Storage (S3-compatible) untuk bucket private `bucket-portfolio-brian-chandra`, mengimplementasikan `internal/storage/neon.go` (`ObjectStore`, `NeonClient`) dengan path-style addressing dan SigV4 short-lived presigned URL, serta memperbarui `.env.example`, skill, workflow, dan peta arsitektur.
- **File Dibuat / Diubah:**
  - `go.mod`, `go.sum` (diperbarui: menambahkan `github.com/aws/aws-sdk-go-v2`, `github.com/aws/aws-sdk-go-v2/credentials`, `github.com/aws/aws-sdk-go-v2/service/s3`)
  - `internal/config/config.go`, `internal/config/config_test.go` (diperbarui: mengganti `GCSConfig` dengan `StorageConfig` untuk `NEON_STORAGE_BUCKET`, `AWS_ENDPOINT_URL_S3`, `AWS_REGION`, `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `STORAGE_SIGNED_URL_TTL`, `STORAGE_OP_TIMEOUT` serta redaksi kredensial pada `LogValue`)
  - `internal/storage/doc.go` (diperbarui)
  - `internal/storage/neon.go`, `internal/storage/neon_test.go` (dibuat)
  - `.env.example` (diperbarui: default `NEON_STORAGE_BUCKET=bucket-portfolio-brian-chandra`)
  - `.agents/skills/SKILL.md`, `.agents/workflows/backend-change-workflow.md`, `.agents/docs/ARCHITECTURE.md` (diperbarui)
  - `.agents/docs/AI_WORKLOG.md` (diperbarui)
- **Keamanan, Skalabilitas & Dampak DB/Storage:**
  - Bucket `bucket-portfolio-brian-chandra` diperlakukan private dengan presigned GET URL SigV4 berumur pendek (`STORAGE_SIGNED_URL_TTL`, default `5m`, maks `15m`) dan `UsePathStyle: true` sesuai syarat Neon Object Storage.
  - `AWS_ACCESS_KEY_ID` dan `AWS_SECRET_ACCESS_KEY` wajib ada saat startup dan selalu diredaksi (`[REDACTED]`) pada structured log.
  - Validasi `objectKey` menolak key kosong, leading `/`, backslash, maupun segmen path traversal (`..` / `.`).
  - Operasi `Upload` dan `Delete` memakai `context.WithTimeout` terikat `STORAGE_OP_TIMEOUT` (default `15s`).
- **Verifikasi:**
  - `gofmt -l .`: bersih (tidak ada file yang perlu diformat).
  - `go vet ./...`: lolos (exit code 0).
  - `go test -v -count=1 ./...`: seluruh test pada `internal/config`, `internal/handler`, `internal/middleware`, dan `internal/storage` lolos (`PASS`, exit code 0).
  - `go build ./...`: lolos (exit code 0).

---

## [Stage 1 Alignment] - Penyelarasan Env Vars, Request Timeout Middleware & Wiring Storage di `main.go`
- **Tanggal & Waktu:** 2026-11-30 18:22 WIB
- **Ringkasan Perubahan:** Menyelaraskan nama variabel environment `internal/config` dan `.env.example` ke `NEON_BUCKET_NAME`, `NEON_STORAGE_ENDPOINT`, `NEON_STORAGE_ACCESS_KEY`, `NEON_STORAGE_SECRET_KEY`, `NEON_STORAGE_REGION`, `SIGNED_URL_TTL`, dan `HTTP_REQUEST_TIMEOUT`; menambahkan middleware `Timeout` pada `internal/middleware`; menambahkan `BucketName()` di `internal/storage/neon.go`; serta menghubungkan inisialisasi `storage.NewNeonClient` dan `middleware.Timeout` pada `cmd/api/main.go`.
- **File Dibuat / Diubah:**
  - `internal/config/config.go`, `internal/config/config_test.go` (diperbarui)
  - `.env.example` (diperbarui)
  - `internal/middleware/middleware.go`, `internal/middleware/middleware_test.go` (diperbarui: tambah `Timeout` dan `TestTimeout`)
  - `internal/storage/neon.go` (diperbarui: tambah `BucketName()`)
  - `cmd/api/main.go` (diperbarui: inisialisasi `storage.NewNeonClient` dan pasang `middleware.Timeout`)
  - `.agents/docs/ARCHITECTURE.md` (diperbarui)
  - `.agents/docs/AI_WORKLOG.md` (diperbarui)
- **Keamanan, Skalabilitas & Dampak DB/Storage:**
  - Setiap HTTP request dibatasi deadline konteks melalui `middleware.Timeout(cfg.Server.RequestTimeout)` (default `15s`) untuk mencegah eksekusi menggantung pada koneksi DB maupun storage.
  - Startup memvalidasi seluruh parameter Neon Object Storage (`NEON_*` + `SIGNED_URL_TTL <= 15m`) serta menginisialisasi `NeonClient` tanpa mencatat secret ke log.
- **Verifikasi:**
  - `gofmt -l .`: bersih (tidak ada file yang perlu diformat).
  - `go vet ./...`: lolos (exit code 0).
  - `go test -v -count=1 ./...`: seluruh unit test pada `internal/config`, `internal/handler`, `internal/middleware`, dan `internal/storage` lolos (`PASS`, exit code 0).
  - `go build ./...`: lolos (exit code 0).

---

## [DotEnv Loader] - Dukungan `.env` Otomatis untuk Development Lokal & `.gitignore`
- **Tanggal & Waktu:** 2026-11-30 18:33 WIB
- **Ringkasan Perubahan:** Menambahkan loader `.env` ringan tanpa dependensi eksternal (`internal/config/dotenv.go`) agar `go run ./cmd/api` otomatis membaca `.env` saat development lokal, menghubungkannya ke `cmd/api/main.go`, serta menambahkan `.gitignore` untuk melindungi file `.env` dan artefak build.
- **File Dibuat / Diubah:**
  - `internal/config/dotenv.go`, `internal/config/dotenv_test.go` (dibuat)
  - `cmd/api/main.go` (diperbarui: memanggil `config.LoadDotEnv(".env")` sebelum `config.Load()`)
  - `.gitignore` (dibuat)
  - `.agents/docs/ARCHITECTURE.md` (diperbarui)
  - `.agents/docs/AI_WORKLOG.md` (diperbarui)
- **Keamanan, Skalabilitas & Dampak DB/Storage:**
  - `LoadDotEnv` memprioritaskan environment variable OS/Cloud Run (`os.LookupEnv`) sehingga variabel dari `.env` tidak menimpa konfigurasi runtime produksi, dan langsung mengembalikan `nil` jika file `.env` tidak ada di Cloud Run.
  - Pesan error parsing `.env` hanya menyebutkan nomor baris tanpa membocorkan isi baris atau kredensial.
  - `.gitignore` memastikan `.env` dan `.env.*` (kecuali `.env.example`) tidak ikut ter-commit ke repository.
- **Verifikasi:**
  - `gofmt -l .`: bersih (tidak ada file yang perlu diformat).
  - `go vet ./...`: lolos (exit code 0).
  - `go test -v -count=1 ./...`: seluruh unit test pada `internal/config` (termasuk `TestLoadDotEnv*`), `internal/handler`, `internal/middleware`, dan `internal/storage` lolos (`PASS`, exit code 0).
  - `go build ./...`: lolos (exit code 0).

---

## [Stage 2 Auth] - Autentikasi Admin CMS (`admin_users`), Middleware JWT & Seed CLI
- **Tanggal & Waktu:** 2026-11-30 18:44 WIB
- **Ringkasan Perubahan:** Mengimplementasikan autentikasi admin CMS Tahap 2 sesuai pola `Handler -> Service -> Repository`: query SQL berparameter ke `admin_users`, hashing password Argon2id + penerbitan/validasi JWT HS256 (`JWT_TTL` default `24h`), middleware proteksi `Authorization: Bearer <token>` untuk `/api/admin/*` + rate limiter login per-IP, endpoint `POST /api/auth/login` dan `GET /api/admin/me`, serta CLI idempoten `cmd/seed-admin`.
- **File Dibuat / Diubah:**
  - `go.mod`, `go.sum` (diperbarui: menambahkan `golang.org/x/crypto`, `github.com/golang-jwt/jwt/v5`)
  - `internal/config/config.go`, `internal/config/config_test.go`, `.env.example` (diperbarui: tambah `JWT_TTL` default `24h`, maks `72h`)
  - `internal/repository/auth_repository.go` (dibuat: `FindByUsername`, `FindByID`, `CreateIfNotExists` dengan `ON CONFLICT (username) DO NOTHING`)
  - `internal/service/auth_service.go`, `internal/service/auth_service_test.go` (dibuat: Argon2id `HashPassword`/`VerifyPassword`, HS256 `IssueToken`/`ValidateToken`, `Login` constant-time, `GetProfile`)
  - `internal/middleware/auth_middleware.go`, `internal/middleware/auth_middleware_test.go` (dibuat: `RequireAdminAuth`, `WithAdminID`/`AdminIDFromContext`, `LoginRateLimiter`)
  - `internal/handler/auth_handler.go`, `internal/handler/auth_handler_test.go` (dibuat: `POST /api/auth/login`, `GET /api/admin/me`)
  - `cmd/api/main.go` (diperbarui: registrasi `POST /api/auth/login` dan `/api/admin/*` dengan `RequireAdminAuth`)
  - `cmd/seed-admin/main.go` (dibuat: CLI seed admin pertama secara idempoten)
  - `.agents/docs/ARCHITECTURE.md`, `.agents/docs/AI_WORKLOG.md` (diperbarui)
- **Keamanan, Skalabilitas & Dampak DB/Storage:**
  - Password di-hash menggunakan **Argon2id** (`m=65536, t=3, p=2`, random salt 16 byte, perbandingan `subtle.ConstantTimeCompare`) dan login melakukan dummy verification pada username tidak dikenal agar tidak membocorkan keberadaan akun.
  - JWT dikunci ke algoritma `HS256` dengan validasi ketat `iss`, `aud`, `exp`, `iat`, dan `sub`; token tidak pernah dicatat di log dan `password_hash` tidak pernah dikembalikan dalam JSON response.
  - `POST /api/auth/login` dibatasi `MaxBytesReader` (4 KiB), `DisallowUnknownFields`, serta `LoginRateLimiter` per-IP (10 percobaan / 5 menit); semua rute `/api/admin/*` wajib melewati `RequireAdminAuth`.
  - `cmd/seed-admin` memakai `MaxConns=1` / `MinConns=0` dan `ON CONFLICT (username) DO NOTHING` sehingga aman dan hemat koneksi Neon.
- **Verifikasi:**
  - `gofmt -l .`: bersih (tidak ada file yang perlu diformat).
  - `go vet ./...`: lolos (exit code 0).
  - `go test -v -count=1 ./...`: seluruh unit test pada `internal/config`, `internal/handler`, `internal/middleware`, `internal/service`, dan `internal/storage` lolos (`PASS`, exit code 0).
  - `go build ./...`: lolos (exit code 0).

---

## [Auth Bcrypt Compat] - Dukungan Verifikasi Password Bcrypt (`$2a$`/`$2b$`/`$2y$`)
- **Tanggal & Waktu:** 2026-11-30 18:54 WIB
- **Ringkasan Perubahan:** Menambahkan dukungan verifikasi hash bcrypt (`$2a$`, `$2b$`, `$2y$` dari generator bcrypt) pada `VerifyPassword` di `internal/service/auth_service.go` sambil mempertahankan Argon2id sebagai format default `HashPassword` dan `cmd/seed-admin`, serta menambahkan unit test bcrypt dan login bcrypt `$2y$`.
- **File Dibuat / Diubah:**
  - `internal/service/auth_service.go` (diperbarui: tambah `verifyBcryptPassword` dengan normalisasi prefix `$2y$` -> `$2b$` dan penanganan `bcrypt.ErrMismatchedHashAndPassword`/`bcrypt.ErrPasswordTooLong`)
  - `internal/service/auth_service_test.go` (diperbarui: tambah `TestVerifyPasswordBcrypt` dan subtest login bcrypt `$2y$`)
  - `.agents/docs/ARCHITECTURE.md`, `.agents/docs/AI_WORKLOG.md` (diperbarui)
- **Keamanan, Skalabilitas & Dampak DB/Storage:**
  - Tidak ada perubahan skema DB; akun `admin_users` lama/manual yang memakai hash bcrypt `$2a$`/`$2b$`/`$2y$` kini dapat login tanpa error format, sementara input password > 72 byte terhadap hash bcrypt ditolak aman sebagai kredensial salah (`false, nil`) tanpa error 500.
- **Verifikasi:**
  - `gofmt -l .`: bersih.
  - `go vet ./...`: lolos (exit code 0).
  - `go test -v -count=1 ./...`: seluruh unit test pada `internal/config`, `internal/handler`, `internal/middleware`, `internal/service` (termasuk `TestVerifyPasswordBcrypt`), dan `internal/storage` lolos (`PASS`, exit code 0).
  - `go build ./...`: lolos (exit code 0).

---

## [Stage 3 Content & Media] - Validasi Media, Profile, Advantages, Gears, Services & Workflows
- **Tanggal & Waktu:** 2026-11-30 19:04 WIB
- **Ringkasan Perubahan:** Mengimplementasikan Tahap 3 backend sesuai pola `Handler -> Service -> Repository -> Storage`: helper validasi upload gambar & ekstraksi dimensi (`image/jpeg`, `image/png`, `image/webp`), penerbitan short-lived presigned URL pada bucket private `bucket-portfolio-brian-chandra`, pembersihan objek yatim/lama saat update, gagal DB, atau delete, serta CRUD lengkap untuk `personal_information`, `advantages` (termasuk `reorder` transaksional), `gears`, `services`, dan `workflows`.
- **File Dibuat / Diubah:**
  - `go.mod`, `go.sum` (diperbarui: tambah `golang.org/x/image v0.48.0`)
  - `internal/repository/profile_repository.go`, `advantage_repository.go`, `gear_repository.go`, `service_repository.go`, `workflow_repository.go` (dibuat)
  - `internal/service/errors.go`, `media.go`, `media_test.go`, `profile_service.go`, `advantage_service.go`, `gear_service.go`, `photography_service.go`, `workflow_service.go`, `content_service_test.go` (dibuat)
  - `internal/handler/response.go`, `profile_handler.go`, `advantage_handler.go`, `gear_handler.go`, `catalog_handler.go`, `content_handler_test.go` (dibuat)
  - `internal/handler/auth_handler.go` (diperbarui: memakai helper JSON bersama di `response.go`)
  - `cmd/api/main.go` (diperbarui: registrasi rute publik dan rute admin terlindungi `/api/admin/*`)
  - `.agents/docs/ARCHITECTURE.md`, `.agents/docs/AI_WORKLOG.md` (diperbarui)
- **Keamanan, Skalabilitas & Dampak DB/Storage:**
  - Validasi gambar memeriksa batas `<= 3 MiB`, magic bytes + `http.DetectContentType` (`image/jpeg`, `image/png`, `image/webp`), kesesuaian ekstensi & Content-Type, serta dimensi `<= 6000x6000` dengan penyimpanan `width`/`height` ke PostgreSQL.
  - Seluruh media disimpan private di `bucket-portfolio-brian-chandra` dengan key acak buatan server; endpoint `GET` menerbitkan presigned URL berumur pendek; dan objek lama/yatim otomatis dihapus ketika gambar diganti, dihapus, record dihapus, atau insert/update DB gagal.
  - Seluruh query repository berparameter (`$1`, `$2`), memilih kolom eksplisit, memakai paginasi (`limit` maks 100), dan `Reorder` berjalan atomik dalam satu transaksi singkat.
- **Verifikasi:**
  - `gofmt -l .`: bersih.
  - `go vet ./...`: lolos (exit code 0).
  - `go test -v -count=1 ./...`: seluruh unit test pada `internal/config`, `internal/handler`, `internal/middleware`, `internal/service` (termasuk `TestValidateImageUpload`, `TestProfileServiceLifecycleAndCleanup`, `TestGearServiceLifecycleAndCleanup`), dan `internal/storage` lolos (`PASS`, exit code 0).
  - `go build ./...`: lolos (exit code 0).

---

## [Stage 4 Projects & Gallery] - Modul `projects` dan `project_images` (Video <= 5 MB, Multi-Image & Cascade Cleanup)
- **Tanggal & Waktu:** 2026-11-30 19:49 WIB
- **Ringkasan Perubahan:** Mengimplementasikan Tahap 4 backend untuk portofolio `projects` dan galeri multi-image `project_images` sesuai arsitektur `Handler -> Service -> Repository -> Storage`: validasi video server-side (`<= 5242880` bytes, magic bytes `video/mp4`, `video/webm`, `video/quicktime`), validasi gambar dengan default `has_watermark = true`, struktur key `projects/{project_id}/{cover|video|gallery}/{uuid}{ext}`, generasi slug unik otomatis/tervalidasi, penerbitan presigned URL pada semua endpoint baca, pembersihan seluruh objek fisik saat update/hapus project, serta endpoint publik dan admin lengkap.
- **File Dibuat / Diubah:**
  - `internal/service/errors.go` (diperbarui: tambah `ErrConflict`)
  - `internal/service/media.go`, `internal/service/media_test.go` (diperbarui: tambah `ValidateVideoUpload`, `GenerateUUIDv4`, `GenerateProjectObjectKey`, serta `TestValidateVideoUpload` & `TestGenerateProjectObjectKey`)
  - `internal/repository/project_repository.go` (dibuat: CRUD `projects`, `SlugExists`, `DeleteWithMediaKeys`, serta CRUD & `BatchCreateImages` `project_images`)
  - `internal/service/project_service.go`, `internal/service/project_service_test.go` (dibuat: `Slugify`, validasi/upload/presign/cleanup project & galeri, plus unit test batas video > 5 MB, slug, rollback DB, dan cascade cleanup)
  - `internal/handler/response.go` (diperbarui: tambah `parsePagePagination`, `writePagedListJSON`, dan mapping `409`/`413`)
  - `internal/handler/project_handler.go`, `internal/handler/project_handler_test.go` (dibuat: endpoint publik `/api/public/projects` & `/{slug}`, serta endpoint admin `/api/admin/projects*` dan `/api/admin/projects/{id}/images*`)
  - `cmd/api/main.go` (diperbarui: registrasi seluruh rute publik dan admin `projects` & `project_images`)
  - `.agents/docs/ARCHITECTURE.md`, `.agents/docs/AI_WORKLOG.md` (diperbarui)
- **Keamanan, Skalabilitas & Dampak DB/Storage:**
  - Video dicek batas `<= 5242880` bytes dan magic bytes (`video/mp4`, `video/webm`, `video/quicktime`) sebelum diunggah ke `bucket-portfolio-brian-chandra` sehingga file ilegal/terlalu besar tidak menyentuh storage.
  - Seluruh media disimpan private di bawah `projects/{project_id}/cover/`, `/video/`, dan `/gallery/`, hanya diakses melalui short-lived presigned URL, dan otomatis dihapus (baik saat gagal DB, penggantian cover/video, hapus gambar satuan, maupun penghapusan project cascade).
  - Query list memakai paginasi (`page`/`limit`/`offset`), kolom eksplisit, batch insert galeri dalam 1 transaksi singkat, dan `DeleteWithMediaKeys` mengambil semua `image_object_key` sebelum cascade delete.
- **Verifikasi:**
  - `gofmt -l .`: bersih.
  - `go vet ./...`: lolos (exit code 0).
  - `go test -v -count=1 ./...`: seluruh unit test pada `internal/config`, `internal/handler`, `internal/middleware`, `internal/service` (termasuk `TestValidateVideoUpload`, `TestSlugify`, `TestProjectServiceSlugGenerationAndConflict`, `TestProjectServiceMediaValidationKeysPresignedAndCleanup`, `TestProjectServiceRollbackOnDBFailure`), dan `internal/storage` lolos (`PASS`, exit code 0).
  - `go build ./...`: lolos (exit code 0).

---

## [Stage 5 Share Links & IP Control] - Isolasi Public Home vs. Private Client Share Link + Kontrol & Expired Per-IP
- **Tanggal & Waktu:** 2026-11-30 21:00 WIB
- **Ringkasan Perubahan:** Memperketat endpoint publik `/api/public/projects` agar tidak pernah mengekspos video maupun `project_images` (serta menghapus `/api/public/projects/{slug}`), menyinkronkan skema `client_share_links`, `client_share_ip_rules`, dan `client_share_access_logs`, mengimplementasikan `ShareLinkRepository`, `ShareLinkService`, `ShareLinkHandler`, serta helper `ExtractClientIP` untuk Cloud Run dan seluruh rute `/api/share/{token}` + `/api/admin/share-links*`.
- **File Dibuat / Diubah:**
  - `.agents/skills/references/schema.sql` (diperbarui: tambah tabel `client_share_links`, `client_share_ip_rules` dengan kolom `expires_at TIMESTAMPTZ NULL`, `client_share_access_logs`, indeks, dan trigger `updated_at`)
  - `internal/middleware/auth_middleware.go`, `internal/middleware/auth_middleware_test.go` (diperbarui: ekspor `ExtractClientIP` dengan `net.ParseIP` pada `X-Forwarded-For` dan fallback `RemoteAddr`, plus `TestExtractClientIP`)
  - `internal/repository/project_repository.go` (diperbarui: tambah `ListPublishedByIDs` dan batch `ListImagesByProjectIDs`)
  - `internal/service/project_service.go`, `internal/service/project_service_test.go` (diperbarui: tambah `PublicProjectCardResponse` & `ListPublic` tanpa video/galeri)
  - `internal/handler/project_handler.go`, `internal/handler/project_handler_test.go` (diperbarui: `ListPublic` memakai DTO publik terbatas, hapus handler `GetPublicBySlug`)
  - `internal/repository/share_link_repository.go` (dibuat: CRUD share links, `ListSummaries` dengan `COUNT(DISTINCT ip_address)`, `UpsertAllowedIPRule`, `UpdateIPRule`, dan `CreateAccessLog`/`ListAccessLogs`)
  - `internal/service/errors.go`, `internal/service/share_link_service.go`, `internal/service/share_link_service_test.go` (dibuat: token acak 32 byte `crypto/rand`, validasi link aktif/expired, aturan IP `blocked`, per-IP `expires_at`, policy `strict`/`monitor`, `has_multi_ip_warning`, `OptionalTime` clear `null`, dan full signed media delivery)
  - `internal/handler/response.go`, `internal/handler/share_link_handler.go`, `internal/handler/share_link_handler_test.go` (dibuat/diperbarui: mapping `403 Forbidden`, endpoint `/api/share/{token}`, `/api/share/{token}/projects/{slug}`, dan manajemen `/api/admin/share-links*`)
  - `cmd/api/main.go` (diperbarui: hapus `/api/public/projects/{slug}`, daftarkan `/api/share/*` dan `/api/admin/share-links*`)
  - `.agents/docs/ARCHITECTURE.md`, `.agents/docs/AI_WORKLOG.md` (diperbarui)
- **Keamanan, Skalabilitas & Dampak DB/Storage:**
  - Pemisahan keras akses media: Public Home hanya menampilkan card + `cover_image_url` presigned; video (`<= 5 MB`) dan `project_images` hanya dapat diakses melalui JWT Admin atau Share Link bertoken `crypto/rand` (32 byte).
  - Setiap akses `/api/share/{token}` diaudit ke `client_share_access_logs` (termasuk alasan blokir `link_inactive`, `link_expired`, `ip_blocked`, `ip_expired`, `strict_ip_policy`), menaikkan `access_count` di `client_share_ip_rules`, serta menandai `has_multi_ip_warning = true` bila IP unik > 1.
  - Pengambilan galeri pada share link memakai batch query tunggal (`WHERE project_id = ANY($1::uuid[])`) untuk menghindari N+1 query pada Neon.
- **Verifikasi:**
  - `gofmt -l .`: bersih.
  - `go vet ./...`: lolos (exit code 0).
  - `go test -v -count=1 ./...`: seluruh unit test pada `internal/config`, `internal/handler` (termasuk `TestProjectHandlerPublicEndpoints`, `TestShareLinkHandlerPublicAndBlockedStatus`, `TestShareLinkHandlerAdminEndpoints`), `internal/middleware` (`TestExtractClientIP`), `internal/service` (`TestGenerateShareToken`, `TestShareLinkServiceAccessControlAndMonitoring`), dan `internal/storage` lolos (`PASS`, exit code 0).
  - `go build ./...`: lolos (exit code 0).

---

## [Stage 5 Bugfix] - Sinkronisasi Query & Tipe Kolom Share Link dengan Skema Neon (`INET`, `endpoint_accessed`)
- **Tanggal & Waktu:** 2026-11-30 21:22 WIB
- **Ringkasan Perubahan:** Memperbaiki error `500 Internal Server Error` (`ERROR: column "created_at" does not exist (SQLSTATE 42703)`) saat mengakses `GET /api/share/{token}` dengan menyelaraskan struct, query SQL parameterized, normalisasi IP, serta referensi skema terhadap struktur tabel aktual di PostgreSQL Neon (`client_share_ip_rules` tanpa `created_at`/`updated_at` dengan `ip_address` bertipe `INET`, dan `client_share_access_logs` dengan `ip_address` bertipe `INET` serta kolom `endpoint_accessed`).
- **File Dibuat / Diubah:**
  - `internal/repository/share_link_repository.go` (diperbarui: hapus `created_at`/`updated_at` pada `ClientShareIPRule` & `scanShareIPRule`, baca `host(ip_address)` dan parameter `$2::inet` untuk kolom `INET`, serta gunakan `endpoint_accessed` pada `CreateAccessLog` & `ListAccessLogs`)
  - `internal/service/share_link_service.go`, `internal/service/share_link_service_test.go` (diperbarui: tambah `normalizeClientIPForDB` dengan `net.ParseIP` fallback `0.0.0.0`, isi `EndpointAccessed`, serta tambah unit test `TestShareLinkServiceNormalizesInvalidClientIPAndRecordsEndpoint`)
  - `.agents/skills/references/schema.sql` (diperbarui: selaraskan definisi `client_share_ip_rules` dan `client_share_access_logs` dengan Neon)
  - `.agents/docs/ARCHITECTURE.md`, `.agents/docs/AI_WORKLOG.md` (diperbarui)
- **Keamanan, Skalabilitas & Dampak DB/Storage:**
  - Mencegah error casting PostgreSQL `INET` (`SQLSTATE 22P02`) melalui validasi/normalisasi `net.ParseIP` ke IPv4/IPv6 valid (`0.0.0.0` sebagai fallback aman jika header tidak valid) tanpa mengubah aturan kontrol akses atau audit log.
  - Menggunakan `host(ip_address)` agar pembacaan IP bersih tanpa sufiks `/32` atau `/128`.
- **Verifikasi:**
  - `gofmt -l .`: bersih.
  - `go vet ./...`: lolos (exit code 0).
  - `go test -v -count=1 ./...`: seluruh package lolos (`internal/config`, `internal/handler`, `internal/middleware`, `internal/service` termasuk `TestShareLinkServiceNormalizesInvalidClientIPAndRecordsEndpoint`, dan `internal/storage`, exit code 0).
  - `go build ./...`: lolos (exit code 0).

---

## [Stage 5 Enhancement] - `PATCH /api/admin/share-links/{id}/ips/{ipId}` Mendukung UUID Rule atau Alamat IP Langsung
- **Tanggal & Waktu:** 2026-11-30 21:34 WIB
- **Ringkasan Perubahan:** Memperbarui `ShareLinkService.UpdateIPRule` agar parameter path `{ipId}` pada `PATCH /api/admin/share-links/{id}/ips/{ipId}` dapat menerima baik UUID baris `client_share_ip_rules.id` maupun string alamat IP (IPv4/IPv6 via `net.ParseIP`), sehingga pemanggilan langsung memakai IP tidak lagi langsung mengembalikan `404 resource not found`.
- **File Dibuat / Diubah:**
  - `internal/service/share_link_service.go`, `internal/service/share_link_service_test.go` (diperbarui: lookup rule by UUID atau `net.ParseIP` pada `UpdateIPRule`, plus unit test `TestShareLinkServiceUpdateIPRuleByIPOrUUID`)
  - `.agents/docs/ARCHITECTURE.md`, `.agents/docs/AI_WORKLOG.md` (diperbarui)
- **Keamanan, Skalabilitas & Dampak DB/Storage:**
  - Input non-UUID divalidasi ketat dengan `net.ParseIP` sebelum diteruskan ke query parameterized `GetIPRule` (`$2::inet`), tetap scoped terhadap `share_link_id`.
- **Verifikasi:**
  - `gofmt -l .`: bersih.
  - `go vet ./...`: lolos (exit code 0).
  - `go test -v -count=1 ./...`: seluruh package lolos (termasuk `TestShareLinkServiceUpdateIPRuleByIPOrUUID`, exit code 0).
  - `go build ./...`: lolos (exit code 0).

---

## [Vercel Serverless Adaptation] - Adaptasi Deployment Vercel Free Tier, Direct Presigned Upload & Ekstraksi `internal/app`
- **Tanggal & Waktu:** 2026-12-01 16:55 WIB
- **Ringkasan Perubahan:** Mengadaptasi backend Go agar siap di-deploy ke Vercel Serverless Functions (Free Tier) tanpa menghilangkan server lokal `cmd/api/main.go`: mengekstrak inisialisasi aplikasi & router thread-safe (`sync.Once`) ke `internal/app/app.go`, menambahkan entrypoint `api/index.go` + `vercel.json`, memperketat default pool Neon (`MaxConns=2`, `MaxConnLifetime=15m`, `MaxConnIdleTime=2m`), menambahkan pembacaan `X-Real-IP` sebelum `X-Forwarded-For`, serta menyediakan `POST /api/admin/media/presign-upload` dan dukungan `*_object_key` JSON agar upload media/video (`<= 5 MB`) tetap lolos melewati batas payload `4.5 MB` Vercel.
- **File Dibuat / Diubah:**
  - `internal/app/app.go` (dibuat: inisialisasi shared app/router thread-safe via `sync.Once` + `New` untuk entrypoint lokal & serverless)
  - `cmd/api/main.go` (diperbarui: memakai `app.New` dan tetap mempertahankan `http.Server` & graceful shutdown lokal)
  - `api/index.go` (dibuat: package `handler` dengan `func Handler(w http.ResponseWriter, r *http.Request)` untuk Vercel)
  - `vercel.json` (dibuat: rewrite `/(.*)` -> `/api/index.go` & `functions.api/index.go.maxDuration = 30`)
  - `internal/config/config.go`, `internal/config/config_test.go`, `.env.example` (diperbarui: `DB_MAX_CONNS=2`, `DB_MAX_CONN_LIFETIME=15m`, `DB_MAX_CONN_IDLE_TIME=2m`)
  - `internal/middleware/auth_middleware.go`, `internal/middleware/auth_middleware_test.go` (diperbarui: `ExtractClientIP` membaca `X-Real-IP` lalu `X-Forwarded-For` dengan validasi `net.ParseIP`)
  - `internal/storage/neon.go`, `internal/storage/neon_test.go` (diperbarui: `GeneratePresignedUploadURL` SigV4 PUT + `TestNeonClientGeneratePresignedUploadURL`)
  - `internal/service/media.go`, `internal/service/media_test.go`, `internal/handler/media_handler.go`, `internal/handler/media_handler_test.go` (dibuat/diperbarui: `MediaService.PresignUpload` & `POST /api/admin/media/presign-upload` dengan validasi MIME/ukuran gambar `<= 3 MiB` dan video `<= 5 MB`)
  - `internal/service/profile_service.go`, `internal/handler/profile_handler.go`, `internal/service/gear_service.go`, `internal/handler/gear_handler.go`, `internal/service/project_service.go`, `internal/handler/project_handler.go`, `internal/service/content_service_test.go`, `internal/service/project_service_test.go`, `internal/handler/project_handler_test.go` (diperbarui: menerima pre-uploaded `*_object_key` & metadata via JSON sembari tetap mendukung multipart upload + pembersihan objek lama)
  - `.agents/skills/SKILL.md`, `.agents/docs/ARCHITECTURE.md`, `.agents/docs/AI_WORKLOG.md` (diperbarui: target runtime diubah ke Vercel Serverless Functions)
- **Keamanan, Skalabilitas & Dampak DB/Storage:**
  - `POST /api/admin/media/presign-upload` dilindungi `RequireAdminAuth`, memvalidasi `purpose`, MIME type, dan batas ukuran (`3 MiB` gambar / `5 MB` video) sebelum menerbitkan SigV4 presigned PUT URL ke `bucket-portfolio-brian-chandra` dan key terstruktur acak buatan server.
  - Pre-uploaded `*_object_key` divalidasi prefiks (`profile/`, `gears/`, `projects/`), ekstensi, segmen path (anti path-traversal), dimensi opsional (`<= 6000`), serta batas `video_size_bytes <= 5242880`; penggantian key lama tetap menghapus objek lama dari bucket setelah DB berhasil diupdate.
  - Default `DB_MAX_CONNS=2` & `DB_MIN_CONNS=0` meminimalkan risiko kehabisan koneksi Neon saat banyak cold start serverless bersamaan.
- **Verifikasi:**
  - `gofmt -l .`: bersih.
  - `go vet ./...`: lolos (exit code 0).
  - `go test -v -count=1 ./...`: seluruh unit test pada `internal/config`, `internal/handler` (termasuk `TestMediaHandlerPresignUpload`, `TestProjectHandlerPublicEndpoints`, `TestProjectHandlerAdminCreateAndGallery`), `internal/middleware` (`TestExtractClientIP`), `internal/service` (termasuk `TestMediaServicePresignUpload`, `TestProjectServicePreuploadedObjectKeysAndValidation`, `TestProfileAndGearServicesAcceptPreuploadedObjectKey`), dan `internal/storage` (`TestNeonClientGeneratePresignedUploadURL`) lolos (`PASS`, exit code 0).
  - `go build ./...`: lolos (exit code 0).

---

## [Pre-Deploy Clean Code & Dead Code Audit] - Pembersihan Wasted Code, Deduplikasi Layer & Optimasi Cold Start Vercel
- **Tanggal & Waktu:** 2026-12-01 17:03 WIB
- **Ringkasan Perubahan:** Melakukan audit menyeluruh pada seluruh codebase Go sebelum deployment ke Vercel Serverless Functions: membersihkan sisa komentar/test Cloud Run, menghapus method `GetByID`/`GetBySlug` yang tidak terpakai, menyatukan duplikasi logika presign & DTO project/share-link, menyatukan decoder JSON ketat & response health, mengekstrak helper scan pada repository, serta mengganti hashing Argon2id runtime saat cold start dengan hash konstan precomputed.
- **File Dibuat / Diubah:**
  - `.gitignore` (diperbarui: tambahkan `node_modules/` dan `.vercel/`)
  - `internal/middleware/auth_middleware.go`, `internal/handler/share_link_handler_test.go` (diperbarui: hapus sisa penyebutan Cloud Run)
  - `internal/repository/advantage_repository.go`, `internal/repository/service_repository.go`, `internal/repository/workflow_repository.go`, `internal/repository/gear_repository.go`, `internal/repository/profile_repository.go` (diperbarui: hapus `GetByID` yang tidak dipakai dari advantages/services/workflows serta ekstrak helper `scan*` untuk menghilangkan duplikasi kolom scan)
  - `internal/service/advantage_service.go`, `internal/service/photography_service.go`, `internal/service/workflow_service.go`, `internal/service/gear_service.go`, `internal/service/errors.go`, `internal/service/content_service_test.go` (diperbarui: selaraskan interface repository & bagikan helper `boolOrDefault`)
  - `internal/service/project_service.go`, `internal/service/share_link_service.go` (diperbarui: hapus `GetBySlug` tidak terpakai pada `ProjectRepository` interface dan satukan pembangunan `ProjectDetailResponse` / presigned media via `buildProjectDetailResponse` + `signProjectSummary` + `signProjectImages`)
  - `internal/handler/auth_handler.go`, `internal/handler/health.go` (diperbarui: pakai `decodeStrictJSON` pada `Login` dan `writeJSON` pada `HealthHandler.Check`, hapus helper & import redundan)
  - `internal/service/auth_service.go` (diperbarui: ganti `HashPassword` runtime pada `NewAuthService` dengan `dummyArgon2idHash` konstan agar cold start serverless tidak membuang 64 MiB RAM dan ~200ms CPU)
  - `.agents/docs/AI_WORKLOG.md` (diperbarui)
- **Keamanan, Skalabilitas & Dampak DB/Storage:**
  - Seluruh query SQL terverifikasi memakai placeholder berparameter (`$1`, `$2`), endpoint `/api/admin/*` terproteksi `RequireAdminAuth`, `GET /api/public/projects` tetap tidak mengekspos video/galeri, dan penghapusan objek lama (`*_object_key`) tetap terjaga.
  - Penghapusan komputasi Argon2id pada inisialisasi `AuthService` mempercepat cold start seluruh rute Vercel termasuk endpoint publik & health.
- **Verifikasi:**
  - `gofmt -l .`: bersih.
  - `go vet ./...`: lolos (exit code 0).
  - `go test -v -count=1 ./...`: seluruh package lolos (`internal/config`, `internal/handler`, `internal/middleware`, `internal/service`, dan `internal/storage`, exit code 0).
  - `go build ./...`: lolos (exit code 0).

---

## [Vercel Build Fix] - Set `"framework": null` di `vercel.json` untuk Mencegah Error `unused_function`
- **Tanggal & Waktu:** 2026-12-01 18:56 WIB
- **Ringkasan Perubahan:** Menambahkan `"framework": null` pada `vercel.json` agar Vercel tidak memicu *Go Framework Preset* (yang otomatis menjalankan `cmd/api/main.go` dan melewati direktori `api/`), sehingga `api/index.go` dikompilasi sebagai Vercel Serverless Function dan cocok dengan blok `"functions": { "api/index.go": { "maxDuration": 30 } }`.
- **File Dibuat / Diubah:**
  - `vercel.json` (diperbarui: tambah `"framework": null`)
  - `.agents/docs/ARCHITECTURE.md`, `.agents/docs/AI_WORKLOG.md` (diperbarui)
- **Keamanan, Skalabilitas & Dampak DB/Storage:**
  - Tidak ada perubahan kode runtime/DB/storage; memastikan seluruh request produksi dieksekusi melalui `api/index.go` + `internal/app.GetShared()`.
- **Verifikasi:**
  - `go vet ./...`: lolos (exit code 0).
  - `go build ./...`: lolos (exit code 0).

---

## [Vercel Go Builder Fix] - Pindahkan `internal/app` ke `pkg/app`
- **Tanggal & Waktu:** 2026-12-01 19:02 WIB
- **Ringkasan Perubahan:** Memperbaiki error build Vercel `use of internal package portfolio-brian-backend/internal/app not allowed` (terjadi karena `@vercel/go` membungkus `api/index.go` dalam package `handler/api` di luar prefix module) dengan memindahkan `internal/app/app.go` ke `pkg/app/app.go` dan memperbarui import di `api/index.go` serta `cmd/api/main.go`.
- **File Dibuat / Diubah:**
  - `pkg/app/app.go` (dipindahkan dari `internal/app/app.go`)
  - `api/index.go`, `cmd/api/main.go` (diperbarui: import `portfolio-brian-backend/pkg/app`)
  - `.agents/docs/ARCHITECTURE.md`, `.agents/skills/SKILL.md`, `.agents/docs/AI_WORKLOG.md` (diperbarui)
- **Keamanan, Skalabilitas & Dampak DB/Storage:**
  - Hanya memindahkan package facade inisialisasi (`pkg/app`) agar dapat diimpor wrapper Vercel, sementara seluruh repository/service/config/database/storage tetap terlindungi di dalam `internal/`.
- **Verifikasi:**
  - `gofmt -l .`: bersih.
  - `go vet ./...`: lolos (exit code 0).
  - `go test -v -count=1 ./...`: seluruh package lolos (exit code 0).
  - `go build ./...`: lolos (exit code 0).

---

## [API Contract Documentation] - Dokumentasi API AI-Readable di Root (`API_CONTRACT.md`)
- **Tanggal & Waktu:** 2026-12-07 20:47 WIB
- **Ringkasan Perubahan:** Menganalisis seluruh codebase (`pkg/app`, `internal/handler`, `internal/service`, `internal/repository`, `internal/middleware`) dan membuat dokumentasi kontrak API lengkap yang terstruktur agar siap dibaca AI pada workspace frontend.
- **File Dibuat / Diubah:**
  - `API_CONTRACT.md` (dibuat di root: daftar 44 route, kontrak TypeScript lengkap, spesifikasi per modul, aturan strict JSON, panduan 2-step presigned upload Vercel <= 5 MB, mapping HTTP status, dan checklist audit mismatch frontend)
  - `.agents/docs/ARCHITECTURE.md`, `.agents/docs/AI_WORKLOG.md` (diperbarui)
- **Keamanan, Skalabilitas & Dampak DB/Storage:**
  - Hanya penambahan dokumentasi; tidak ada perubahan kode Go, SQL, maupun konfigurasi runtime.
- **Verifikasi:**
  - Terverifikasi seluruh endpoint, field JSON, tipe data, status code, dan aturan validasi pada `API_CONTRACT.md` cocok 1:1 dengan implementasi Go saat ini (`git status --short` hanya menyentuh file dokumentasi).

---

## [Gears 1-to-Many Refactor] - Pemisahan Kategori `gears` dan Child `gear_items` (Multi-Item & Multi-Image)
- **Tanggal & Waktu:** 2026-12-07 21:21 WIB
- **Ringkasan Perubahan:** Merefaktor domain gears dari 1 tabel tunggal menjadi relasi 1-to-many (`gears` sebagai kategori induk seperti `Camera` tanpa gambar, dan `gear_items` sebagai item anak seperti `Sony A7 III`, `DJI Osmo Pocket 4` yang masing-masing memiliki gambar sendiri). Menambahkan endpoint admin detail kategori (`GET /api/admin/gears/{id}`) dan CRUD child item (`/api/admin/gears/{id}/items`, `/api/admin/gears/{id}/items/{itemId}`), serta dukungan `purpose: "gear_item"` dan `gear_id` pada `POST /api/admin/media/presign-upload`.
- **File Dibuat / Diubah:**
  - `.agents/skills/references/schema.sql` (diperbarui: hapus kolom gambar di `gears`, tambah tabel `gear_items`, index `idx_gear_items_gear_order`, dan trigger `trg_gear_items_updated_at`)
  - `internal/repository/gear_repository.go` (diperbarui: tambah struct & query berparameter `GearItem`, batch `ListItemsByGearIDs`, serta `DeleteWithMediaKeys` transaksional untuk cleanup seluruh objek anak sebelum cascade)
  - `internal/service/media.go` (diperbarui: tambah `GenerateGearItemObjectKey`, field `gear_id`, dan purpose `gear_item` pada `PresignUpload`)
  - `internal/service/gear_service.go` (diperbarui: nested `Items []GearItemResponse` pada `GearResponse`, `GetByID`, `CreateItem`, `UpdateItem`, `DeleteItem`, validasi parent UUID, rollback DB failure, dan cleanup objek lama/cascade)
  - `internal/handler/gear_handler.go`, `pkg/app/app.go` (diperbarui: handler JSON kategori `gears`, handler multipart/JSON `gear_items`, dan registrasi 4 route baru di `adminMux`)
  - `internal/service/content_service_test.go`, `internal/service/media_test.go`, `internal/handler/content_handler_test.go` (diperbarui: cakupan lifecycle parent-child, cascade delete cleanup, pre-uploaded object key, dan `gear_item` presign)
  - `.agents/docs/ARCHITECTURE.md`, `.agents/docs/AI_WORKLOG.md` (diperbarui)
- **Keamanan, Skalabilitas & Dampak DB/Storage:**
  - Seluruh query SQL `gears` dan `gear_items` memakai placeholder berparameter `pgxpool` dan batch `ANY($1::uuid[])` agar bebas N+1 query.
  - `DeleteWithMediaKeys` mengoleksi seluruh `image_object_key` milik anak sebelum menghapus kategori induk agar tidak meninggalkan file yatim di bucket private Neon Object Storage.
  - Rute mutasi kategori dan item tetap terproteksi `RequireAdminAuth`, dengan batas gambar `<= 3 MiB` dan validasi magic bytes / `object_key` prefix `gears/`.
- **Verifikasi:**
  - `gofmt -l .`: bersih.
  - `go vet ./...`: lolos (exit code 0).
  - `go test -v -count=1 ./...`: seluruh package (`internal/config`, `internal/handler`, `internal/middleware`, `internal/service`, `internal/storage`) lolos (`PASS`, exit code 0).
  - `go build ./...`: lolos (exit code 0).

---

## [Frontend API Contract] - `api_contract.md` untuk Deployment Vercel & Skema Gears Baru
- **Tanggal & Waktu:** 2026-12-07 21:29 WIB
- **Ringkasan Perubahan:** Membuat `api_contract.md` di root repository yang berorientasi AI-executable untuk workspace frontend (`"baca file api_contract.md dan jalankan perintahnya"`), menargetkan URL produksi `https://demo-portfolio-brian-chandra-backen.vercel.app` serta mencakup seluruh 48 route, kontrak TypeScript 1:1, perubahan breaking 1-to-many `gears` + `gear_items`, alur presigned upload 2-tahap (`<= 4.5 MB` Vercel payload limit), dan checklist audit frontend.
- **File Dibuat / Diubah:**
  - `api_contract.md` (dibuat di root)
  - `.agents/docs/ARCHITECTURE.md`, `.agents/docs/AI_WORKLOG.md` (diperbarui)
- **Keamanan, Skalabilitas & Dampak DB/Storage:**
  - Hanya pembaruan dokumentasi kontrak API; tidak ada perubahan kode Go, SQL, maupun kredensial.
- **Verifikasi:**
  - Terverifikasi seluruh 48 route, TypeScript DTO, error code mapping, dan aturan media cocok 1:1 dengan implementasi Go commit `82fe598`.

---

## [Multi-User RBAC & Flexible Admin Menu] - Implementasi Penuh 71 Route, `token_version` & Migrasi Neon
- **Tanggal & Waktu:** 2026-12-09 17:17 WIB
- **Ringkasan Perubahan:** Mengimplementasikan sistem Multi-User RBAC (39 canonical permissions, M:N `roles` ↔ `permissions`, multi-role `admin_users` dengan `is_active`, `is_super_admin`, `token_version` stateless revocation, serta anti-lockout invariants) dan Flexible Admin Menu (`admin_menus` 2-level, label/ikon/visibilitas/urutan dinamis, `menu_roles` scoping, empty group pruning, anti-cycle reorder, dan `reset-defaults`), sehingga total endpoint backend bertambah dari 48 menjadi 71 route.
- **File Dibuat / Diubah:**
  - `migrations/001_rbac_and_menus.sql`, `.agents/skills/references/schema.sql` (dibuat/diperbarui: skema DDL & seed idempoten 39 permissions, 4 starter roles, bootstrap super admin, 8+4 default `admin_menus`)
  - `internal/repository/auth_repository.go`, `internal/repository/rbac_repository.go`, `internal/repository/menu_repository.go`, `internal/repository/overview_repository.go` (dibuat/diperbarui)
  - `internal/service/errors.go`, `internal/service/auth_service.go`, `internal/service/rbac_service.go`, `internal/service/menu_service.go`, `internal/service/overview_service.go` (dibuat/diperbarui)
  - `internal/middleware/auth_middleware.go` (diperbarui: `SessionAuthenticator` + `RequirePermission` + `RequireAnyPermission`)
  - `internal/handler/response.go`, `internal/handler/auth_handler.go`, `internal/handler/media_handler.go`, `internal/handler/rbac_handler.go`, `internal/handler/menu_handler.go`, `internal/handler/overview_handler.go`, `pkg/app/app.go` (dibuat/diperbarui: 71 route + dynamic permission check pada `presign-upload`)
  - `internal/service/auth_service_test.go`, `internal/middleware/auth_middleware_test.go`, `internal/handler/auth_handler_test.go`, `internal/handler/media_handler_test.go`, `internal/service/rbac_service_test.go`, `internal/service/menu_service_test.go`, `internal/handler/rbac_menu_handler_test.go` (dibuat/diperbarui)
  - `api_contract.md`, `.agents/docs/ARCHITECTURE.md`, `.agents/docs/AI_WORKLOG.md` (diperbarui ke 71 route)
- **Keamanan, Skalabilitas & Dampak DB/Storage:**
  - `RequireAdminAuth` memverifikasi signature JWT, `is_active = TRUE`, serta kesesuaian `tv == admin_users.token_version` di DB tanpa memerlukan Redis, dan `401` dipisahkan tegas dari `403`.
  - Seluruh query tetap memakai placeholder berparameter `pgxpool` tanpa N+1 (`ANY($1::uuid[])`, batch role/permission insert, single-query overview), dengan `DisallowUnknownFields` pada seluruh endpoint JSON baru.
  - Transaksi DB (`FOR UPDATE`) mencegah self-delete/deactivate, pencabutan role `super_admin` terakhir, modifikasi `super_admin` permissions, dan penghapusan role/menu sistem (`is_system = true`).
- **Verifikasi:**
  - `gofmt -l .`: bersih.
  - `go vet ./...`: lolos (exit code 0).
  - `go test -count=1 ./...`: seluruh package (`internal/config`, `internal/handler`, `internal/middleware`, `internal/service`, `internal/storage`) lolos (`PASS`, exit code 0).
  - `go build ./...`: lolos (exit code 0).

---

## [Profile Tagline Admin] - Penambahan Field `tagline_admin` pada `personal_information`
- **Tanggal & Waktu:** 2026-12-09 19:11 WIB
- **Ringkasan Perubahan:** Menambahkan kolom opsional `tagline_admin VARCHAR(255)` tepat setelah `tagline` pada domain profil (`personal_information`): schema referensi, repository `PersonalInformation`, DTO `ProfileResponse` & `UpsertProfileInput`, handler JSON/multipart `ProfileHandler`, serta unit test terkait.
- **File Dibuat / Diubah:**
  - `.agents/skills/references/schema.sql` (diperbarui: tambah kolom `tagline_admin` setelah `tagline`)
  - `internal/repository/profile_repository.go` (diperbarui: `Get`, `Upsert`, `scanPersonalInformation` sertakan `tagline_admin`)
  - `internal/service/profile_service.go` (diperbarui: validasi opsional maks 255 karakter + mapping `tagline_admin`)
  - `internal/handler/profile_handler.go` (diperbarui: terima `tagline_admin` pada JSON maupun `multipart/form-data`)
  - `internal/service/content_service_test.go`, `internal/handler/content_handler_test.go`, `.agents/docs/AI_WORKLOG.md` (diperbarui)
- **Keamanan, Skalabilitas & Dampak DB/Storage:**
  - Query SQL tetap memakai placeholder berparameter `pgxpool` (`$1..$14`), panjang string divalidasi `<= 255` karakter, dan tidak ada field sensitif tambahan.
- **Verifikasi:**
  - `gofmt -l .`: bersih.
  - `go vet ./...`: lolos (exit code 0).
  - `go test -count=1 ./...`: seluruh package lolos (`PASS`, exit code 0).
  - `go build ./...`: lolos (exit code 0).