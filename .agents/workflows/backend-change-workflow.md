---
description: Standard execution, security/scalability check, verification, and worklog workflow for portfolio_brian_chandra/backend
---

# Backend Change Workflow

1. **Inspect Context & Existing Tree**
   - Read `.agents/skills/SKILL.md` (and `.agents/skills/portfolio-brian-backend/SKILL.md` if present), `.agents/docs/ARCHITECTURE.md`, and recent entries in `.agents/docs/AI_WORKLOG.md`.
   - Inspect existing files in `cmd/`, `internal/`, and `go.mod` before writing code so paths, package names, and conventions match the repository.

2. **Check Security, Scalability & Architecture Fit**
   - Preserve `Handler -> Service -> Repository` boundaries.
   - Verify parameterized SQL (`pgxpool`), `context.Context` timeouts, conservative pool settings, input/MIME/size validation (`<= 5242880` bytes for video), auth checks on CMS routes, private Neon Object Storage usage (`UsePathStyle: true` + SigV4 short-lived presigned URLs), and cleanup of replaced/deleted `*_object_key` assets.

3. **Implement Changes Cleanly**
   - Write modular, idiomatic Go code with explicit error wrapping (`%w`) and structured, non-sensitive error responses.
   - Update `.agents/docs/ARCHITECTURE.md` whenever packages, files, routes, or architectural responsibilities change.

4. **Run Verification**
   - Run `go vet ./...` and `go test ./...` (or `go build ./...`). Fix any compilation, vet, or test failures before completing the task.

5. **Record Change Log**
   - Append a clear entry to `.agents/docs/AI_WORKLOG.md` documenting the date/time, summary, files created/modified, security/DB/storage impact, and verification results.
