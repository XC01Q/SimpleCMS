# AGENTS.md — SimpleCMS Engineering & Security Rules

Repository-wide rules for every human and AI contributor working on **SimpleCMS**.

## 1. Core Principles

- Simple CMS out of the box, with everything beyond core functionality structured as opt-in modules.
- Small, auditable dependencies; compile to a single self-contained binary (`simplecms`).
- Zero Node.js, npm, or frontend bundlers in build or runtime.
- Privacy by default: zero cookies on public traffic, minimal fingerprinting, no silent tracking.

## 2. Stack & Dependency Constraints

- **Language & runtime:** Go (exact version from `go.mod`), stdlib `net/http` router (`METHOD /path/{param}`), pure-Go SQLite (`modernc.org/sqlite` in WAL mode, foreign keys ON), `//go:embed` for migrations, templates, locales, and static assets.
- **Frontend:** `html/template`, HTMX, and minimal vanilla ES modules / CSS.
- **New dependencies:** forbidden unless explicitly justified in the PR/report and passing `govulncheck ./...` cleanly.

## 3. Module Contract

Each feature module lives under `internal/modules/<id>` (details will be tracked in `docs/en/MODULES.md`):

- Never import internal packages of another module; communicate solely through `internal/domain` interfaces and the event bus.
- Own module-scoped migrations (`module` namespace), permissions, settings, HTTP routes, navigation items, background workers, templates, locales, and docs.
- **Disabled module behavior:** HTTP routes MUST return plain uniform `404 Not Found`, nav items stay hidden, background workers do not start, and stored database records are preserved safely.

## 4. Security (Mandatory for All Code)

- Use strictly parameterized SQL queries (`?`); never interpolate user input into SQL.
- Enforce CSRF tokens on all mutating routes (`POST`/`PUT`/`PATCH`/`DELETE`), including HTMX requests.
- Enforce authentication + explicit resource ownership / authorization check (IDOR protection) in every protected handler.
- Apply per-IP rate limiting on public `POST` endpoints (`/setup`, login, `/api/cli`, submissions).
- Sanitize all user-supplied/rendered HTML (`goldmark` + strict `bluemonday` policy).
- Maintain strict CSP without `unsafe-inline` or `unsafe-eval` scripts; new sources must be `'self'` only unless explicitly scoped (e.g. Turnstile when enabled).
- Secrets (API tokens, session secrets, Turnstile secrets) MUST NEVER appear in logs, HTML, HTTP error payloads, SSE streams, exports, or unencrypted backups.
- Return uniform responses for hidden vs non-existent resources (never leak existence via `403` vs `404` or differing login failure messages).
- Never persist raw visitor IPs in analytics or rate limiters; store only daily-salted SHA-256 hashes.

## 5. Privacy & Origin IP Protection

- Outbound server requests (healthchecks, IndexNow, Cloudflare API, Turnstile) must use a minimal neutral `User-Agent`, short explicit timeouts, disabled redirects, and host allowlists.
- Outbound email MUST go through an external SMTP/relay provider — never send mail directly from the origin VPS, or headers will leak the origin IP.
- Use placeholders only across code, tests, and docs (`example.com`, `203.0.113.10`, `YourHandle`).

## 6. Internationalization (i18n)

- Supported languages: `en`, `ru`, `fr`, `es`, `de`, `uk`, `ja` (`en` is base & fallback).
- Zero hardcoded UI strings in templates, handlers, or JS (`T` / `Tn` and `data-i18n`/JSON only).
- Every new translation key must be added across all 7 `web/locales/<lang>.json` files with identical `{placeholders}` and valid locale plural forms (`.one/.few/.many` for `ru`/`uk`, `.other` for `ja`). Verify with `make i18n-check`.

## 7. Documentation

- Every module and user-facing feature MUST ship documentation across all 7 languages in `docs/<lang>/modules/<id>.md` using [`docs/_templates/MODULE.md`](docs/_templates/MODULE.md).
- Keep CLI commands, filenames, environment variables, URLs, and fenced code blocks untranslated and byte-identical across all 7 languages.
- Keep environment variables synchronized across `.env.example`, `internal/config/config.go`, and all 7 `docs/<lang>/CONFIGURATION.md` files. Verify with `make docs-check`.

## 8. Testing & Coverage

- Add unit and E2E (`httptest`) tests for all new logic, RBAC/permission matrices, and negative security cases (XSS, CSRF bypass, IDOR, bad magic bytes, forged `CF-*`/`X-Origin-Auth` headers, rate limits).
- Run `go test -race ./...` cleanly.
- Maintain >= 80% test coverage on security-critical packages (`auth`, RBAC, moderation, sanitization, vault/crypto).

## 9. Definition of Done

Every stage or PR is complete ONLY when all items below pass:

1. `make ci` is green (`build`, `vet`, `test -race`, `golangci-lint`, `govulncheck`, `gosec`, `gitleaks`, `shellcheck`, docs/i18n checks).
2. All GitHub Actions workflow jobs are green; zero `continue-on-error` and zero disabled checks.
3. Zero `TODO`, `FIXME`, or stub implementations.
4. Migrations are reversible/safe on existing databases and non-destructive on module disable.
5. New settings and env vars are wired into `.env.example`, all 7 `docs/<lang>/CONFIGURATION.md`, and settings UI.
6. New modules are registered in presets; docs (`docs/<lang>/modules/<id>.md`) and all 7 UI locales are complete.
7. Manual user steps and verification outputs are listed using [`docs/_templates/PROMPT-REPORT.md`](docs/_templates/PROMPT-REPORT.md).

## 10. Performance & Size Budgets

- Keep core JS within task budgets (e.g., `web/static/js/background.js <= 12 KB`); lazy-load heavy UI scenes or optional modules.
- Preserve baseline Lighthouse scores (`Performance >= 99`, `Accessibility = 100`).

## 11. Commits

- Use Conventional Commits (`feat(...)`, `fix(...)`, `ci(...)`, `docs(...)`, `refactor(...)`, `test(...)`).
- One logical unit of work = one clean commit with accompanying tests.

## 12. Blockers & Discrepancies

- Never fabricate command outputs, pass statuses, or benchmarks, and never weaken or bypass checks to force a green build.
- If a check cannot pass or an upstream spec conflicts with a prompt, stop, document the exact discrepancy or failure in the report, and propose concrete options.
