[English](../../en/modules/moderation.md) | [Русский](../../ru/modules/moderation.md) | [Français](../../fr/modules/moderation.md) | [Español](../../es/modules/moderation.md) | [Deutsch](../../de/modules/moderation.md) | [Українська](../../uk/modules/moderation.md) | [日本語](../../ja/modules/moderation.md)

# `moderation` — Moderación de contenido y cola (`moderation`)

Implementa el ciclo previo a publicación (`draft -> pending -> changes_requested | rejected | published`), portal de autor en `/me`, comprobaciones automáticas, reportes y acciones reversibles.

## 1. Qué hace

- Extiende `posts` y `constructs` sin destruir datos previos (`moderation_status`, `publish_status`, `moderator_verified`, `author_id`).
- Ofrece editores `/me/posts/*` y `/me/projects/*` con vista previa HTMX en vivo sin permitir publicación directa sin `*.publish_direct`.
- Guarda ediciones de publicaciones activas en `moderation_submissions` sin alterar la versión pública hasta su aprobación.

## 2. Para quién es

- Comunidades y sitios multi-autor con roles `author`, `moderator` y `admin`.

## 3. Activación y desactivación

- Habilitado en `community` y `full`; depende de `core`, `rbac`, `accounts` y `datalogs`.

```bash
go test -cover ./internal/moderation/...
```

## 4. Configuración

| Clave | Valores | Defecto | Descripción |
| :--- | :--- | :--- | :--- |
| `mod_auto_trust_enabled` | `true` / `false` | `false` | Promoción automática a `maintainer` tras umbral |
| `mod_auto_trust_threshold` | `1..1000` | `5` | Número de publicaciones aprobadas |
| `mod_max_links` | `0..500` | `10` | Límite de enlaces antes de alerta |
| `mod_stop_words` | Lista CSV | `""` | Palabras prohibidas en pre-revisión |
| `mod_show_verified_badge` | `true` / `false` | `true` | Muestra insignia verificada en páginas públicas |
| `mod_max_image_kb` | `64..10240` | `5120` | Tamaño máximo de imagen referenciada (KB) |

## 5. Variables de entorno

| Variable | Defecto | Obligatoria | Descripción |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_PRESET` | `blog` | No | Usar `community` o `full` para activar |

## 6. Permisos

| Permiso | Roles | Alcance |
| :--- | :--- | :--- |
| `moderation.review` | `moderator`, `admin` | Revisar cola `/_sysadmin/moderation` y reportes |

## 7. Rutas

| Método | Ruta | Auth / Permiso | Al desactivar |
| :--- | :--- | :--- | :--- |
| `GET/POST` | `/me/posts/*`, `/me/projects/*` | Sesión de usuario (`*.submit` + IDOR) | `404 Not Found` |
| `POST` | `/reports` | Usuario autenticado + CSRF | `404 Not Found` |
| `GET/POST` | `/_sysadmin/moderation*` | Sesión admin (`moderation.review`) | `404 Not Found` |
| `POST` | `/_sysadmin/moderation/settings` | Sesión admin (`core.settings`) | `404 Not Found` |

## 8. Privacidad e IP

- Sin almacenamiento de IP sin cifrar; vistas previas llevan `X-Robots-Tag: noindex, nofollow`.
- Los healthchecks omiten proyectos aún no publicados.

## 9. Escenarios comunes

1. Un autor crea un borrador en `/me/posts/new` y lo envía a revisión.
2. El moderador revisa alertas y diff en `/_sysadmin/moderation` y aprueba o solicita cambios.
3. Los reportes en `/reports` admiten acciones reversibles con restauración instantánea.

## 10. Solución de problemas

- **Falta «Mis proyectos» en `/me`:** activa el módulo `constructs`.
- **403 al publicar directo:** envía a moderación o habilita `mod_auto_trust_enabled`.

## 11. Ciclo de vida de datos al desactivar

Al desactivar `moderation`, las tablas permanecen intactas y todas las rutas responden `404 Not Found`.

## 12. Módulos relacionados

- [`accounts`](accounts.md) | [`rbac`](rbac.md) | [`datalogs`](datalogs.md) | [`constructs`](constructs.md)
- [ACCOUNTS.md](../ACCOUNTS.md) | [EVENTS.md](../EVENTS.md)
