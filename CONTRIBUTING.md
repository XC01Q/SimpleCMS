# Contributing to SimpleCMS

Thank you for contributing to **SimpleCMS**. Please review [AGENTS.md](AGENTS.md) and our [Code of Conduct](CODE_OF_CONDUCT.md) before opening a pull request so code, security controls, i18n keys, and 7-language documentation stay aligned.

## Local Development Setup

- Install Go `1.26.12+` (matching [go.mod](go.mod)) and Git/Bash tools.
- Verify scripts, 7-language locales, and documentation links before pushing:

```bash
make scripts-check
make ci
```

## How to Add a New Go Module

1. Review the reference example in [examples/hello-module/module.go](examples/hello-module/module.go) and the architecture contract in [Module System and Presets](docs/en/MODULES.md).
2. Create `internal/modules/<id>/module.go` implementing `module.Module` (or embedding `module.BaseModule`). Never import internal packages of sibling modules directly; communicate via `internal/domain` interfaces and the typed `EventBus`.
3. Put module migrations under `internal/modules/<id>/migrations/` (`0001_<id>.sql`) and verify disabled routes return uniform `404 Not Found` while preserving tables.
4. Register the module in `internal/server/modules.go`, presets in `internal/module/presets.go`, and ship documentation across all 7 languages under `docs/<lang>/modules/<id>.md` using [the module doc template](docs/_templates/MODULE.md).

## How to Add a WebGL2 Background Scene

1. Implement a vanilla ES module (`<= 6144` bytes, zero `eval` or canvas text) under `web/static/js/bg/scenes/<id>.js` exporting `{ id, name, params, init, resize, update, render, render2D, dispose }` — step-by-step instructions and starter code are in [Background Engine & Scenes](docs/en/BACKGROUNDS.md).
2. Register the scene with 3 presets in `web/static/js/bg/scenes.json`, `internal/handler/background_handler.go`, `internal/modules/background/module.go`, `web/static/js/bg/math.js`, and `web/templates/layout.html`.
3. Add `bg.scene.<id>` and `bg.preset.*` keys to all 7 `web/locales/<lang>.json` files and `internal/i18n/i18n.go`, then document the scene in all 7 `docs/<lang>/BACKGROUNDS.md` files.

## How to Contribute Translations

- Follow [docs/i18n/README.md](docs/i18n/README.md) and keep canonical technical terms consistent with [docs/i18n/GLOSSARY.md](docs/i18n/GLOSSARY.md).
- Native-speaker reviews of all non-English translations (`ru`, `fr`, `es`, `de`, `uk`, `ja`) are especially appreciated.

## Commit & Pull Request Checklist

- Use Conventional Commits (`feat(...)`, `fix(...)`, `docs(...)`, `refactor(...)`, `test(...)`, `ci(...)`).
- Never commit personal IPs, domains, e-mail addresses, or API secrets (`example.com` and `203.0.113.10` only).
- Ensure `make scripts-check`, `go vet ./...`, `go test ./...`, `golangci-lint run ./...`, `gosec ./...`, and `govulncheck ./...` pass cleanly.
