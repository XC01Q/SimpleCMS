[English](../en/SEO.md) | [Русский](../ru/SEO.md) | [Français](../fr/SEO.md) | [Español](../es/SEO.md) | [Deutsch](../de/SEO.md) | [Українська](../uk/SEO.md) | [日本語](../ja/SEO.md)

# Guía de SEO y multilingüismo

SimpleCMS incluye de serie SEO técnico completo, datos estructurados, enrutamiento multilingüe, generación automática de imágenes OpenGraph, gestión de redirecciones y herramientas de auditoría.

## 1. Metadatos, OpenGraph y JSON-LD

Cada página pública renderiza un `<head>` unificado mediante `internal/seo`:

- **Canonical y Robots:** URLs canónicas absolutas generadas desde `SIMPLECMS_BASE_URL`; borradores, búsquedas, paginación > 1, `/setup`, administración y API emiten `noindex` automáticamente.
- **OpenGraph y Twitter Cards:** `og:type`, `og:title`, `og:description`, `og:url`, `og:image` (`1200x630`), `og:locale`, `og:locale:alternate`, `article:published_time`, `article:modified_time`, `article:tag` y `twitter:card`.
- **JSON-LD (`json.Marshal`):** `WebSite` (con `SearchAction`), `Person`, `BlogPosting`, `BreadcrumbList` coincidente con las migas de pan visibles y `SoftwareSourceCode` / `CreativeWork` para proyectos, escapando `</script>` de forma segura.
- **Prioridad de campos:** `seo_title` / `seo_description` explícitos -> título / `excerpt` (~155 caracteres de texto limpio) -> valores SEO globales.

## 2. Enrutamiento multilingüe y hreflang

Las páginas públicas admiten **7 idiomas** (`en`, `ru`, `fr`, `es`, `de`, `uk`, `ja`):

- El idioma principal usa rutas raíz (`/...`), mientras que las alternativas se sirven bajo `/{lang}/...` (por ejemplo `/es/datalogs/...`, `/ja/...`).
- Cada HTML incluye `<html lang="...">`, `<link rel="alternate" hreflang="...">` y `x-default`.
- Los rastreadores que visitan `/` reciben el idioma predeterminado sin redirecciones por `Accept-Language`, evitando trampas de rastreo.
- Las traducciones vinculadas (`translation_group`) enlazan únicamente a versiones publicadas existentes, sin errores 404.

## 3. Sitemap, Robots, feeds e IndexNow

- **`/sitemap.xml`:** se divide automáticamente en sitemap-index al superar 5.000 URL (límites de 50.000 URL / 50 MB), incluye `lastmod` real (`updated_at`), `<image:image>` y `<xhtml:link rel="alternate">`; excluye borradores y `noindex`.
- **`/robots.txt`:** bloquea dinámicamente `<ADMIN_PATH>`, `/setup`, `/api/` y `/metrics`, anuncia el sitemap, valida `robots_extra` y aplica `Disallow: /` + `X-Robots-Tag: noindex` cuando `index_site` está desactivado.
- **`/rss.xml` y `/atom.xml`:** publican fuentes RSS 2.0 y Atom con detección `<link rel="alternate">`.
- **`/.well-known/security.txt` y `/llms.txt`:** servidos al activarlos en ajustes SEO.
- **IndexNow:** cola en segundo plano con deduplicación y backoff hacia `https://api.indexnow.org/indexnow` y verificación automática en `/{key}.txt`.

## 4. Generador integrado de imágenes OG 1200x630

Los artículos y proyectos sin portada reciben una tarjeta PNG generada automáticamente con los colores del tema activo y trazas PCB, cacheada con `Cache-Control: public, max-age=31536000, immutable` por hash de título, tema y versión.

Para japonés (`ja`) o caracteres fuera de las fuentes Go integradas (`gobold.TTF` / `gomono.TTF`), `internal/seo/ogimage.go` comprueba la cobertura de glifos mediante `sfnt.Font.GlyphIndex` y recurre a transliteración o tokens ASCII del slug, evitando cuadros «tofu» sin añadir fuentes CJK pesadas al binario.

## 5. Redirecciones y monitor 404

- El middleware previo al enrutador resuelve reglas cacheadas `301`, `302` y `410`, crea automáticamente una `301` cuando cambia el `slug` publicado y bloquea bucles o cadenas > 3 saltos.
- Las rutas `GET` inexistentes muestran páginas `404` / `410` con `noindex` y registran enlaces rotos legítimos (límite acotado de filas, filtrando escáneres `.php` / `wp-*` / `.env`) para crear redirecciones en un clic.

## 6. Consola SEO de administración (`/_sysadmin/seo`)

Las 7 pestañas en `<ADMIN_PATH>/seo` funcionan con los 5 temas y protección CSRF:

1. **Resumen y auditoría:** puntuación SEO global y lista priorizada (descripciones faltantes o fuera de rango, duplicados, portadas/alt faltantes, enlaces internos rotos, texto corto, slug sin transliterar, `noindex` accidental).
2. **Ajustes globales:** plantilla de título (`%title% - %site%`), descripción base, imagen OG, usuario Twitter, `index_site` y vista previa en vivo.
3. **Redirecciones:** gestor CRUD, importación/exportación CSV, contador de visitas y control de bucles.
4. **Monitor 404:** principales rutas perdidas con host referente y creación rápida de redirección.
5. **Sitemap / Robots / IndexNow:** vista previa directa, envío manual masivo e historial.
6. **Verificación:** códigos meta de Google, Bing y Yandex.
7. **Caché Cloudflare:** si hay token API conectado, purga caché al publicar o manualmente para rutas principales.
