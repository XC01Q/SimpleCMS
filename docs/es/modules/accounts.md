[English](../../en/modules/accounts.md) | [Русский](../../ru/modules/accounts.md) | [Français](../../fr/modules/accounts.md) | [Español](../../es/modules/accounts.md) | [Deutsch](../../de/modules/accounts.md) | [Українська](../../uk/modules/accounts.md) | [日本語](../../ja/modules/accounts.md)

# `accounts` — Cuentas y portal personal (`accounts`)

Añade registro configurable (`closed`, `invite`, `open`), sesiones separadas (`simplecms_user_session`), portal `/me`, códigos de recuperación de un uso y exportación/eliminación JSON.

## 1. Qué hace el módulo

- Añade registro configurable (`closed`, `invite`, `open`), sesiones separadas (`simplecms_user_session`), portal `/me`, códigos de recuperación de un uso y exportación/eliminación JSON.
- Amplía `users` sin afectar al administrador original, reutiliza el tramado Floyd-Steinberg para avatares, implementa limitación dual progresiva, Turnstile y slots de plantilla (`me.dashboard`, `profile.content`).

## 2. Para quién está pensado

- Comunidades, blogs multi-autor y nodos privados con acceso por invitación.

## 3. Activación y desactivación

- Activado en `community` y `full`; depende de `core` y `rbac`.

```bash
go test -v ./internal/accounts/...
```

## 4. Configuración

| Key | Allowed Values | Default | Description |
| :--- | :--- | :--- | :--- |
| `registration_mode` | `closed`, `invite`, `open` | `closed` | Public sign-up mode |
| `smtp_enabled` | `true` / `false` | `false` | Enables outbound email via external SMTP relay |
| `smtp_host` | External hostname | `""` | External SMTP relay host (loopback/private blocked) |
| `smtp_port` | `1..65535` | `587` | External SMTP relay TCP port |
| `smtp_user` | String | `""` | External SMTP authentication username |
| `smtp_pass_enc` | Vault encrypted string | `""` | External SMTP password encrypted with `SIMPLECMS_SECRET` |
| `smtp_from` | Email address | `""` | Sender envelope `From` header |

## 5. Variables de entorno

| Variable | Default | Required | Description |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_SMTP_HOST` | `""` | No | External SMTP relay host |
| `SIMPLECMS_SMTP_PORT` | `587` | No | External SMTP relay port |
| `SIMPLECMS_SMTP_USER` | `""` | No | External SMTP username |
| `SIMPLECMS_SMTP_PASS` | `""` | No | External SMTP password |
| `SIMPLECMS_SMTP_FROM` | `""` | No | Sender address for relay delivery |

## 6. Permisos

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `user.manage` | `admin` | Manage user statuses, registration mode, invites, and SMTP relay settings |

## 7. Rutas

| Method | Path | Auth / Permission | Behavior When Disabled |
| :--- | :--- | :--- | :--- |
| `GET/POST` | `/login`, `/register`, `/recover` | Public (`noindex`, CSRF, rate-limited) | Plain `404 Not Found` |
| `GET/POST` | `/me`, `/me/*` | User session (`simplecms_user_session`) + CSRF | Plain `404 Not Found` |
| `GET` | `/u/{username}` | Public (only when `public_profile=true`) | Plain `404 Not Found` |
| `GET/POST` | `/_sysadmin/users`, `/_sysadmin/invites/*` | Admin + CSRF + `user.manage` | Plain `404 Not Found` |

## 8. Privacidad e IP

- La cookie `simplecms_user_session` (`SameSite=Lax`) nunca da acceso a `<ADMIN_PATH>`.
- La limitación usa únicamente hashes SHA-256 diarios (sin IP reales) y `last_seen_at` truncado a la hora.
- El correo opcional requiere `SIMPLECMS_SECRET` y el SMTP solo admite relés externos.

## 9. Escenarios comunes

1. Establece `registration_mode = invite` en `/setup` o `/_sysadmin/users` y genera un código.
2. Regístrate en `/register`, guarda los 8 códigos únicos y configura tu perfil en `/me`.

## 10. Solución de problemas

- **Invitación inválida:** son de un solo uso y caducan según su TTL.
- **SMTP bloqueado:** se prohíben hosts locales para evitar filtrar la IP real.

## 11. Ciclo de vida de los datos al desactivar o eliminar

Al desactivar `accounts`, todas las rutas `/login`, `/register`, `/me` y `/_sysadmin/users` responden `404` conservando los registros intactos.

## 12. Módulos relacionados

- [`rbac`](rbac.md)
- [`moderation`](moderation.md)
- [`core`](core.md)
- [SECURITY.md](../SECURITY.md) | [ACCOUNTS.md](../ACCOUNTS.md) | [CONFIGURATION.md](../CONFIGURATION.md)
