[English](README.md) | [Русский](docs/ru/README.md) | [Français](docs/fr/README.md) | [Español](docs/es/README.md) | [Deutsch](docs/de/README.md) | [Українська](docs/uk/README.md) | [日本語](docs/ja/README.md)

# SimpleCMS

[![CI](https://github.com/XC01Q/SimpleCMS/actions/workflows/ci.yml/badge.svg)](https://github.com/XC01Q/SimpleCMS/actions/workflows/ci.yml)
[![Release](https://img.shields.io/badge/Release-v1.0.0-2ec27e.svg)](CHANGELOG.md)
[![Go](https://img.shields.io/badge/Go-1.26-00ADD8.svg)](go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

A single-binary, zero-bloat Go CMS (`net/http`, pure-Go SQLite WAL, `html/template` + HTMX) featuring a Cyber-GNOME terminal HUD, 5 switchable themes, lazy-loaded WebGL2 mathematical background engine (14 procedural scenes, Canvas 2D/static fallbacks, and app-event FX), 7-language UI (`en`, `ru`, `fr`, `es`, `de`, `uk`, `ja`), built-in SEO toolkit, privacy-first analytics, and hardened Cloudflare Tunnel / Proxy integration.

<!-- Screenshot placeholder: Cyber-GNOME Desktop & Blueprint Themes (docs/screenshots/hero-themes.png) -->
<!-- Screenshot placeholder: Admin SysConsole, SEO Audit & Cloudflare Wizard (docs/screenshots/admin-console.png) -->

## Quick Start (3 Commands)

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
make quickstart
# Or run without building locally using the prebuilt GHCR image:
docker compose -f docker-compose.quickstart.yml up -d
```

Open `http://127.0.0.1:8080/setup`, complete the first-run wizard (the `/setup` route permanently locks itself to `404` afterward), and publish your first Datalog. Full 5-minute walkthrough: [Quick Start Guide](docs/en/QUICKSTART.md).

## Deployment Modes

| Mode | Compose Profile / Target | Open Host Ports | Origin IP Hidden | Guide |
| :--- | :--- | :--- | :--- | :--- |
| **Local Demo (60s)** | `make quickstart` / `docker-compose.quickstart.yml` | `127.0.0.1:8080` | Local only | [Quick Start](docs/en/QUICKSTART.md#path-1-try-locally-in-60-seconds) |
| **Cloudflare Tunnel (Recommended)** | `docker compose --profile tunnel` | **None (0)** | Yes (outbound only) | [Cloudflare Guide](docs/en/CLOUDFLARE.md#3-option-1-cloudflare-tunnel) |
| **Cloudflare Proxy + Origin Lock** | `docker compose --profile caddy` (`Caddyfile.cloudflare`) | `80`, `443` | Yes (with firewall + `X-Origin-Auth`) | [Cloudflare Guide](docs/en/CLOUDFLARE.md#4-option-2-cloudflare-proxy-with-origin-lock) |
| **Direct Caddy (Auto-HTTPS)** | `docker compose --profile caddy` (`Caddyfile`) | `80`, `443` | No | [Quick Start](docs/en/QUICKSTART.md#path-4-direct-caddy-without-cloudflare) |

## Documentation (`docs/en/`)

- [Overview & Architecture](docs/en/README.md) — features, stack, UI controls, backup & telemetry summary
- [Module System & Presets](docs/en/MODULES.md) — modular architecture, presets (`minimal`/`blog`/`community`/`full`), EventBus, and developer guide
- [Background Engine & Math Scenes](docs/en/BACKGROUNDS.md) — lazy-loaded WebGL2 core, 14 procedural scenes, event FX, HUD/PNG export, and custom scene guide
- [Typed EventBus Reference](docs/en/EVENTS.md) — domain event catalog, payloads, publishers, and subscribers
- [Security & Session Model](docs/en/SECURITY.md) — dual session cookies, RBAC `Can(...)`, Vault encryption, rate limits, and external SMTP OPSEC
- [Accounts & Moderation Guide](docs/en/ACCOUNTS.md) — roles, becoming an author, queue review, complaints, and rollbacks
- [5-Minute Quick Start](docs/en/QUICKSTART.md) — choose-your-path setup, `/setup` walkthrough, verification & next steps
- [Cloudflare Integration](docs/en/CLOUDFLARE.md) — Tunnel, Proxy, Origin Lock, API auto-setup, Turnstile, WAF, cache purge
- [Hide Origin IP & OPSEC](docs/en/HIDE-ORIGIN-IP.md) — threat model, `DOCKER-USER` firewall rules, leak checks, anonymity & limits
- [SEO & Multilingual Guide](docs/en/SEO.md) — JSON-LD, OpenGraph/OG image generator, `hreflang`, sitemap, IndexNow, redirects, 404 monitor
- [Configuration & Env Reference](docs/en/CONFIGURATION.md) — every environment variable (`SIMPLECMS_*`, Compose, Turnstile) and CLI flags
- [Troubleshooting](docs/en/TROUBLESHOOTING.md) — CSRF/setup issues, Docker permissions, TLS/5xx errors, SSE, and local checks
- [OpenAPI Spec](api/openapi.yaml) | [i18n Glossary & Contributing](docs/i18n/README.md)

Local contributor checks: run `make scripts-check` (shell syntax, `shellcheck`, i18n keys, doc link/anchor/parity checks) and `make ci` before pushing.

## License & Project Policies

[MIT License](LICENSE) · [Changelog](CHANGELOG.md) · [Security Policy](SECURITY.md) · [Contributing](CONTRIBUTING.md)
