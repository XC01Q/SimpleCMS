[English](../../en/modules/seo.md) | [Русский](../../ru/modules/seo.md) | [Français](../../fr/modules/seo.md) | [Español](../../es/modules/seo.md) | [Deutsch](../../de/modules/seo.md) | [Українська](../../uk/modules/seo.md) | [日本語](../../ja/modules/seo.md)

# `seo` — Herramientas SEO

Genera etiquetas OpenGraph/Twitter, JSON-LD, tarjetas OG 1200x630, `/sitemap.xml`, feeds RSS/Atom, `/robots.txt`, redirecciones, monitor 404 e IndexNow.

## 1. Qué hace el módulo

- Genera etiquetas OpenGraph/Twitter, JSON-LD, tarjetas OG 1200x630, `/sitemap.xml`, feeds RSS/Atom, `/robots.txt`, redirecciones, monitor 404 e IndexNow.
- Implementa el contrato `module.Module` en `internal/modules/seo` sin importar otros módulos.

## 2. Para quién está pensado

- Administradores y autores que configuran la plataforma mediante perfiles o `/_sysadmin/modules`.

## 3. Activación y desactivación

- Se activa o desactiva desde `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` o `SIMPLECMS_MODULES` (`core` permanece siempre activo).

```bash
curl -fsS http://127.0.0.1:8080/sitemap.xml
```

## 4. Configuración

| Clave | Valores | Defecto | Descripción |
| :--- | :--- | :--- | :--- |
| `seo_title_pattern` | String | `%title% — %site%` | HTML `<title>` format |
| `seo_index_site` | `true` / `false` | `true` | Controls global indexing vs `Disallow: /` |
| `seo_show_generator` | `true` / `false` | `false` | Toggles `<meta name="generator">` |
| `seo_llms_txt_enabled` | `true` / `false` | `false` | Exposes `/llms.txt` |
| `seo_indexnow_key` | String | `""` | IndexNow verification key |

## 5. Variables de entorno

| Variable | Defecto | Requerida | Descripción |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_BASE_URL` | `http://localhost:8080` | No | Base URL for canonicals & sitemaps |

## 6. Permisos

| Permiso | Roles | Alcance |
| :--- | :--- | :--- |
| `seo.read` | Admin, Editor | View SEO audit, redirects, and 404 monitor |
| `seo.write` | Admin | Edit SEO settings, redirects, and trigger IndexNow |

## 7. Rutas

| Método | Ruta | Acceso | Si está desactivado |
| :--- | :--- | :--- | :--- |
| `GET` | `/sitemap.xml`, `/robots.txt`, `/rss.xml`, `/atom.xml` | Public | Plain `404 Not Found` |
| `GET` | `/og/{slug}` | Public (rate-limited) | Plain `404 Not Found` |
| `GET` | `/_sysadmin/seo` | Admin + Auth | Plain `404 Not Found` |

## 8. Privacidad e IP

- Cero cookies en tráfico público.
- No almacena direcciones IP reales.
- Peticiones salientes con timeouts estrictos, sin redirecciones y `User-Agent` neutro.

## 9. Escenarios comunes

1. Selecciona un perfil (`minimal`, `blog`, `community`, `full`) en `/_sysadmin/modules`.
2. Verifica que al desactivar se devuelva `404 Not Found` uniforme.

## 10. Solución de problemas

- **La ruta devuelve `404 Not Found`:** comprueba que `seo` esté habilitado en `/_sysadmin/modules`.

## 11. Ciclo de vida de los datos al desactivar o eliminar

Desactivar `seo` detiene sus trabajos y rutas preservando íntegras todas las tablas de SQLite y configuraciones.

## 12. Módulos relacionados

Módulos relacionados:

- [`datalogs`](datalogs.md)
- [`i18n`](i18n.md)
- [`cloudflare`](cloudflare.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
