# Contributing to SimpleCMS

Thank you for contributing to **SimpleCMS**. Review the engineering, security, internationalization, and documentation standards below before opening a pull request. Security vulnerability disclosures are covered in [SECURITY.md](SECURITY.md).

## Core Principles & Stack Constraints

- Keep the CMS simple out of the box, with everything beyond core functionality structured as opt-in modules.
- Prefer small, auditable dependencies and compile to a single self-contained binary (`simplecms`).
- Zero Node.js, npm, or frontend bundlers in build or runtime.
- Privacy by default: zero cookies on public traffic, minimal fingerprinting, and no silent tracking.
- **Backend:** Go (matching [go.mod](go.mod)), stdlib `net/http` router (`METHOD /path/{param}`), pure-Go SQLite (`modernc.org/sqlite` in WAL mode with foreign keys enabled), and `//go:embed` for migrations, templates, locales, and static assets.
- **Frontend:** `html/template`, HTMX, and minimal vanilla ES modules / CSS.
- **New dependencies:** avoid adding dependencies unless explicitly justified in the PR description and passing `govulncheck ./...` cleanly.

## Local Development Setup

- Install Go `1.26.12+` (matching [go.mod](go.mod)) and Git/Bash tools.
- Verify scripts, 7-language locales, and documentation links before pushing:

```bash
make scripts-check
make ci
```

## Module Contract & How to Add a New Go Module

1. Review the reference example in [examples/hello-module/module.go](examples/hello-module/module.go) and the architecture contract in [Module System and Presets](docs/en/MODULES.md).
2. Create `internal/modules/<id>/module.go` implementing `module.Module` (or embedding `module.BaseModule`). Never import internal packages of sibling modules; communicate solely through `internal/domain` interfaces and the typed `EventBus`.
3. Own module-scoped migrations under `internal/modules/<id>/migrations/` (`0001_<id>.sql`, `module` namespace), permissions, settings, HTTP routes, navigation items, background workers, templates, locales, and docs.
4. **Disabled module behavior:** HTTP routes MUST return plain uniform `404 Not Found`, nav items stay hidden, background workers do not start, and stored database records are preserved safely.
5. Register the module in `internal/server/modules.go`, presets in `internal/module/presets.go`, and ship documentation across all 7 languages under `docs/<lang>/modules/<id>.md` using [the module doc template](docs/_templates/MODULE.md).

## Security Rules (Mandatory)

- Use strictly parameterized SQL queries (`?`); never interpolate user input into SQL.
- Enforce CSRF tokens on all mutating routes (`POST`/`PUT`/`PATCH`/`DELETE`), including HTMX requests.
- Enforce authentication plus explicit resource ownership / authorization checks (IDOR protection) in every protected handler.
- Apply per-IP rate limiting on public `POST` endpoints (`/setup`, login, `/api/cli`, submissions).
- Sanitize all user-supplied and rendered HTML (`goldmark` + strict `bluemonday` policy).
- Maintain a strict CSP without `unsafe-inline` or `unsafe-eval` scripts; new sources must be `'self'` only unless explicitly scoped (for example, Turnstile when enabled).
- Secrets (API tokens, session secrets, Turnstile secrets) MUST NEVER appear in logs, HTML, HTTP error payloads, SSE streams, exports, or unencrypted backups.
- Return uniform responses for hidden vs non-existent resources (never leak existence via `403` vs `404` or differing login failure messages).
- Never persist raw visitor IPs in analytics or rate limiters; store only daily-salted SHA-256 hashes.

## Privacy & Origin IP Protection

- Outbound server requests (healthchecks, IndexNow, Cloudflare API, Turnstile) must use a minimal neutral `User-Agent`, short explicit timeouts, disabled redirects, and host allowlists.
- Outbound email MUST go through an external SMTP/relay provider — never send mail directly from the origin VPS, or headers will leak the origin IP.
- Use placeholders only across code, tests, and docs (`example.com`, `203.0.113.10`, `YourHandle`).

## How to Add a WebGL2 Background Scene

1. Implement a vanilla ES module (`<= 6144` bytes, zero `eval` or canvas text) under `web/static/js/bg/scenes/<id>.js` exporting `{ id, name, params, init, resize, update, render, render2D, dispose }` — step-by-step instructions and starter code are in [Background Engine & Scenes](docs/en/BACKGROUNDS.md).
2. Register the scene with 3 presets in `web/static/js/bg/scenes.json`, `internal/handler/background_handler.go`, `internal/modules/background/module.go`, `web/static/js/bg/math.js`, and `web/templates/layout.html`.
3. Add `bg.scene.<id>` and `bg.preset.*` keys to all 7 `web/locales/<lang>.json` files and `internal/i18n/i18n.go`, then document the scene in all 7 `docs/<lang>/BACKGROUNDS.md` files.

## Internationalization (i18n) & Documentation

- Supported languages: `en`, `ru`, `fr`, `es`, `de`, `uk`, `ja` (`en` is base and fallback).
- Zero hardcoded UI strings in templates, handlers, or JS (`T` / `Tn` and `data-i18n`/JSON only).
- Add every new translation key across all 7 `web/locales/<lang>.json` files with identical `{placeholders}` and valid locale plural forms (`.one/.few/.many` for `ru`/`uk`, `.other` for `ja`). Follow [docs/i18n/README.md](docs/i18n/README.md) and [docs/i18n/GLOSSARY.md](docs/i18n/GLOSSARY.md). Verify with `make i18n-check`.
- Native-speaker reviews of non-English translations (`ru`, `fr`, `es`, `de`, `uk`, `ja`) are especially appreciated.
- Ship user-facing feature and module docs across all 7 languages (`docs/<lang>/modules/<id>.md` from [docs/_templates/MODULE.md](docs/_templates/MODULE.md)).
- Keep CLI commands, filenames, environment variables, URLs, and fenced code blocks untranslated and byte-identical across all 7 languages.
- Keep environment variables synchronized across `.env.example`, `internal/config/config.go`, settings UI, and all 7 `docs/<lang>/CONFIGURATION.md` files. Verify with `make docs-check`.

## Testing, Coverage & Performance Budgets

- Add unit and E2E (`httptest`) tests for new logic, RBAC/permission matrices, and negative security cases (XSS, CSRF bypass, IDOR, bad magic bytes, forged `CF-*`/`X-Origin-Auth` headers, rate limits).
- Run `go test -race ./...` cleanly and maintain `>= 80%` test coverage on security-critical packages (`auth`, RBAC, moderation, sanitization, vault/crypto).
- Keep core JS within task budgets (for example, `web/static/js/background.js <= 12 KB`), lazy-load heavy UI scenes or optional modules, and preserve baseline Lighthouse targets (`Performance >= 99`, `Accessibility = 100`).

## Commit & Pull Request Checklist

- Use Conventional Commits (`feat(...)`, `fix(...)`, `ci(...)`, `docs(...)`, `refactor(...)`, `test(...)`). One logical unit of work = one clean commit with accompanying tests.
- Zero `TODO`, `FIXME`, or stub implementations.
- Migrations must be safe/reversible on existing databases and non-destructive on module disable.
- Never commit personal IPs, domains, e-mail addresses, or API secrets (`example.com` and `203.0.113.10` only).
- Ensure `make ci` is green (`build`, `vet`, `test -race`, `golangci-lint`, `govulncheck`, `gosec`, `gitleaks`, `shellcheck`, docs/i18n checks) with zero `continue-on-error` or weakened checks.
