# Release Guide

This document defines the release process, version alignment, cross-platform build targets, verification steps, and upgrade guidance for **SimpleCMS**.

Return to the [project README](../README.md) or view the [Changelog](../CHANGELOG.md).

## Version Alignment

Keep the release version synchronized across all canonical locations before tagging:

| File | Symbol / Field | Current Version |
| :--- | :--- | :--- |
| `internal/server/server.go` | `const Version` | `1.0.0` |
| `api/openapi.yaml` | `info.version` | `1.0.0` |
| `internal/modules/core/module.go` | `(m *Module) Version()` | `1.0.0` |

## Compatibility Notes

- **Go toolchain:** `1.26.12` (see [go.mod](../go.mod)).
- **Runtime model:** single self-contained static binary (`CGO_ENABLED=0`) using pure-Go SQLite (`modernc.org/sqlite` in WAL mode) and `//go:embed` for templates, locales, migrations, and static assets.
- **No native Go plugins:** all 14 modules are compiled into the binary and toggled at runtime through the module registry and presets.
- **No Node.js / npm:** zero frontend build step in development, CI, or release packaging.

## Pre-Release Checklist

1. Confirm version alignment across `internal/server/server.go`, `api/openapi.yaml`, and `internal/modules/core/module.go`.
2. Update [CHANGELOG.md](../CHANGELOG.md) — move verified entries from `[Unreleased]` into the new version heading when cutting a tag.
3. Run the full local verification suite matching [.github/workflows/ci.yml](../.github/workflows/ci.yml):
   ```bash
   make scripts-check
   make ci
   ```
4. Verify no unreviewed `TODO`/`FIXME` items, stray secrets, or non-placeholder domains/IPs exist in the diff.
5. Tag the commit with Semantic Versioning (`v1.0.0`) and push the tag to trigger [.github/workflows/release.yml](../.github/workflows/release.yml):
   ```bash
   git tag -a v1.0.0 -m "SimpleCMS v1.0.0"
   git push origin v1.0.0
   ```

## Cross-Platform Build Targets & Checksums

On every pushed `v*` tag, [.github/workflows/release.yml](../.github/workflows/release.yml) runs `go vet ./...` and `go test -race -count=1 ./...`, then cross-compiles static binaries with `CGO_ENABLED=0 -trimpath -ldflags="-s -w"`:

| OS | Architecture | Artifact |
| :--- | :--- | :--- |
| Linux | `amd64` | `simplecms-linux-amd64` |
| Linux | `arm64` | `simplecms-linux-arm64` |
| macOS | `amd64` | `simplecms-darwin-amd64` |
| macOS | `arm64` | `simplecms-darwin-arm64` |
| Windows | `amd64` | `simplecms-windows-amd64.exe` |
| Windows | `arm64` | `simplecms-windows-arm64.exe` |

Checksums are generated into `checksums.txt` using `sha256sum`, and a multi-arch container image (`linux/amd64`, `linux/arm64`) is published to `ghcr.io/<owner>/<repo>`.

### Verifying Downloaded Binaries

On Linux or macOS:

```bash
sha256sum -c checksums.txt --ignore-missing
```

On Windows PowerShell:

```powershell
Get-FileHash .\simplecms-windows-amd64.exe -Algorithm SHA256
Get-Content .\checksums.txt | Select-String 'simplecms-windows-amd64.exe'
```

## Upgrade & SQLite Backup Guidance

Always back up your data before upgrading a running instance:

1. **Create a backup:** export a full `.zip` backup (created safely with SQLite `VACUUM INTO`) from the admin console, or copy your database file while stopped alongside the `data/media/` directory (or your configured `SIMPLECMS_MEDIA_DIR`) and `.env`.
2. **Preserve `SIMPLECMS_SECRET`:** rotating `SIMPLECMS_SECRET` invalidates active session cookies and breaks decryption of secrets stored in the encrypted Vault.
3. **Replace binary or image:** swap in the verified release binary (or pull the new GHCR tag with `docker compose pull && docker compose up -d`). Embedded SQLite migrations run automatically and non-destructively on startup.
4. **Verify health:** confirm the node responds cleanly on the loopback-only health endpoint:
   ```bash
   curl -fsS http://127.0.0.1:8080/api/health
   ```
