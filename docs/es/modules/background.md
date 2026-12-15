[English](../../en/modules/background.md) | [Русский](../../ru/modules/background.md) | [Français](../../fr/modules/background.md) | [Español](../../es/modules/background.md) | [Deutsch](../../de/modules/background.md) | [Українська](../../uk/modules/background.md) | [日本語](../../ja/modules/background.md)

# `background` — Motor matemático WebGL2 de fondo

Sirve el motor matemático WebGL2 con carga diferida (`web/static/js/background.js` + `web/static/js/bg/core.js` + 14 escenas), respaldo Canvas 2D, fondo estático CSS, panel HUD, exportación PNG, efectos ante eventos (`effects.js`) y guardado en `/me/background` (`v2.0.0`).

## 1. Qué hace

- Sirve `web/static/js/background.js` (`<= 4 KB`) y los módulos bajo `web/static/js/bg/` (`core.js <= 10 KB`, `scenes/*.js <= 6 KB`, `scenes.json`, `input.js`, `math.js`, `post.js`, `panel.js`) solo cuando el modo `scene` o `rotate` está activo.
- Renderiza 14 escenas procedurales (`calabi-yau`, `clifford-attractor`, `lorenz`, `flow-field`, `torus-knot`, `superformula`, `lissajous-ribbons`, `domain-coloring`, `mandelbrot-julia`, `wave-interference`, `rose-spirograph`, `de-jong`, `aizawa`, `pcb-growth`) adaptadas a los 5 temas con cadena de respaldo `webgl2 -> canvas2d -> static -> off` y efectos de eventos (`effects.js`).
- Incluye el panel HUD `[BG]` (`panel.js`), enlaces compartibles `#bg=<scene>:<seed>[:<preset>]`, exportación PNG `1080p`/`1440p`/`4K` y persistencia en `POST /me/background` cuando `accounts` está activo.

## 2. Para quién es

- Administradores y visitantes que personalizan la estética en `[BG]` o `/_sysadmin/settings`, y desarrolladores que añaden escenas WebGL2/Canvas 2D personalizadas.

## 3. Activación y desactivación

- Configurable en `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` o `SIMPLECMS_MODULES`. `minimal` omite `background`; `blog` y `community` usan `static`; `full` usa `scene`.

```bash
curl -I http://127.0.0.1:8080/static/js/background.js
curl -s http://127.0.0.1:8080/static/js/bg/scenes.json
```

## 4. Ajustes

| Clave | Valores permitidos | Predeterminado | Descripción |
| :--- | :--- | :--- | :--- |
| `default_background` | `scene`, `rotate`, `static`, `off` | `static` (`scene` en `full`) | Modo del motor de fondo |
| `background_default_scene` | `calabi-yau`, `clifford-attractor`, `lorenz`, `flow-field` | `calabi-yau` | Escena matemática inicial |
| `background_allowed_scenes` | IDs separados por coma o `*` | `calabi-yau,clifford-attractor,lorenz,flow-field` | Escenas permitidas en HUD y rotación |
| `background_rotate_interval_sec` | `10`–`3600` | `120` | Intervalo de rotación en segundos (`rotate`) |
| `background_event_effects` | `on`, `off` | `on` | Señales visuales para eventos y formularios |

## 5. Variables de entorno

| Variable | Predeterminado | Requerida | Descripción |
| :--- | :--- | :--- | :--- |
| — | — | — | Controlado por ajustes en BD, CLI `bg`, HUD y `/me/background` |

## 6. Permisos

| Permiso | Roles | Alcance |
| :--- | :--- | :--- |
| `background.manage` | Admin | Configurar modo por defecto, escena inicial, lista permitida e intervalo de rotación |

## 7. Rutas

| Método | Ruta | Auth / Permiso | Comportamiento al desactivar |
| :--- | :--- | :--- | :--- |
| `GET` | `/static/js/background.js` | Recurso estático público | `404 Not Found` uniforme |
| `GET` | `/static/js/bg/*` | Módulos estáticos (carga diferida en `scene`/`rotate`) | `404 Not Found` uniforme |
| `GET` | `/api/sse/bg-events` | Público / autenticado (`notifications` por usuario) | `404 Not Found` uniforme |
| `POST` | `/me/background` | Usuario autenticado (`accounts`) + CSRF | `404 Not Found` uniforme |

## 8. Privacidad e IP

- Cero cookies de seguimiento en tráfico público; las preferencias quedan en `localStorage` o en `/me/background` para usuarios autenticados.
- Sin CDN externos, shaders remotos ni peticiones salientes; cumple la CSP estricta `script-src 'self'` sin `eval` ni scripts inline.
- El acelerómetro móvil permanece desactivado hasta que el usuario lo activa en el HUD.

## 9. Escenarios comunes

1. Verifique en la pestaña `Network` con el preset `blog` (`static`) que `bg/core.js` no se descarga hasta activar el modo `scene`.
2. Cambie escena, preset, semilla, bloom o modo de fusión desde `[BG]` (`#bg-toggle`) o comparta `#bg=lorenz:node42:classical`.

## 10. Solución de problemas

- **`/static/js/background.js` o `/static/js/bg/*` devuelve `404 Not Found`:** active `background` en `/_sysadmin/modules` o `SIMPLECMS_MODULES`.
- **El motor vuelve solo a `static`:** `prefers-reduced-motion: reduce`, `saveData`, `hardwareConcurrency <= 2` o la falta de WebGL2/Canvas 2D activó la protección automática.

## 11. Ciclo de vida de datos al desactivar

Al desactivar `background`, `/static/js/background.js`, `/static/js/bg/*` y `/me/background` devuelven `404 Not Found` manteniendo intactas las filas de `user_bg_prefs` y `settings`.

## 12. Módulos relacionados

Consulte la guía completa del motor y el tutorial de escenas personalizadas en [`BACKGROUNDS.md`](../BACKGROUNDS.md):

- [`core`](core.md)
- [`accounts`](accounts.md)
- [`i18n`](i18n.md)
- [BACKGROUNDS.md](../BACKGROUNDS.md) | [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
