# Phase 11.2 Repository Cleanup Report

Summary of repository hygiene, broken-link fixes, documentation consolidation, and comment cleanup performed on top of commit `7ec78b3` (where `CODE_OF_CONDUCT.md` was removed).

## Removed Paths & Reasons

| Path | Reason |
| :--- | :--- |
| `AGENTS.md` | Consolidated into `CONTRIBUTING.md` so all contributors follow a single canonical engineering and security handbook. |
| `docs/_templates/PROMPT-REPORT.md` | AI-specific stage report template removed; not part of the public project contributor workflow. |
| `docs/REPOSITORY_CLEANUP_REPORT.md` | Superseded by this report (`docs/reports/PHASE11_2_CLEANUP_REPORT.md`). |

`CODE_OF_CONDUCT.md` remains deleted per commit `7ec78b3` and was not recreated.

## Broken `CODE_OF_CONDUCT.md` References Removed

- `README.md`
- `CONTRIBUTING.md`
- `CHANGELOG.md`
- `.dockerignore`
- `scripts/check-docs.sh`
- `internal/config/infra_check_test.go`

## Documentation Consolidation (`AGENTS.md` -> `CONTRIBUTING.md`)

Merged core principles, stack/dependency constraints, module contract and disabled-module behavior, mandatory security rules, privacy/origin-IP protection rules, 7-language i18n and documentation parity requirements, testing/coverage and performance budgets, and commit/PR checklist into `CONTRIBUTING.md` as concise human-contributor prose with zero AI-agent or `PROMPT-REPORT.md` references.

Updated remaining references from `AGENTS.md` to `CONTRIBUTING.md` in:

- `.github/pull_request_template.md`
- `docs/en/SECURITY.md`, `docs/ru/SECURITY.md`, `docs/fr/SECURITY.md`, `docs/es/SECURITY.md`, `docs/de/SECURITY.md`, `docs/uk/SECURITY.md`, `docs/ja/SECURITY.md`
- `scripts/check-docs.sh` (removed `AGENTS.md`, `CODE_OF_CONDUCT.md`, `docs/_templates/PROMPT-REPORT.md`, and the `AGENTS.md <= 200 lines` check)
- `internal/config/infra_check_test.go` (removed `AGENTS.md`, `CODE_OF_CONDUCT.md`, and `docs/_templates/PROMPT-REPORT.md` from required docs list; retained `CONTRIBUTING.md`)

## Comment & Finding-ID Cleanup (Zero Behavior Changes)

- `internal/handler/phase11_security_test.go` — replaced `SEC-P11-*` / `BUG-P11-*` comment tags with plain descriptive security comments.
- `internal/server/phase11_e2e_test.go` — replaced `SEC-P11-*` prefixes in comments and `t.Fatalf` messages with plain descriptive wording.
- `internal/cms/backup_manager_test.go` — removed `Phase 11` from the scrubbing-contract test comment.
- `internal/modules/core/migrations/0006_phase11_security.sql` — changed header comment from `Phase 11 security schema:` to `Security schema:` without renaming the migration file.
- `web/static/css/app.css` — removed `Phase 11: ` from the section comment.

## Preserved Files & Identifiers

- `docs/_templates/MODULE.md` (referenced by `CONTRIBUTING.md` and `scripts/check-docs.sh`)
- `docs/reports/PHASE9_FINAL_REPORT.md`
- `docs/reports/PHASE11_FINAL_REPORT.md`
- `docs/reports/PHASE11_1_FINAL_REPORT.md`
- `docs/reports/PHASE11_2_FINAL_REPORT.md`
- `micro-swarm` particle preset identifier
- Temporary browser harness `cmd/_qual_tmp/` was deleted immediately after Chromium verification (not present in repository).

## `.gitignore` Additions

Added ignore entries for AI tooling directories and temporary test/profiling/backup artifacts:

- `.cursor/`, `.claude/`, `.gemini/`, `.agent/`, `.agents/`, `.swarm/`, `.antigravity/`
- `coverage/`, `*.prof`, `*.temp`, `*.old`, `*.rej`
- `test-results/`, `playwright-report/`, `test-output/`, `backups/`

## Debris & Dependency Hygiene

- Confirmed zero temporary swarm or AI-agent dotfiles/directories remain in the repository root.
- Ran `go mod tidy`: promoted 6 direct dependencies that were previously listed as `// indirect` (`github.com/coreos/go-oidc/v3`, `github.com/go-sql-driver/mysql`, `github.com/jackc/pgx/v5`, `github.com/pquerna/otp`, `github.com/skip2/go-qrcode`, `golang.org/x/oauth2`) and added 5 corresponding transitive `go.sum` entries (`github.com/davecgh/go-spew v1.1.1`, `github.com/klauspost/compress v1.19.2`, `github.com/pmezard/go-difflib v1.0.0`, `github.com/stretchr/testify v1.11.1`, `gopkg.in/yaml.v3 v3.0.1`).
