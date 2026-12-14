[English](../../en/modules/core.md) | [Русский](../../ru/modules/core.md) | [Français](../../fr/modules/core.md) | [Español](../../es/modules/core.md) | [Deutsch](../../de/modules/core.md) | [Українська](../../uk/modules/core.md) | [日本語](../../ja/modules/core.md)

# `core` — Núcleo del nodo

Proporciona el arranque HTTP, asistente `/setup`, autenticación Argon2id, medios, copias `.zip`/`.md`, CLI `/api/cli`, telemetría SSE y `/_sysadmin/modules`.

## 1. Qué hace el módulo

- Proporciona el arranque HTTP, asistente `/setup`, autenticación Argon2id, medios, copias `.zip`/`.md`, CLI `/api/cli`, telemetría SSE y `/_sysadmin/modules`.
- Implementa el contrato `module.Module` en `internal/modules/core` sin importar otros módulos.

## 2. Para quién está pensado

- Administradores y autores que configuran la plataforma mediante perfiles o `/_sysadmin/modules`.

## 3. Activación y desactivación

- Se activa o desactiva desde `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` o `SIMPLECMS_MODULES` (`core` permanece siempre activo).

```bash
curl -fsS http://127.0.0.1:8080/api/health
```

## 4. Configuración

| Clave | Valores | Defecto | Descripción |
| :--- | :--- | :--- | :--- |
| `site_name` | String | `SimpleCMS` | Site title |
| `site_domain` | String | `""` | Primary domain |
| `default_theme` | `gnome-dark`, `blueprint-cyan`, `gits-phosphor`, `dedsec-crimson`, `night-city` | `gnome-dark` | Default UI theme |
| `default_animations` | `on`, `off` | `on` | UI transition toggle |

## 5. Variables de entorno

| Variable | Defecto | Requerida | Descripción |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_ADDR` | `:8080` | No | HTTP listen address |
| `SIMPLECMS_ADMIN_PATH` | `/_sysadmin` | No | Customizable admin prefix |
| `SIMPLECMS_DB` | `./data/simplecms.db` | No | SQLite database path |
| `SIMPLECMS_SECRET` | `""` | No | Secret for signing & encryption |

## 6. Permisos

| Permiso | Roles | Alcance |
| :--- | :--- | :--- |
| `core.admin` | Admin | Access admin console and module manager |
| `core.settings` | Admin | Update core settings and apply presets |
| `core.media` | Admin | Upload and delete media assets |
| `core.backup` | Admin | Export `.zip` SQLite backups and `.md` archives |

## 7. Rutas

| Método | Ruta | Acceso | Si está desactivado |
| :--- | :--- | :--- | :--- |
| `GET` | `/` | Public | Always enabled (`core`) |
| `GET/POST` | `/setup` | Pre-install only | `404 Not Found` once installed |
| `POST` | `/api/cli` | Rate-limited public CLI | Always enabled (`core`) |
| `GET` | `/_sysadmin/modules` | Admin + Auth | Always enabled (`core`) |
| `GET` | `/_sysadmin/backup.zip` | Admin + Auth | Always enabled (`core`) |

## 8. Privacidad e IP

- Cero cookies en tráfico público.
- No almacena direcciones IP reales.
- Peticiones salientes con timeouts estrictos, sin redirecciones y `User-Agent` neutro.

## 9. Escenarios comunes

1. Selecciona un perfil (`minimal`, `blog`, `community`, `full`) en `/_sysadmin/modules`.
2. Verifica que al desactivar se devuelva `404 Not Found` uniforme.

## 10. Solución de problemas

- **La ruta devuelve `404 Not Found`:** comprueba que `core` esté habilitado en `/_sysadmin/modules`.

## 11. Ciclo de vida de los datos al desactivar o eliminar

Desactivar `core` detiene sus trabajos y rutas preservando íntegras todas las tablas de SQLite y configuraciones.

## 12. Módulos relacionados

Módulos relacionados:

- [`datalogs`](datalogs.md)
- [`background`](background.md)
- [`cloudflare`](cloudflare.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
