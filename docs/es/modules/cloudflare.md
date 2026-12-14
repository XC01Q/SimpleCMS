[English](../../en/modules/cloudflare.md) | [Русский](../../ru/modules/cloudflare.md) | [Français](../../fr/modules/cloudflare.md) | [Español](../../es/modules/cloudflare.md) | [Deutsch](../../de/modules/cloudflare.md) | [Українська](../../uk/modules/cloudflare.md) | [日本語](../../ja/modules/cloudflare.md)

# `cloudflare` — Integración con Cloudflare

Controla Cloudflare Tunnel/Proxy Origin Lock (`X-Origin-Auth`), Turnstile, asistente API Plan/Apply, auditoría de fugas IP y purga de caché.

## 1. Qué hace el módulo

- Controla Cloudflare Tunnel/Proxy Origin Lock (`X-Origin-Auth`), Turnstile, asistente API Plan/Apply, auditoría de fugas IP y purga de caché.
- Implementa el contrato `module.Module` en `internal/modules/cloudflare` sin importar otros módulos.

## 2. Para quién está pensado

- Administradores y autores que configuran la plataforma mediante perfiles o `/_sysadmin/modules`.

## 3. Activación y desactivación

- Se activa o desactiva desde `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` o `SIMPLECMS_MODULES` (`core` permanece siempre activo).

```bash
./simplecms turnstile disable
```

## 4. Configuración

| Clave | Valores | Defecto | Descripción |
| :--- | :--- | :--- | :--- |
| `cf_mode` | `off`, `proxy`, `tunnel` | `off` | Active Cloudflare edge mode |
| `cf_origin_lock` | `true` / `false` | `false` | Enforces proxy/tunnel origin protection |
| `cf_turnstile_mode` | `off`, `login`, `login+cli+setup` | `off` | Turnstile CAPTCHA scope |

## 5. Variables de entorno

| Variable | Defecto | Requerida | Descripción |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_CF_MODE` | `off` | No | Overrides `cf_mode` (`off`/`proxy`/`tunnel`) |
| `SIMPLECMS_ORIGIN_AUTH_TOKEN` | `""` | No | Shared `X-Origin-Auth` header token in proxy mode |
| `SIMPLECMS_TURNSTILE_SITEKEY` | `""` | No | Turnstile sitekey override |
| `SIMPLECMS_TURNSTILE_SECRET` | `""` | No | Turnstile secret override |

## 6. Permisos

| Permiso | Roles | Alcance |
| :--- | :--- | :--- |
| `cloudflare.read` | Admin | View IP leak checklist, Turnstile, and token status |
| `cloudflare.manage` | Admin | Run Cloudflare API Plan/Apply and store encrypted tokens |

## 7. Rutas

| Método | Ruta | Acceso | Si está desactivado |
| :--- | :--- | :--- | :--- |
| `GET` | `/_sysadmin/cloudflare` | Admin + Auth | Plain `404 Not Found` |
| `POST` | `/_sysadmin/cloudflare/plan` | Admin + Auth + CSRF + Password | Plain `404 Not Found` |
| `POST` | `/_sysadmin/cloudflare/apply` | Admin + Auth + CSRF + Password | Plain `404 Not Found` |

## 8. Privacidad e IP

- Cero cookies en tráfico público.
- No almacena direcciones IP reales.
- Peticiones salientes con timeouts estrictos, sin redirecciones y `User-Agent` neutro.

## 9. Escenarios comunes

1. Selecciona un perfil (`minimal`, `blog`, `community`, `full`) en `/_sysadmin/modules`.
2. Verifica que al desactivar se devuelva `404 Not Found` uniforme.

## 10. Solución de problemas

- **La ruta devuelve `404 Not Found`:** comprueba que `cloudflare` esté habilitado en `/_sysadmin/modules`.

## 11. Ciclo de vida de los datos al desactivar o eliminar

Desactivar `cloudflare` detiene sus trabajos y rutas preservando íntegras todas las tablas de SQLite y configuraciones.

## 12. Módulos relacionados

Módulos relacionados:

- [`core`](core.md)
- [`seo`](seo.md)
- [`analytics`](analytics.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
