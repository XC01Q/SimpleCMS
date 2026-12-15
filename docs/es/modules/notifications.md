[English](../../en/modules/notifications.md) | [Русский](../../ru/modules/notifications.md) | [Français](../../fr/modules/notifications.md) | [Español](../../es/modules/notifications.md) | [Deutsch](../../de/modules/notifications.md) | [Українська](../../uk/modules/notifications.md) | [日本語](../../ja/modules/notifications.md)

# `notifications` — Notificaciones en la app y SMTP externo (`notifications`)

Ofrece insignia SSE en vivo, bandeja `/me/notifications`, agregación de reacciones, límite de retención y alertas por correo únicamente vía SMTP externo.

## 1. Qué hace

- Escucha `comment.created`, `reaction.added`, `post.published` y decisiones de moderación.
- Agrupa reacciones repetidas no leídas con plurales localizados (`notif.and_more`) y límite por usuario.
- Actualiza la campana del HUD mediante `/me/notifications/sse`.

## 2. Para quién está pensado

- Nodos interactivos donde autores y suscriptores reciben avisos inmediatos sin filtrar la IP.

## 3. Activación y desactivación

- Incluido en `community` y `full`; requiere `core` y `accounts`.

```bash
go test -cover ./internal/notifications/...
```

## 4. Configuración

| Key | Values | Default | Notes |
| :--- | :--- | :--- | :--- |
| `notifications_max_per_user` | `10..2000` | `200` | Max notifications retained per account |
| `notifications_email_enabled` | `true` / `false` | `false` | Allows opt-in email notifications when external SMTP is validated |

## 5. Variables de entorno

| Variable | Default | Required | Notes |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_SMTP_HOST` | `""` | No | Must be a public external SMTP relay (`localhost`/private IPs blocked) |
| `SIMPLECMS_SMTP_PORT` | `587` | No | Relay TCP port |
| `SIMPLECMS_SMTP_USER` | `""` | No | Relay username |
| `SIMPLECMS_SMTP_PASS` | `""` | No | Relay secret/password |
| `SIMPLECMS_SMTP_FROM` | `""` | No | Sender address |

## 6. Permisos

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| Authenticated session | Any active account | Manage own `/me/notifications` inbox and preferences (IDOR-isolated) |

## 7. Rutas

| Method | Path | Protection | Disabled |
| :--- | :--- | :--- | :--- |
| `GET` | `/me/notifications`, `/me/notifications/sse` | Authenticated user session (IDOR-scoped) | `404 Not Found` |
| `POST` | `/me/notifications/{id}/read`, `read-all`, `prefs` | Authenticated user session + CSRF + Rate limiter | `404 Not Found` |

## 8. Privacidad e IP

- **Sin correo directo desde el VPS:** `ValidateRelayConfig` bloquea servidores SMTP locales o privados.
- **Sin fugas de rutas internas:** las URLs privadas y `SIMPLECMS_ADMIN_PATH` se excluyen de los correos.

## 9. Escenarios comunes

- `reader` comenta en una entrada de `author` -> la campana SSE se actualiza -> `author` revisa `/me/notifications`.

## 10. Solución de problemas

- **No se envían correos:** comprueba que `SIMPLECMS_SMTP_HOST` apunte a un relé público externo y que `SIMPLECMS_SECRET` esté definido.

## 11. Ciclo de vida de los datos al desactivar

- Desactivar `notifications` oculta la campana y devuelve `404` conservando las tablas.

## 12. Módulos relacionados

- [`accounts`](accounts.md) | [`comments`](comments.md) | [`reactions`](reactions.md) | [`moderation`](moderation.md)
- [`EVENTS.md`](../EVENTS.md) | [`TROUBLESHOOTING.md`](../TROUBLESHOOTING.md)
