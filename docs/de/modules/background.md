[English](../../en/modules/background.md) | [Русский](../../ru/modules/background.md) | [Français](../../fr/modules/background.md) | [Español](../../es/modules/background.md) | [Deutsch](../../de/modules/background.md) | [Українська](../../uk/modules/background.md) | [日本語](../../ja/modules/background.md)

# `background` — Mathematische WebGL2-Hintergrund-Engine

Stellt die per Lazy Loading geladene WebGL2-Hintergrund-Engine (`web/static/js/background.js` + `web/static/js/bg/core.js` + 14 Szenen), Canvas-2D-Fallback, statischen CSS-Hintergrund, HUD-Panel, PNG-Export, Event-Effekte (`effects.js`) und Profilspeicherung unter `/me/background` bereit (`v2.0.0`).

## 1. Funktionen

- Liefert `web/static/js/background.js` (`<= 4 KB`) sowie die Module unter `web/static/js/bg/` (`core.js <= 10 KB`, `scenes/*.js <= 6 KB`, `scenes.json`, `input.js`, `math.js`, `post.js`, `panel.js`) nur im Modus `scene` oder `rotate`.
- Rendert 14 prozedurale mathematische Szenen (`calabi-yau`, `clifford-attractor`, `lorenz`, `flow-field`, `torus-knot`, `superformula`, `lissajous-ribbons`, `domain-coloring`, `mandelbrot-julia`, `wave-interference`, `rose-spirograph`, `de-jong`, `aizawa`, `pcb-growth`), synchronisiert mit allen 5 Farbthemen, Fallback-Kette `webgl2 -> canvas2d -> static -> off` und Event-Signalen (`effects.js`).
- Bietet das HUD-Popover `[BG]` (`panel.js`), URL-Hash-Sharing (`#bg=<scene>:<seed>[:<preset>]`), `1080p`/`1440p`/`4K`-PNG-Export und Speicherung über `POST /me/background`, sofern `accounts` aktiv ist.

## 2. Zielgruppe

- Betreiber und Besucher, die den Hintergrund in `[BG]` oder `/_sysadmin/settings` anpassen, sowie Entwickler für eigene WebGL2/Canvas-2D-Szenen.

## 3. Aktivierung und Deaktivierung

- Steuerbar über `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` oder `SIMPLECMS_MODULES`. `minimal` lässt `background` weg; `blog` und `community` nutzen `static`; `full` nutzt `scene`.

```bash
curl -I http://127.0.0.1:8080/static/js/background.js
curl -s http://127.0.0.1:8080/static/js/bg/scenes.json
```

## 4. Einstellungen

| Schlüssel | Erlaubte Werte | Standard | Beschreibung |
| :--- | :--- | :--- | :--- |
| `default_background` | `scene`, `rotate`, `static`, `off` | `static` (`scene` in `full`) | Modus der Hintergrund-Engine |
| `background_default_scene` | `calabi-yau`, `clifford-attractor`, `lorenz`, `flow-field` | `calabi-yau` | Standard-Mathematikszene |
| `background_allowed_scenes` | Kommagetrennte Szenen-IDs oder `*` | `calabi-yau,clifford-attractor,lorenz,flow-field` | Im HUD & bei Rotation erlaubte Szenen |
| `background_rotate_interval_sec` | `10`–`3600` | `120` | Rotationsintervall in Sekunden (`rotate`) |
| `background_event_effects` | `on`, `off` | `on` | Visuelle Signale für App-Ereignisse & Formulare |

## 5. Umgebungsvariablen

| Variable | Standard | Erforderlich | Beschreibung |
| :--- | :--- | :--- | :--- |
| — | — | — | Steuerung über Datenbank-Einstellungen, CLI `bg`, HUD und `/me/background` |

## 6. Berechtigungen

| Berechtigung | Rollen | Umfang |
| :--- | :--- | :--- |
| `background.manage` | Admin | Standardmodus, Standardszene, erlaubte Szenen und Rotationsintervall festlegen |

## 7. Routen

| Methode | Pfad | Auth / Recht | Verhalten bei Deaktivierung |
| :--- | :--- | :--- | :--- |
| `GET` | `/static/js/background.js` | Öffentliche statische Datei | Einheitliches `404 Not Found` |
| `GET` | `/static/js/bg/*` | Statische Module (Lazy-Load in `scene`/`rotate`) | Einheitliches `404 Not Found` |
| `GET` | `/api/sse/bg-events` | Öffentlich / angemeldet (`notifications` pro Nutzer) | Einheitliches `404 Not Found` |
| `POST` | `/me/background` | Authentifizierter Nutzer (`accounts`) + CSRF | Einheitliches `404 Not Found` |

## 8. Datenschutz und IP

- Keine Tracking-Cookies im öffentlichen Traffic; Präferenzen verbleiben in `localStorage` oder bei angemeldeten Nutzern in `/me/background`.
- Keine externen CDNs, entfernten Shader oder ausgehenden Requests; strikt kompatibel mit CSP `script-src 'self'` ohne `eval` oder Inline-Skripte.
- Mobil-Beschleunigungssensor bleibt aus, bis der Nutzer ihn im HUD explizit einschaltet.

## 9. Häufige Anwendungsfälle

1. Im DevTools-Tab `Network` prüfen, dass im Preset `blog` (`static`) `bg/core.js` erst geladen wird, wenn auf `scene` gewechselt wird.
2. Szene, Preset, Seed, Bloom oder Blend-Modus über `#bg-toggle` anpassen oder per `#bg=lorenz:node42:classical` teilen.

## 10. Fehlerbehebung

- **`/static/js/background.js` oder `/static/js/bg/*` liefert `404 Not Found`:** `background` unter `/_sysadmin/modules` oder in `SIMPLECMS_MODULES` aktivieren.
- **Automatischer Wechsel auf `static`:** `prefers-reduced-motion: reduce`, `saveData`, `hardwareConcurrency <= 2` oder fehlendes WebGL2/Canvas 2D hat den Schutzmechanismus ausgelöst.

## 11. Datenlebenszyklus bei Deaktivierung

Beim Deaktivieren von `background` liefern `/static/js/background.js`, `/static/js/bg/*` und `/me/background` `404 Not Found`, während alle Einträge in `user_bg_prefs` und `settings` erhalten bleiben.

## 12. Verwandte Module

Vollständige Anleitung zur Engine und eigenen Szenen unter [`BACKGROUNDS.md`](../BACKGROUNDS.md):

- [`core`](core.md)
- [`accounts`](accounts.md)
- [`i18n`](i18n.md)
- [BACKGROUNDS.md](../BACKGROUNDS.md) | [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
