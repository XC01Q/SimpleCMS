[English](../../en/modules/reactions.md) | [Русский](../../ru/modules/reactions.md) | [Français](../../fr/modules/reactions.md) | [Español](../../es/modules/reactions.md) | [Deutsch](../../de/modules/reactions.md) | [Українська](../../uk/modules/reactions.md) | [日本語](../../ja/modules/reactions.md)

# `reactions` — Reacciones, marcadores y suscripciones (`reactions`)

Proporciona reacciones atómicas, marcadores guardados en `/me` y suscripciones a autores o entradas.

## 1. Qué hace

- Garantiza una reacción por usuario y objeto mediante transacciones atómicas en SQLite.
- Permite guardar marcadores en `/me` y suscribirse a autores.
- Muestra contadores de solo lectura a visitantes anónimos sin cookies.

## 2. Para quién está pensado

- Sitios que buscan reacciones ligeras, marcadores y suscripciones.

## 3. Activación y desactivación

- Incluido en `community` y `full`; requiere `core` y `accounts`.

```bash
go test -cover ./internal/reactions/...
```

## 4. Configuración

| Key | Values | Default | Notes |
| :--- | :--- | :--- | :--- |
| `reactions_allowed_kinds` | CSV of kinds | `like,heart,fire,rocket,eyes` | Enabled reaction pills |
| `reactions_enable_dislike` | `true` / `false` | `false` | Adds optional `dislike` button |

## 5. Variables de entorno

| Variable | Default | Required | Notes |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_PRESET` | `blog` | No | `community` or `full` activates `reactions` |

## 6. Permisos

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `core.admin` | `admin` | Access `/_sysadmin/reactions` and configure allowed reaction types |
| `analytics.read` | `admin` | Export `/_sysadmin/reactions/export.json` |

## 7. Rutas

| Method | Path | Protection | Disabled |
| :--- | :--- | :--- | :--- |
| `POST` | `/reactions/toggle`, `/bookmarks/toggle`, `/subscriptions/toggle` | User Auth + CSRF + Rate limiter | `404 Not Found` |
| `GET/POST` | `/_sysadmin/reactions*` | Admin Auth + CSRF | `404 Not Found` |

## 8. Privacidad e IP

- Solo registra `user_id` de usuarios autenticados sin IP; las animaciones respetan `prefers-reduced-motion: reduce`.

## 9. Escenarios comunes

- Un lector pulsa una reacción con HTMX -> `ToggleReaction` actualiza el contador atómicamente y emite `reaction.added`.

## 10. Solución de problemas

- **Los usuarios anónimos no pueden votar:** se requiere sesión en `/login` (`401`).

## 11. Ciclo de vida de los datos al desactivar

- Desactivar `reactions` devuelve `404` preservando tablas y marcadores.

## 12. Módulos relacionados

- [`accounts`](accounts.md) | [`comments`](comments.md) | [`notifications`](notifications.md)
