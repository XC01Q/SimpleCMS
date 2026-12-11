[English](../en/SEO.md) | [Русский](../ru/SEO.md) | [Français](../fr/SEO.md) | [Español](../es/SEO.md) | [Deutsch](../de/SEO.md) | [Українська](../uk/SEO.md) | [日本語](../ja/SEO.md)

# SEO and Multilingual Guide

SimpleCMS ships with full technical SEO, structured data, language-aware routing, automated OpenGraph image generation, redirect management, and search audit tools out of the box.

## 1. Metadata, OpenGraph, and JSON-LD

Every public page renders a unified `<head>` managed by `internal/seo`:

- **Canonical and Robots:** clean absolute canonical URLs built from `SIMPLECMS_BASE_URL`; drafts, search views, paginated sub-pages, `/setup`, and admin/API routes automatically emit `noindex`.
- **OpenGraph and Twitter Cards:** `og:type`, `og:title`, `og:description`, `og:url`, `og:image` (`1200x630`), `og:locale`, `og:locale:alternate`, `article:published_time`, `article:modified_time`, `article:tag`, and `twitter:card`.
- **JSON-LD (`json.Marshal`):** `WebSite` (with `SearchAction`), `Person`, `BlogPosting`, `BreadcrumbList` matching visible breadcrumbs, and `SoftwareSourceCode` / `CreativeWork` for constructs. Output safely escapes `</script>`.
- **Field Fallback Precedence:** explicit `seo_title` / `seo_description` -> post title / `excerpt` (or ~155 stripped plaintext chars) -> global SEO defaults.

## 2. Multilingual Routing and hreflang

Public pages support **7 languages** (`en`, `ru`, `fr`, `es`, `de`, `uk`, `ja`):

- Default site language serves clean root URLs (`/...`); alternate languages resolve under `/{lang}/...` (for example `/de/datalogs/...`, `/ja/...`).
- Every HTML document outputs accurate `<html lang="...">`, `<link rel="alternate" hreflang="...">` for all available translations plus `x-default`.
- Bot requests on `/` receive the default site language without `Accept-Language` redirects, preventing crawler redirect traps.
- Linked articles (`translation_group`) switch seamlessly between real translations without dead links or 404s.

## 3. Sitemap, Robots, Feeds, and IndexNow

- **`/sitemap.xml`:** automatically splits into a sitemap index above 5,000 URLs (respecting 50,000 URL / 50 MB bounds), carries true `updated_at` `lastmod`, `<image:image>` covers, and `<xhtml:link rel="alternate">` tags; omits drafts and `noindex` items.
- **`/robots.txt`:** dynamically disallows `<ADMIN_PATH>`, `/setup`, `/api/`, and `/metrics`, advertises the sitemap, validates `robots_extra`, and enforces `Disallow: /` + `X-Robots-Tag: noindex` globally when `index_site` is disabled.
- **`/rss.xml` and `/atom.xml`:** expose valid RSS 2.0 and Atom feeds with `<link rel="alternate">` discovery headers.
- **`/.well-known/security.txt` & `/llms.txt`:** served when configured in SEO settings.
- **IndexNow:** background worker queues deduplicated publish/update/delete pings to `https://api.indexnow.org/indexnow` with exponential backoff and verifies ownership at `/{key}.txt`.

## 4. Built-In 1200x630 OG Image Generator

Posts and constructs without an uploaded cover receive an automatically generated PNG card matching the active theme palette and subtle PCB motif, cached with `Cache-Control: public, max-age=31536000, immutable` keyed by title hash, theme, and version.

For Japanese (`ja`) or characters outside the embedded Go font set (`gobold.TTF` / `gomono.TTF`), `internal/seo/ogimage.go` checks exact glyph coverage via `sfnt.Font.GlyphIndex` and falls back to transliterated/ASCII slug tokens so missing-glyph "tofu" boxes never appear while keeping zero bloated CJK font files in the binary.

## 5. Redirects and 404 Monitor

- Redirect middleware resolves cached `301`, `302`, and `410` rules before the router, automatically inserts a `301` redirect whenever a published slug changes, and blocks redirect loops or chains longer than 3 hops.
- Missing `GET` routes render styled `404` / `410` pages with `noindex` and log legitimate broken links (up to a bounded ring of rows, filtering out automated `.php` / `wp-*` / `.env` scanners) for one-click redirect creation in the admin UI.

## 6. Admin SEO Console (`/_sysadmin/seo`)

All 7 tabs inside `<ADMIN_PATH>/seo` work across all 5 themes with full CSRF protection:

1. **Overview & Audit:** site SEO health score and prioritized checks (missing/length-out-of-bounds descriptions, duplicate titles/descriptions, missing cover/alt text, broken/zero internal links, short content, non-transliterated slugs, accidental `noindex`).
2. **Global Settings:** title pattern (`%title% - %site%`), default description, OG image, Twitter handle, `index_site` toggle, and live title preview.
3. **Redirects:** CRUD manager, CSV import/export, hit counters, and loop detection.
4. **404 Monitor:** top missing URLs with referrer host and quick redirect conversion.
5. **Sitemap / Robots / IndexNow:** live previews, manual ping-all button, and submission history.
6. **Verification:** Google, Bing, and Yandex verification meta codes.
7. **Cloudflare Cache:** when connected with an API token, triggers URL cache purge on publish or manual purge for core routes.
