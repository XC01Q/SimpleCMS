[English](../en/SEO.md) | [Русский](../ru/SEO.md) | [Français](../fr/SEO.md) | [Español](../es/SEO.md) | [Deutsch](../de/SEO.md) | [Українська](../uk/SEO.md) | [日本語](../ja/SEO.md)

# Guide SEO et multilingue

SimpleCMS intègre dès l'installation le SEO technique, les données structurées, le routage multilingue, la génération automatique d'images OpenGraph, les redirections et les outils d'audit.

## 1. Métadonnées, OpenGraph et JSON-LD

Chaque page publique génère un `<head>` unifié via `internal/seo` :

- **Canonical et Robots :** URL canoniques absolues basées sur `SIMPLECMS_BASE_URL` ; brouillons, recherche, pages paginées > 1, `/setup`, admin et API reçoivent automatiquement `noindex`.
- **OpenGraph et Twitter Cards :** `og:type`, `og:title`, `og:description`, `og:url`, `og:image` (`1200x630`), `og:locale`, `og:locale:alternate`, `article:published_time`, `article:modified_time`, `article:tag` et `twitter:card`.
- **JSON-LD (`json.Marshal`) :** `WebSite` (avec `SearchAction`), `Person`, `BlogPosting`, `BreadcrumbList` fidèle au fil d'Ariane affiché et `SoftwareSourceCode` / `CreativeWork` pour les projets, avec échappement sûr de `</script>`.
- **Ordre de repli :** `seo_title` / `seo_description` explicites -> titre / `excerpt` (~155 caractères texte brut) -> valeurs SEO globales par défaut.

## 2. Routage multilingue et hreflang

Les pages publiques supportent **7 langues** (`en`, `ru`, `fr`, `es`, `de`, `uk`, `ja`) :

- La langue par défaut utilise la racine (`/...`), les autres langues utilisent `/{lang}/...` (ex. `/fr/datalogs/...`, `/ja/...`).
- Chaque document HTML émet `<html lang="...">`, les liens `<link rel="alternate" hreflang="...">` correspondants et `x-default`.
- Les robots d'indexation sur `/` reçoivent la langue par défaut sans redirection `Accept-Language`, évitant tout piège de crawl.
- Les articles liés (`translation_group`) ne redirigent que vers les traductions réellement publiées, sans erreur 404.

## 3. Sitemap, Robots, flux et IndexNow

- **`/sitemap.xml` :** bascule automatiquement en sitemap-index au-delà de 5 000 URL (dans la limite de 50 000 URL / 50 Mo), inclut le `lastmod` réel (`updated_at`), `<image:image>` et `<xhtml:link rel="alternate">` ; exclut brouillons et `noindex`.
- **`/robots.txt` :** bloque dynamiquement `<ADMIN_PATH>`, `/setup`, `/api/` et `/metrics`, déclare le sitemap, valide `robots_extra` et impose `Disallow: /` + `X-Robots-Tag: noindex` quand `index_site` est désactivé.
- **`/rss.xml` et `/atom.xml` :** flux RSS 2.0 et Atom valides avec liens `<link rel="alternate">`.
- **`/.well-known/security.txt` et `/llms.txt` :** activables depuis les paramètres SEO.
- **IndexNow :** file d'attente en arrière-plan avec déduplication et backoff envoyant les notifications vers `https://api.indexnow.org/indexnow` et servant la clé sur `/{key}.txt`.

## 4. Générateur d'images OG 1200x630 intégré

Les articles et projets sans couverture personnalisée obtiennent une carte PNG générée selon le thème actif et un motif PCB, servie avec `Cache-Control: public, max-age=31536000, immutable` par empreinte de titre, thème et version.

Pour le japonais (`ja`) ou les caractères absents des polices Go intégrées (`gobold.TTF` / `gomono.TTF`), `internal/seo/ogimage.go` vérifie la couverture glyphe par glyphe via `sfnt.Font.GlyphIndex` et bascule vers une translittération ou des mots-clés ASCII du slug, évitant tout carré manquant (« tofu ») sans embarquer de lourdes polices CJK.

## 5. Redirections et moniteur 404

- Le middleware de redirection applique en amont du routeur les règles en cache `301`, `302` et `410`, crée automatiquement un `301` lors du changement de `slug` d'un article publié et bloque boucles et chaînes > 3 sauts.
- Les routes `GET` manquantes affichent une page `404` / `410` avec `noindex` et journalisent les liens cassés légitimes (buffer borné, filtrage des scans `.php` / `wp-*` / `.env`) pour créer une redirection en un clic.

## 6. Console SEO d'administration (`/_sysadmin/seo`)

Les 7 onglets de `<ADMIN_PATH>/seo` fonctionnent avec les 5 thèmes et la protection CSRF :

1. **Aperçu et audit :** score SEO global et problèmes prioritaires (descriptions absentes/hors longueur, doublons, couvertures/alt manquants, liens internes, texte court, slug non translittéré, `noindex` involontaire).
2. **Paramètres globaux :** modèle de titre (`%title% - %site%`), description par défaut, OG image, compte Twitter, `index_site` et aperçu en direct.
3. **Redirections :** CRUD, import/export CSV, compteur d'accès et détection de boucles.
4. **Moniteur 404 :** principales URL introuvables avec hôte référent et conversion rapide en redirection.
5. **Sitemap / Robots / IndexNow :** prévisualisation directe, bouton d'envoi global et historique.
6. **Vérification :** balises méta Google, Bing et Yandex.
7. **Cache Cloudflare :** avec un jeton API connecté, purge automatiquement les URL lors de la publication ou manuellement pour les routes clés.
