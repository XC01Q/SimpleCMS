# Stage Report Template (`PROMPT-REPORT`)

Use this structure for the final report of every completed prompt or PR. Only state paths, symbols, byte sizes, timings, and test outputs directly observed after the final edit.

## 1. Summary & Commits

- `<commit-hash>` — concise Conventional Commit message (`<type>(<scope>): <summary>`).

## 2. Changed Files

Group by area (core/modules, migrations, handlers/templates, locales, static JS/CSS, CI/scripts, docs):

- `path/to/file` — short description of what changed.

## 3. Verification Results

| Check | Command | Result | Notes / Scope |
| :--- | :--- | :--- | :--- |
| Shell & Scripts | `make scripts-check` | PASS / FAIL | Shell syntax, `shellcheck`, `check-i18n.sh`, `check-docs.sh` |
| Go Vet | `go vet ./...` | PASS / FAIL | — |
| Tests (`-race`) | `go test -race ./...` | PASS / FAIL | Package count & critical package coverage (`>= 80%`) |
| Linter | `golangci-lint run ./...` | PASS / FAIL | Config verified, `0` issues |
| Vulnerabilities | `govulncheck -show verbose ./...` | PASS / FAIL | `0` code-affected vulnerabilities |
| Security Scan | `gosec ./...` | PASS / FAIL | Files/lines scanned, issues, `#nosec` count |
| Secret Scan | `gitleaks detect --config .gitleaks.toml` | PASS / N/A | Findings count |
| Build & Docker | `make build` / `docker compose config` | PASS / FAIL | Targets built cleanly |
| GitHub CI | `gh run list` | PASS / FAIL | All CI jobs green |

## 4. Asset Sizes, Coverage & Lighthouse

- **JS / CSS (`web/static/`):** list exact byte sizes against task budgets.
- **Locales (`web/locales/*.json`):** list exact byte sizes and key parity status.
- **Lighthouse (when UI changed):** Before vs After (`Performance`, `Accessibility`, `FCP`, `LCP`, `TBT`, `CLS`).

## 5. Discrepancies & Design Decisions

- Note any spec/upstream API mismatches, architecture choices, dependency justifications, `#nosec` rationale, or local vs CI environment differences.

## 6. Manual User Steps

- Exact actions the operator/maintainer must take outside the repository (e.g., `git push`, Cloudflare Dashboard API tokens/Tunnel tokens, DNS records, `.env` secrets, external `scripts/check-origin.sh` run).

## 7. Honest Limitations & Open Items

- Tools not available locally (if deferred to GitHub Actions), translation sections recommended for native-speaker review, or explicitly bounded caveats.
