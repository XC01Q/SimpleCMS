[English](../en/CONFIGURATION.md) | [Русский](../ru/CONFIGURATION.md) | [Français](../fr/CONFIGURATION.md) | [Español](../es/CONFIGURATION.md) | [Deutsch](../de/CONFIGURATION.md) | [Українська](../uk/CONFIGURATION.md) | [日本語](../ja/CONFIGURATION.md)

# Référence de configuration

SimpleCMS se configure via des variables d'environnement (fichier `.env` avec Docker Compose ou shell) pour l'infrastructure, et via SQLite (`/setup` puis `<ADMIN_PATH>/settings`) pour les réglages éditoriaux et visuels.

## 1. Variables d'environnement

| Variable | Défaut | Rôle |
| :--- | :--- | :--- |
| `SIMPLECMS_ADDR` | `:8080` | Adresse d'écoute HTTP (`127.0.0.1:8080` conseillé hors réseau Docker). |
| `SIMPLECMS_DB_PATH` | `./data/simplecms.db` | Chemin de la base SQLite WAL (`/data/simplecms.db` dans le conteneur). |
| `SIMPLECMS_MEDIA_DIR` | `./data/media` | Dossier de stockage des médias téléversés et tramés. |
| `SIMPLECMS_MAX_UPLOAD_BYTES` | `5242880` (`5 MiB`) | Taille maximale de téléversement en octets, bornée entre `65536` et `52428800` (`64 KiB..50 MiB`). |
| `SIMPLECMS_BACKUP_DIR` | `./data/backups` | Répertoire des archives de sauvegarde gérées (droits `0o750`). |
| `SIMPLECMS_DB_ENGINE` | `sqlite` | Moteur de base de données : `sqlite` (défaut), `postgres` ou `mysql`. |
| `SIMPLECMS_DB_HOST` | `""` | Hôte du serveur de base de données (requis pour `postgres` et `mysql`). |
| `SIMPLECMS_DB_PORT` | `0` | Port TCP de la base (`0` utilise le défaut : `5432` pour PostgreSQL, `3306` pour MySQL). |
| `SIMPLECMS_DB_NAME` | `""` | Nom de la base de données (requis pour `postgres` et `mysql`). |
| `SIMPLECMS_DB_USER` | `""` | Utilisateur de la base de données (requis pour `postgres` et `mysql`). |
| `SIMPLECMS_DB_PASSWORD` | `""` | Mot de passe de la base de données (sensible ; masqué dans les erreurs). |
| `SIMPLECMS_DB_TLS` | `prefer` | Mode TLS pour bases externes (`disable`, `allow`, `prefer`, `require`, `verify-ca`, `verify-full`). |
| `SIMPLECMS_BASE_URL` | `http://localhost:8080` | Origine canonique publique utilisée pour OpenGraph, Sitemap, RSS, IndexNow et redirections. |
| `SIMPLECMS_SECRET` | `""` | **Requis en production** (16 car. min.) : dérive les clés HMAC cookies/CSRF, AES-256-GCM (HKDF) en base et `X-Origin-Auth`. Éphémère par démarrage si absent. |
| `SIMPLECMS_SECURE_COOKIES` | `false` | Active l'attribut `Secure` sur les cookies auth/CSRF (`true` recommandé derrière HTTPS en production ; `false` pour `http://localhost`). |
| `SIMPLECMS_ADMIN_PATH` | `/_sysadmin` | Préfixe personnalisé de l'administration (l'ancien `/_sysadmin` renvoie `404`). |
| `SIMPLECMS_ADMIN_CONCEAL` | `false` | Renvoie un `404` uniforme aux requêtes d'administration non authentifiées (défense en profondeur uniquement). |
| `SIMPLECMS_ADMIN_IP_ALLOWLIST` | `""` | Liste IPv4/IPv6/CIDR (virgules ou retours ligne) restreignant l'accès à l'administration. |
| `SIMPLECMS_METRICS_TOKEN` | `""` | Jeton Bearer autorisant `GET /metrics` au format Prometheus (`404` si vide). |
| `SIMPLECMS_HEALTHCHECK_INTERVAL` | `5m` | Intervalle des sondes d'état des Constructs (`<= 0` désactive le planificateur). |
| `SIMPLECMS_DISABLE_HEALTHCHECKS` | `false` | Mettre à `true` pour empêcher toute requête sortante de contrôle IP. |
| `SIMPLECMS_CF_MODE` | `off` | Mode Cloudflare : `off`, `proxy` ou `tunnel`. |
| `SIMPLECMS_CF_ORIGIN_LOCK` | `false` | Coupe les requêtes directes non fiables à `true` (`Hijack+Close` hors mode `off`). |
| `SIMPLECMS_ORIGIN_AUTH_TOKEN` | `""` | Secret HKDF partagé consommé par `Caddyfile.cloudflare` sur `X-Origin-Auth` (dérivé de `SIMPLECMS_SECRET` côté serveur ; affiché par `simplecms origin-auth-token`). |
| `SIMPLECMS_TRUSTED_PROXIES` | `127.0.0.1/32,::1/128,172.16.0.0/12,10.0.0.0/8` | Plages CIDR de confiance autorisées à transmettre `CF-Connecting-IP` ou `X-Origin-Auth`. |
| `SIMPLECMS_TURNSTILE_SITEKEY` | `""` | Surcharge d'environnement pour la clé publique Cloudflare Turnstile (prioritaire sur la base). |
| `SIMPLECMS_TURNSTILE_SECRET` | `""` | Surcharge d'environnement pour le secret `siteverify` Turnstile (jamais exposé). |
| `CLOUDFLARE_TUNNEL_TOKEN` | `""` | Jeton Zero Trust Tunnel utilisé par `cloudflared` sous `--profile tunnel`. |
| `SIMPLECMS_DOMAIN` | `localhost` | Domaine interpolé par `Caddyfile` et `Caddyfile.cloudflare`. |
| `CADDYFILE` | `./Caddyfile` | Configuration Caddy montée par `--profile caddy` (`./Caddyfile` ou `./Caddyfile.cloudflare`). |
| `SIMPLECMS_AUTO_SETUP` | `false` | Active l'installation automatique sans interface sur base vierge. |
| `SIMPLECMS_ADMIN_USER` | `""` | Nom d'utilisateur administrateur initial pour `SIMPLECMS_AUTO_SETUP=true`. |
| `SIMPLECMS_ADMIN_PASS` | `""` | Mot de passe administrateur initial (>= 10 car.) pour `SIMPLECMS_AUTO_SETUP=true`. |
| `SIMPLECMS_SITE_NAME` | `SimpleCMS` | Titre initial du site défini lors de l'auto-installation. |
| `SIMPLECMS_PRESET` | `blog` | Préréglage de déploiement des modules (`minimal`, `blog`, `community`, `full`). |
| `SIMPLECMS_MODULES` | `""` | Liste explicite de modules séparés par des virgules ou `all` (remplace le préréglage/BD). |
| `SIMPLECMS_SMTP_HOST` | `""` | Hôte du relais SMTP externe (hôtes locaux bloqués pour protéger l’IP d’origine). |
| `SIMPLECMS_SMTP_PORT` | `587` | Port TCP du relais SMTP externe. |
| `SIMPLECMS_SMTP_USER` | `""` | Nom d’utilisateur SMTP externe. |
| `SIMPLECMS_SMTP_PASS` | `""` | Mot de passe SMTP externe (sensible). |
| `SIMPLECMS_SMTP_FROM` | `""` | Adresse d’expéditeur `From` pour l’envoi via relais. |

