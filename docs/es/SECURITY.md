[English](../en/SECURITY.md) | [Русский](../ru/SECURITY.md) | [Français](../fr/SECURITY.md) | [Español](../es/SECURITY.md) | [Deutsch](../de/SECURITY.md) | [Українська](../uk/SECURITY.md) | [日本語](../ja/SECURITY.md)

# Modelo de seguridad, sesiones, RBAC y privacidad

SimpleCMS aísla las sesiones públicas de la consola administrativa, aplica permisos RBAC unificados y protege la IP de origen.

## 1. Aislamiento dual de sesiones y ruta oculta de administración

- **Sesión admin (`simplecms_session`):** `HttpOnly`, `SameSite=Strict`, exclusiva para `<ADMIN_PATH>`.
- **Sesión de usuario (`simplecms_user_session`):** `HttpOnly`, `SameSite=Lax`, firmada con clave independiente; nunca da acceso a `<ADMIN_PATH>`.
- **Cero filtración:** `/login`, `/register` y `/me` jamás revelan `SIMPLECMS_ADMIN_PATH`.

## 2. Control RBAC y prevención de auto-bloqueo

- Toda autorización pasa por `rbac.Service.Can(...)` y `{{if can ...}}` (verificado por prueba AST).
- Se bloquea cualquier acción que deje sin titulares activos de `role.manage`.

## 3. Contraseñas, límites de tasa, bóveda y códigos de recuperación

- Contraseñas Argon2id (>= 10 caracteres + filtro de contraseñas comunes).
- Límite dual por hash diario de IP y por cuenta con espera progresiva + Turnstile.
- Correos opcionales cifrados con AES-256-GCM y códigos de recuperación de un solo uso.

## 4. SMTP externo OPSEC y portabilidad GDPR

- Relé SMTP externo obligatorio (se rechazan servidores locales para ocultar la IP).
- `/me/export` exporta en JSON sin secretos y `/me/delete` ejecuta borrado en cascada.

```bash
go test -v ./internal/rbac ./internal/accounts
go test -v ./internal/server -run TestAccountsRBACFullLifecycleE2E
```