5. **Rollback if needed:** stop the service, restore the previous binary/image tag together with your pre-upgrade database backup, and restart.

## Pre-Release Hardening Summary

The following hardening changes are tracked under `[Unreleased]` in [CHANGELOG.md](../CHANGELOG.md) and have not yet been cut into a tagged release:

- **Module Registry & Lifecycle:** transitive hard-dependency expansion in `ApplyPreset` (always keeping `core` enabled), `active_preset` transition to `"custom"` when `SyncModuleStates` diverges from the active preset, `r.lifecycleMu` locking in `StartJobs` to prevent lifecycle races, and explicit documentation of the non-atomic SQLite DDL migration limitation on mid-way failure.
- **Static Caching:** `Cache-Control: public, max-age=3600` restricted strictly to `?v=<web.StaticVersion()>` and RFC 9110 `If-None-Match` parsing (`*`, comma-separated lists, weak `W/` comparison).
- **Redirect & Admin Banner Security:** decoded `u.Path` validation in `safeAccountRedirect` (rejecting CR/LF, `\t`, `\`, and `//` prefixes), `\t` rejection in `redirectModeration`, allowlisted `?ok=` status codes in `CommentsHandler.HandleAdminPage`, and sanitized `?err=` banners (ASCII control chars stripped, 200-rune cap) in `CommentsHandler.HandleAdminPage` and `ModerationAdminHandler.HandlePage`.
- **Pagination, Accessibility & Tests:** moderation report pagination bounds (`maxReportPage = 100000`), `aria-label="Pagination"` / `aria-current="page"`, preserved `report_status` filters, plus regression and concurrency tests covering registry invariants, pagination beyond 50 / ID > 200, decoded redirects, cache headers, and banner spoofing.
- **CI Supply-Chain Hardening:** SHA-256 verification for `gitleaks` (from official `gitleaks_${GITLEAKS_VERSION}_checksums.txt`) and `shellcheck` (via pinned `SHELLCHECK_SHA256`) in [.github/workflows/ci.yml](../.github/workflows/ci.yml).

## Draft `v1.0.0` Release Notes

> Use the notes below when publishing the `v1.0.0` GitHub Release (generated artifacts are attached automatically by `softprops/action-gh-release`).

- **Modular Single-Binary Core:** 14 compiled-in modules under `internal/modules/` with runtime toggles, typed async `EventBus`, and 4 presets (`minimal`, `blog`, `community`, `full`).
- **Cyber-GNOME UI & WebGL2 Engine:** 4-window terminal HUD, 5 zero-FOUC themes, lazy-loaded WebGL2 background engine with 14 procedural scenes, Canvas 2D/static fallbacks, and gated EventBus FX.
- **Content, Media & SEO:** Markdown publishing (`goldmark` + `chroma` + `bluemonday`), revisions, Construct portfolio with outbound healthchecks, Floyd-Steinberg dithered media pipeline, OpenGraph/JSON-LD, procedural 1200×630 OG cards, dynamic sitemaps with `hreflang`, IndexNow, redirects, and 404 monitoring.
- **Accounts, RBAC & Moderation:** Dual isolated sessions (`HttpOnly`, `SameSite=Strict` admin / `SameSite=Lax` user), RBAC `Can(...)` with self-lockout protection, recovery codes, `/me` author portal, pre-publish moderation queue, nested comments, reactions, and SSE notifications.
- **Cloudflare & Origin OPSEC:** Cloudflare Tunnel and Proxy (`Caddyfile.cloudflare`) support, constant-time `X-Origin-Auth` verification, customizable `SIMPLECMS_ADMIN_PATH`, Turnstile with emergency CLI recovery, and `scripts/check-origin.sh`.
- **7-Language Support:** Embedded UI catalogs and translated documentation for `en`, `ru`, `fr`, `es`, `de`, `uk`, and `ja`, validated by `scripts/check-i18n.sh` and `scripts/check-docs.sh`.
- **Hardened Release Pipeline:** Multi-arch static binaries (`linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`, `windows/amd64`, `windows/arm64`), `sha256sum` checksums, and multi-arch GHCR Docker images.
