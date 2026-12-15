[English](../en/README.md) | [Русский](../ru/README.md) | [Français](../fr/README.md) | [Español](../es/README.md) | [Deutsch](../de/README.md) | [Українська](../uk/README.md) | [日本語](../ja/README.md)

# Vue d'ensemble de la documentation SimpleCMS

**SimpleCMS** est un CMS auto-hébergé en binaire unique écrit en Go (`net/http`, SQLite pur Go `modernc.org/sqlite` en mode WAL, `html/template`, HTMX et ressources intégrées via `//go:embed`).

> **Note sur les traductions :** Cette documentation est disponible en 7 langues (`en`, `ru`, `fr`, `es`, `de`, `uk`, `ja`). Les traductions peuvent être affinées par des locuteurs natifs ; consultez [Contribuer aux traductions](../i18n/README.md) et le [Glossaire terminologique](../i18n/GLOSSARY.md).

## Fonctionnalités principales

- **Interface Cyber-GNOME :** disposition modulaire à 4 fenêtres (`00 // IDENT_NODE`, `01 // DATALOGS`, `02 // CONSTRUCTS`, `03 // SYS_ADMIN`) avec 5 thèmes (`gnome-dark`, `blueprint-cyan`, `gits-phosphor`, `dedsec-crimson`, `night-city`), moteur d'arrière-plan mathématique WebGL2 à chargement paresseux (`scene`, `rotate`, `static`, `off`) et terminal CLI interactif (`/api/cli`).
- **Multilingue (7 langues) :** interface publique, console d'administration, CLI et URL SEO (`/{lang}/...`) en `en`, `ru`, `fr`, `es`, `de`, `uk` et `ja`, avec traductions liées (`translation_group`).
- **Sécurité et OPSEC :** hachage Argon2id, cookies `HttpOnly` signés HMAC, jetons CSRF, limitation de débit par IP, validation des magic bytes avec tramage Floyd-Steinberg optionnel, assainissement HTML `bluemonday`, CSP strict (`script-src 'self'`), préfixe admin personnalisable (`SIMPLECMS_ADMIN_PATH`) et Cloudflare Origin Lock (`X-Origin-Auth` + Tunnel + Turnstile).
- **Analytique sans cookie et télémétrie :** hachage quotidien SHA-256 des visiteurs, insertions groupées asynchrones en SQLite, flux SSE en direct et métriques Prometheus `/metrics` protégées par jeton Bearer.
- **SEO intégré et sauvegardes :** balises `<head>` OpenGraph/Twitter, JSON-LD, génération automatique de cartes OG 1200x630, `/sitemap.xml` dynamique avec `xhtml:link`, `/rss.xml`, `/atom.xml`, `/robots.txt`, IndexNow, redirections 301/302/410, moniteur 404, sauvegardes complètes `.zip` (`VACUUM INTO`) et export Markdown `.md`.

## Plan de la documentation

1. [Démarrage rapide en 5 minutes](QUICKSTART.md) — démo locale en 60 s, Tunnel, Proxy et Caddy direct
2. [Guide d'intégration Cloudflare](CLOUDFLARE.md) — Tunnel, Proxy, Origin CA, configuration API (Plan/Apply), Turnstile, WAF et purge du cache
3. [Masquer l'IP d'origine et OPSEC](HIDE-ORIGIN-IP.md) — modèle de menaces, ordre de déploiement, pare-feu `DOCKER-USER`, vérifications de fuite et limites
4. [Guide SEO et multilingue](SEO.md) — données structurées, `hreflang`, générateur OG, IndexNow, redirections et audit SEO
5. [Référence de configuration](CONFIGURATION.md) — variables d'environnement (`SIMPLECMS_*`, Compose), sous-commandes CLI et cibles `Makefile`
6. [Dépannage](TROUBLESHOOTING.md) — résolution des erreurs CSRF/setup, Docker, 521/522/525/526, SSE et vérifications locales
7. [Système modulaire et préréglages](MODULES.md) — architecture modulaire, préréglages (`minimal`/`blog`/`community`/`full`) et guide développeur
8. [Référence EventBus typé](EVENTS.md) — catalogue des événements, payloads, émetteurs et abonnés
9. [Modèle de sécurité](SECURITY.md) — double isolation des sessions, RBAC `Can(...)`, coffre et OPSEC SMTP
10. [Comptes et modération](ACCOUNTS.md) — rôles, devenir auteur, file d'attente, signalements et annulations
11. [Moteur d'arrière-plan & scènes](BACKGROUNDS.md) — cœur WebGL2 paresseux, 14 scènes, effets d'événements, export PNG et création de scène

## Architecture du dépôt et vérifications locales

```text
cmd/simplecms/        Single binary entrypoint & subcommands
internal/             Domain, SQLite repo, auth, CMS, Cloudflare, Turnstile, i18n, SEO, handlers
web/                  Embedded templates, locales (web/locales/*.json), CSS, JS
deploy/               Cloudflare CIDR Caddy snippet
scripts/              check-origin.sh, update-cf-ips.sh, check-i18n.sh, check-docs.sh
```

Exécutez les contrôles locaux équivalents à GitHub Actions avant de pousser :

```bash
make scripts-check
make ci
```

Voir aussi la [Spécification OpenAPI](../../api/openapi.yaml) et la [Licence MIT](../../LICENSE).
