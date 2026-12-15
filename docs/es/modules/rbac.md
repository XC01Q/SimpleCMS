[English](../../en/modules/rbac.md) | [Русский](../../ru/modules/rbac.md) | [Français](../../fr/modules/rbac.md) | [Español](../../es/modules/rbac.md) | [Deutsch](../../de/modules/rbac.md) | [Українська](../../uk/modules/rbac.md) | [日本語](../../ja/modules/rbac.md)

# `rbac` — Control de acceso basado en roles (`rbac`)

Proporciona RBAC multi-rol (`reader`, `author`, `maintainer`, `moderator`, `admin`), evaluación unificada `can(ctx, user, perm, res)` y bloqueo contra auto-exclusión.

## 1. Qué hace el módulo

- Proporciona RBAC multi-rol (`reader`, `author`, `maintainer`, `moderator`, `admin`), evaluación unificada `can(ctx, user, perm, res)` y bloqueo contra auto-exclusión.
- Administra `roles`, `permissions`, `role_permissions` y `user_roles` en SQLite, migra al administrador existente y prohíbe omitir `Can(...)` comprobando nombres de rol.

## 2. Para quién está pensado

- Administradores que coordinan autores, moderadores y permisos personalizados.

## 3. Activación y desactivación

- Incluido en los perfiles `community` y `full`, o activable en `/_sysadmin/modules` y `SIMPLECMS_MODULES`. Depende de `core`.

```bash
go test -v ./internal/rbac/...
```

## 4. Configuración

| Key | Allowed Values | Default | Description |
| :--- | :--- | :--- | :--- |
| — | — | — | Configured via roles & permissions UI at `/_sysadmin/roles` |

## 5. Variables de entorno

| Variable | Default | Required | Description |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_PRESET` | `blog` | No | Set `community` or `full` to enable `rbac` by preset |

## 6. Permisos

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `role.manage` | `admin` | Create/edit/delete roles and assign or revoke user roles |

## 7. Rutas

| Method | Path | Auth / Permission | Behavior When Disabled |
| :--- | :--- | :--- | :--- |
| `GET` | `/_sysadmin/roles` | Admin + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/create` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/{name}/update` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/{name}/delete` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/assign` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/revoke` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |

## 8. Privacidad e IP

- Cero cookies ni datos IP.
- Cada cambio se registra en `audit_log` sin exponer secretos.

## 9. Escenarios comunes

1. Activa el perfil `community` y crea un rol personalizado en `/_sysadmin/roles`.
2. Asigna múltiples roles a un usuario para sumar permisos.

## 10. Solución de problemas

- **Error de auto-bloqueo:** no se permite revocar el último permiso `role.manage` activo.

## 11. Ciclo de vida de los datos al desactivar o eliminar

Al desactivar `rbac`, `/_sysadmin/roles` devuelve `404` y todas las tablas en SQLite permanecen intactas.

## 12. Módulos relacionados

- [`accounts`](accounts.md)
- [`core`](core.md)
- [SECURITY.md](../SECURITY.md) | [MODULES.md](../MODULES.md)
