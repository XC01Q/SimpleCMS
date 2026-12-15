[English](../../en/modules/background.md) | [Русский](../../ru/modules/background.md) | [Français](../../fr/modules/background.md) | [Español](../../es/modules/background.md) | [Deutsch](../../de/modules/background.md) | [Українська](../../uk/modules/background.md) | [日本語](../../ja/modules/background.md)

# `background` — WebGL2 Mathematical Background Engine

Serves the lazy-loaded WebGL2 mathematical background engine (`web/static/js/background.js` loader + `web/static/js/bg/core.js` + 14 scenes), Canvas 2D fallback, CSS static backdrop, HUD configurator, PNG export, application event FX (`effects.js`), and authenticated `/me/background` preference storage (`v2.0.0`).

## 1. What It Does

- Serves `web/static/js/background.js` (`<= 4 KB`) plus modular WebGL2 assets under `web/static/js/bg/` (`core.js <= 10 KB`, `scenes/*.js <= 6 KB`, `scenes.json`, `input.js`, `math.js`, `post.js`, `panel.js`) only when `scene` or `rotate` mode is active.
- Renders 14 procedural scenes (`calabi-yau`, `clifford-attractor`, `lorenz`, `flow-field`, `torus-knot`, `superformula`, `lissajous-ribbons`, `domain-coloring`, `mandelbrot-julia`, `wave-interference`, `rose-spirograph`, `de-jong`, `aizawa`, `pcb-growth`) synced to all 5 theme palettes with `webgl2 -> canvas2d -> static -> off` fallback and optional EventBus cues (`effects.js`).
- Provides a HUD `[BG]` popover (`panel.js`), URL hash sharing (`#bg=<scene>:<seed>[:<preset>]`), `1080p`/`1440p`/`4K` PNG export, and persistent user preferences at `POST /me/background` when `accounts` is enabled.

## 2. Who It Is For

- Site owners and visitors customizing ambient visuals in `[BG]` or `/_sysadmin/settings`, and developers writing custom WebGL2/Canvas 2D scenes.

## 3. Enabling and Disabling

- Enable or disable via `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET`, or `SIMPLECMS_MODULES`. `minimal` omits `background`; `blog` and `community` default to `static`; `full` defaults to `scene`.

```bash
curl -I http://127.0.0.1:8080/static/js/background.js
curl -s http://127.0.0.1:8080/static/js/bg/scenes.json
```

## 4. Settings

| Key | Allowed Values | Default | Description |
| :--- | :--- | :--- | :--- |
| `default_background` | `scene`, `rotate`, `static`, `off` | `static` (`scene` in `full`) | Background engine mode |
| `background_default_scene` | `calabi-yau`, `clifford-attractor`, `lorenz`, `flow-field` | `calabi-yau` | Initial mathematical scene |
| `background_allowed_scenes` | comma-separated scene IDs or `*` | `calabi-yau,clifford-attractor,lorenz,flow-field` | Scenes permitted in HUD & rotation |
| `background_rotate_interval_sec` | `10`–`3600` | `120` | Scene rotation interval in seconds (`rotate` mode) |
| `background_event_effects` | `on`, `off` | `on` | App EventBus & form-error visual cues |

## 5. Environment Variables

| Variable | Default | Required | Description |
| :--- | :--- | :--- | :--- |
| — | — | — | Controlled via database settings, CLI `bg`, HUD, and `/me/background` |

## 6. Permissions

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `background.manage` | Admin | Configure site-wide background mode, default scene, allowed list, and rotation interval |

## 7. Routes

| Method | Path | Auth / Permission | Behavior When Disabled |
| :--- | :--- | :--- | :--- |
| `GET` | `/static/js/background.js` | Public static asset | Plain `404 Not Found` |
| `GET` | `/static/js/bg/*` | Public static assets (lazy loaded in `scene`/`rotate`) | Plain `404 Not Found` |
| `GET` | `/api/sse/bg-events` | Public / authenticated (`notifications` per-user) | Plain `404 Not Found` |
| `POST` | `/me/background` | Authenticated user (`accounts` module) + CSRF | Plain `404 Not Found` |

## 8. Privacy and IP

- Zero tracking cookies on public traffic; visitor preferences stay in browser `localStorage` unless a logged-in user saves `/me/background`.
- Zero external CDNs, remote shaders, or outbound calls; `background` satisfies strict `script-src 'self'` CSP with no `eval` or inline scripts.
- Accelerometer/orientation input stays disabled unless explicitly enabled by user gesture in HUD.

## 9. Common Scenarios

1. Inspect `Network` in DevTools under `blog` (`static` mode): confirm `bg/core.js` is not downloaded until switching to `scene`.
2. Switch scene, preset, seed, bloom, or blend mode in HUD (`#bg-toggle`) or share links with `#bg=lorenz:node42:classical`.

## 10. Troubleshooting

- **`/static/js/background.js` or `/static/js/bg/*` returns `404 Not Found`:** enable `background` in `/_sysadmin/modules` or `SIMPLECMS_MODULES`.
- **Engine switches to `static` automatically:** `prefers-reduced-motion: reduce`, `navigator.connection.saveData`, `hardwareConcurrency <= 2`, or missing WebGL2/Canvas 2D triggered the automatic guardrail.

## 11. Data Lifecycle on Disable or Removal

Disabling `background` causes `/static/js/background.js`, `/static/js/bg/*`, and `/me/background` to return plain `404 Not Found` while preserving `user_bg_prefs` rows and `settings` entries safely.

## 12. Related Modules

See the complete engine & custom-scene tutorial in [`BACKGROUNDS.md`](../BACKGROUNDS.md):

- [`core`](core.md)
- [`accounts`](accounts.md)
- [`i18n`](i18n.md)
- [BACKGROUNDS.md](../BACKGROUNDS.md) | [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
