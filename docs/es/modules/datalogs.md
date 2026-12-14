[English](../../en/modules/datalogs.md) | [Русский](../../ru/modules/datalogs.md) | [Français](../../fr/modules/datalogs.md) | [Español](../../es/modules/datalogs.md) | [Deutsch](../../de/modules/datalogs.md) | [Українська](../../uk/modules/datalogs.md) | [日本語](../../ja/modules/datalogs.md)

# `datalogs` — Publicaciones Datalogs

Gestiona artículos (borrador, publicado, programado), renderizado Markdown + Chroma, limpieza HTML `bluemonday`, revisiones y eventos EventBus.

## 1. Qué hace el módulo

- Gestiona artículos (borrador, publicado, programado), renderizado Markdown + Chroma, limpieza HTML `bluemonday`, revisiones y eventos EventBus.
- Implementa el contrato `module.Module` en `internal/modules/datalogs` sin importar otros módulos.

## 2. Para quién está pensado

- Administradores y autores que configuran la plataforma mediante perfiles o `/_sysadmin/modules`.

## 3. Activación y desactivación

- Se activa o desactiva desde `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` o `SIMPLECMS_MODULES` (`core` permanece siempre activo).

```bash
curl -fsS http://127.0.0.1:8080/datalogs
```

## 4. Configuración

| Clave | Valores | Defecto | Descripción |
| :--- | :--- | :--- | :--- |
| `feature_datalogs` | `true` / `false` | `true` | Enables or disables public/admin blog routes |

## 5. Variables de entorno

| Variable | Defecto | Requerida | Descripción |
| :--- | :--- | :--- | :--- |
| — | — | — | None (uses `SIMPLECMS_PRESET` / `SIMPLECMS_MODULES`) |

## 6. Permisos

| Permiso | Roles | Alcance |
| :--- | :--- | :--- |
| `datalogs.read` | Admin, Editor | View posts and drafts |
| `datalogs.write` | Admin, Editor | Create, edit, publish, and delete posts |

## 7. Rutas

| Método | Ruta | Acceso | Si está desactivado |
| :--- | :--- | :--- | :--- |
| `GET` | `/datalogs` | Public | Plain `404 Not Found` |
| `GET` | `/datalogs/{slug}` | Public | Plain `404 Not Found` |
| `GET` | `/_sysadmin/posts` | Admin + Auth | Plain `404 Not Found` |
| `POST` | `/_sysadmin/posts/save` | Admin + Auth + CSRF | Plain `404 Not Found` |
| `POST` | `/_sysadmin/posts/{id}/delete` | Admin + Auth + CSRF | Plain `404 Not Found` |

## 8. Privacidad e IP

- Cero cookies en tráfico público.
- No almacena direcciones IP reales.
- Peticiones salientes con timeouts estrictos, sin redirecciones y `User-Agent` neutro.

## 9. Escenarios comunes

1. Selecciona un perfil (`minimal`, `blog`, `community`, `full`) en `/_sysadmin/modules`.
2. Verifica que al desactivar se devuelva `404 Not Found` uniforme.

## 10. Solución de problemas

- **La ruta devuelve `404 Not Found`:** comprueba que `datalogs` esté habilitado en `/_sysadmin/modules`.

## 11. Ciclo de vida de los datos al desactivar o eliminar

Desactivar `datalogs` detiene sus trabajos y rutas preservando íntegras todas las tablas de SQLite y configuraciones.

## 12. Módulos relacionados

Módulos relacionados:

- [`seo`](seo.md)
- [`i18n`](i18n.md)
- [`cloudflare`](cloudflare.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
