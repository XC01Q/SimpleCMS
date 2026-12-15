[English](../../en/modules/comments.md) | [Русский](../../ru/modules/comments.md) | [Français](../../fr/modules/comments.md) | [Español](../../es/modules/comments.md) | [Deutsch](../../de/modules/comments.md) | [Українська](../../uk/modules/comments.md) | [日本語](../../ja/modules/comments.md)

# `comments` — Comentarios anidados y antispam (`comments`)

Proporciona hilos de comentarios anidados para entradas y proyectos con sanitización estricta de Markdown, premoderación, ventana de edición, SSE en vivo, antispam y reportes.

## 1. Qué hace

- Muestra hilos anidados (`comments_max_depth`, por defecto 3) con paginación HTMX, ordenación y actualizaciones `/comments/sse` en vivo.
- Sanitiza Markdown inline con Goldmark + Bluemonday (sin imágenes ni HTML puro) y aplica `rel="nofollow ugc noopener"`.
- Emite `comment.created` hacia `notifications` y envía reportes a `moderation` o `comment_reports`.

## 2. Para quién está pensado

- Blogs comunitarios y sitios técnicos que requieren debates protegidos contra spam.

## 3. Activación y desactivación

- Incluido en `community` y `full`; requiere `core`, `rbac` y `accounts` (`moderation`, `notifications` y `constructs` son opcionales).

```bash
go test -cover ./internal/comments/...
```

## 4. Configuración

| Key | Values | Default | Notes |
| :--- | :--- | :--- | :--- |
| `comments_policy` | `all_registered` / `verified_only` / `disabled` | `all_registered` | Global policy |
| `comments_max_depth` | `1..6` | `3` | Reply nesting depth |
| `comments_edit_window_min` | `0..1440` | `15` | Author edit timeout (min) |
| `comments_max_length` | `50..10000` | `2000` | Max comment characters |
| `comments_premod_first_n` | `0..50` | `1` | Premoderate first N user comments |
| `comments_autohide_reports` | `0..100` | `3` | Auto-hide threshold |
| `comments_min_account_age_links_hours` | `0..720` | `24` | Min account age for links |
| `comments_guest_enabled` | `true` / `false` | `false` | Guest commenting (+Turnstile + pending) |
| `comments_max_links` | `0..20` | `2` | Links limit per comment |
| `comments_stop_words` | Comma-separated | `""` | Blocked substrings |

## 5. Variables de entorno

| Variable | Default | Required | Notes |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_PRESET` | `blog` | No | `community` or `full` activates `comments` |

## 6. Permisos

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `comment.moderate` | `admin`, `moderator` | Access `/_sysadmin/comments`, approve/hide/delete comments, resolve local reports |

## 7. Rutas

| Method | Path | Protection | Disabled |
| :--- | :--- | :--- | :--- |
| `GET` | `/comments`, `/comments/sse` | Public (`target_type`, `target_id`) | `404 Not Found` |
| `POST` | `/comments` | Rate limiter + CSRF + Auth or Guest Turnstile | `404 Not Found` |
| `POST` | `/comments/{id}/edit`, `delete`, `report` | Auth + CSRF + IDOR ownership check | `404 Not Found` |
| `GET/POST` | `/_sysadmin/comments*` | Admin Auth + CSRF + `comment.moderate` / `core.settings` | `404 Not Found` |
| `GET` | `/_sysadmin/comments/export.json` | Admin Auth + `analytics.read` | `404 Not Found` |

## 8. Privacidad e IP

- No se almacenan IPs reales; los límites de frecuencia usan hashes con sal.
- Las páginas públicas mantienen una URL canónica limpia sin esquema `Comment` en JSON-LD.

## 9. Escenarios comunes

- Un lector comenta -> queda en `pending` si `comments_premod_first_n > 0` -> se aprueba en `/_sysadmin/comments`.

## 10. Solución de problemas

- **Fallan comentarios de invitados:** verifica `comments_guest_enabled = true` y las claves Turnstile.
- **404 al editar:** expiró `comments_edit_window_min` o el usuario no es propietario.

## 11. Ciclo de vida de los datos al desactivar

- Desactivar `comments` devuelve `404` manteniendo intactas las tablas en SQLite.

## 12. Módulos relacionados

- [`accounts`](accounts.md) | [`rbac`](rbac.md) | [`moderation`](moderation.md) | [`notifications`](notifications.md)
- [`ACCOUNTS.md`](../ACCOUNTS.md) | [`EVENTS.md`](../EVENTS.md)
