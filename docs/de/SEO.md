[English](../en/SEO.md) | [Русский](../ru/SEO.md) | [Français](../fr/SEO.md) | [Español](../es/SEO.md) | [Deutsch](../de/SEO.md) | [Українська](../uk/SEO.md) | [日本語](../ja/SEO.md)

# SEO- und Mehrsprachigkeits-Guide

SimpleCMS liefert ab Werk umfassendes technisches SEO, strukturierte Daten, mehrsprachiges Routing, automatische OpenGraph-Bilder, Weiterleitungsmanagement und Audit-Werkzeuge.

## 1. Metadaten, OpenGraph und JSON-LD

Jede öffentliche Seite rendert über `internal/seo` ein einheitliches `<head>`:

- **Canonical und Robots:** saubere absolute Canonical-URLs aus `SIMPLECMS_BASE_URL`; Entwürfe, Suche, Folgeseiten, `/setup`, Admin und API setzen automatisch `noindex`.
- **OpenGraph und Twitter Cards:** `og:type`, `og:title`, `og:description`, `og:url`, `og:image` (`1200x630`), `og:locale`, `og:locale:alternate`, `article:published_time`, `article:modified_time`, `article:tag` und `twitter:card`.
- **JSON-LD (`json.Marshal`):** `WebSite` (inkl. `SearchAction`), `Person`, `BlogPosting`, sichtbarer `BreadcrumbList` und `SoftwareSourceCode` / `CreativeWork` für Projekte, sicher gegen `</script>` maskiert.
- **Feld-Priorität:** explizites `seo_title` / `seo_description` -> Titel / `excerpt` (~155 bereinigte Klartextzeichen) -> globale SEO-Vorgaben.

## 2. Mehrsprachiges Routing und hreflang

Öffentliche Seiten unterstützen **7 Sprachen** (`en`, `ru`, `fr`, `es`, `de`, `uk`, `ja`):

- Die Standardsprache nutzt Wurzelpfade (`/...`), Alternativsprachen laufen unter `/{lang}/...` (z. B. `/de/datalogs/...`, `/ja/...`).
- Jedes HTML-Dokument liefert `<html lang="...">`, `<link rel="alternate" hreflang="...">` für verfügbare Übersetzungen sowie `x-default`.
- Suchmaschinen-Bots auf `/` erhalten die Standardsprache ohne `Accept-Language`-Redirect, um Crawler-Fallen zu vermeiden.
- Verknüpfte Artikel (`translation_group`) verweisen nur auf tatsächlich vorhandene Übersetzungen ohne 404-Fehler.

## 3. Sitemap, Robots, Feeds und IndexNow

- **`/sitemap.xml`:** teilt ab >5.000 URLs automatisch in einen Sitemap-Index (Limits: 50.000 URLs / 50 MB), nutzt echtes `updated_at`-`lastmod`, `<image:image>` und `<xhtml:link rel="alternate">`; schließt Entwürfe und `noindex` aus.
- **`/robots.txt`:** sperrt dynamisch `<ADMIN_PATH>`, `/setup`, `/api/` und `/metrics`, verweist auf die Sitemap, validiert `robots_extra` und setzt global `Disallow: /` + `X-Robots-Tag: noindex`, falls `index_site` deaktiviert ist.
- **`/rss.xml` und `/atom.xml`:** liefern gültige RSS-2.0- und Atom-Feeds samt `<link rel="alternate">`-Verknüpfung.
- **`/.well-known/security.txt` & `/llms.txt`:** werden bei Konfiguration in den SEO-Einstellungen ausgeliefert.
- **IndexNow:** Hintergrund-Worker sendet deduplizierte Pings mit Backoff an `https://api.indexnow.org/indexnow` und verifiziert den Schlüssel unter `/{key}.txt`.

## 4. Integrierter 1200x630-OG-Bildgenerator

Beiträge und Projekte ohne eigenes Titelbild erhalten automatisch eine PNG-Karte im aktiven Theme und PCB-Muster mit `Cache-Control: public, max-age=31536000, immutable` anhand von Titel-Hash, Theme und Version.

Für Japanisch (`ja`) oder Zeichen außerhalb der eingebetteten Go-Schriften (`gobold.TTF` / `gomono.TTF`) prüft `internal/seo/ogimage.go` jede Glyphe per `sfnt.Font.GlyphIndex` und weicht auf Transliteration oder ASCII-Slug-Tokens aus, sodass niemals leere „Tofu“-Kästchen erscheinen und keine schweren CJK-Schriften im Binary landen.

## 5. Weiterleitungen und 404-Monitor

- Die Redirect-Middleware wendet zwischengespeicherte `301`-, `302`- und `410`-Regeln vor dem Router an, erstellt bei Änderung eines veröffentlichten `slug` automatisch eine `301` und verhindert Schleifen oder Ketten über 3 Sprünge.
- Fehlende `GET`-Routen zeigen gestaltete `404`/`410`-Seiten mit `noindex` und protokollieren echte defekte Links (begrenzter Ringspeicher, automatisches Filtern von `.php`/`wp-*`/`.env`-Scannern) für Ein-Klick-Weiterleitungen im Admin.

## 6. Admin-SEO-Konsole (`/_sysadmin/seo`)

Alle 7 Tabs unter `<ADMIN_PATH>/seo` unterstützen die 5 Themes und vollständigen CSRF-Schutz:

1. **Übersicht und Audit:** SEO-Gesamtwert und priorisierte Mängel (fehlende/zu lange Beschreibungen, Duplikate, fehlende Cover/Alt-Texte, kaputte/fehlende interne Links, kurzer Text, nicht transliterierter Slug, versehentliches `noindex`).
2. **Globale Einstellungen:** Titel-Schema (`%title% - %site%`), Standardbeschreibung, OG-Bild, Twitter-Handle, `index_site`-Schalter und Live-Vorschau.
3. **Weiterleitungen:** CRUD-Verwaltung, CSV-Import/-Export, Trefferzähler und Schleifenerkennung.
4. **404-Monitor:** häufigste fehlende Pfade inklusive Referrer-Host und Schnellkonvertierung in Weiterleitungen.
5. **Sitemap / Robots / IndexNow:** Live-Vorschau, manueller Alle-Pingen-Button und Versandverlauf.
6. **Verifizierung:** Meta-Codes für Google, Bing und Yandex.
7. **Cloudflare-Cache:** bei verbundenem API-Token automatisches Cache-Purge bei Veröffentlichung sowie manueller Purge für Kernrouten.