> **Modèle de référence :** gardez `.env` aligné avec [`.env.example`](../../.env.example).

## 2. Paramètres d'exécution et indicateurs de modules

Définis dans `/setup` et modifiables en direct dans `<ADMIN_PATH>/settings` :

- **Identité du nœud :** titre du site, sous-titre, domaine, langue par défaut (`en`, `ru`, `fr`, `es`, `de`, `uk`, `ja`).
- **Profil propriétaire :** nom/pseudo, stack, bio, avatar (avec option tramage 1-bit Floyd-Steinberg) et bannière.
- **Apparence par défaut :** thème (`gnome-dark`, `blueprint-cyan`, `gits-phosphor`, `dedsec-crimson`, `night-city`), moteur d'arrière-plan WebGL2 (`default_background` : `scene`, `rotate`, `static`, `off` ; `background_default_scene` ; `background_allowed_scenes` ; `background_rotate_interval_sec` ; `background_event_effects`) et animations.
- **Modules :** activation indépendante de `DATALOGS`, `CONSTRUCTS`, terminal `CLI`, `TELEMETRY` HUD et `ANALYTICS` sans cookie.
- **SEO et OPSEC :** affichage de `meta generator`, modèle de titre, méta-description/OG par défaut, codes de vérification, `index_site`, `llms_txt_enabled`, `security_contact` et clé `indexnow_key`.

- **Modération :** `mod_auto_trust_enabled`, `mod_auto_trust_threshold`, `mod_max_links`, `mod_stop_words`, `mod_show_verified_badge` et `mod_max_image_kb`.
- **Communauté (`comments`, `reactions`, `notifications`) :** `comments_policy`, `comments_max_depth`, `comments_edit_window_min`, `comments_max_length`, `comments_premod_first_n`, `comments_autohide_reports`, `comments_min_account_age_links_hours`, `comments_guest_enabled`, `comments_max_links`, `comments_stop_words`, `reactions_allowed_kinds`, `reactions_enable_dislike`, `notifications_max_per_user`, `notifications_email_enabled`.

## 3. Sous-commandes du binaire et cibles Makefile

```bash
# Compute Caddy/SimpleCMS X-Origin-Auth token from SIMPLECMS_SECRET
./simplecms origin-auth-token

# Emergency Turnstile recovery against the local SQLite database
./simplecms turnstile disable

# Emergency 2FA, IP allowlist, and admin route recovery
./simplecms 2fa reset --user <username>
./simplecms ipallow disable
./simplecms admin-path reset

# Local quickstart, shell/docs/i18n checks, and full CI suite
make quickstart
make scripts-check
make ci
```

## Limites en points de code Unicode

| | Max |
|---|---:|
| Titre du billet | 200 |
| Identifiant URL | 120 |
| Résumé | 500 |
| Texte | 200000 |
| Étiquettes | 20 × 48 |
| Nom du projet | 120 |
| Description | 2000 |
| Commentaire | 2000 (50–10000) |
| Nom affiché | 64 |
| Biographie | 500 |
