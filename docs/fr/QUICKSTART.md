[English](../en/QUICKSTART.md) | [Русский](../ru/QUICKSTART.md) | [Français](../fr/QUICKSTART.md) | [Español](../es/QUICKSTART.md) | [Deutsch](../de/QUICKSTART.md) | [Українська](../uk/QUICKSTART.md) | [日本語](../ja/QUICKSTART.md)

# Démarrage rapide en 5 minutes

Démarrez **SimpleCMS** proprement en moins de 5 minutes. Choisissez d'abord votre mode de déploiement avant de créer des enregistrements DNS ou d'ouvrir des ports.

> **Avertissement OPSEC (à lire avant tout déploiement sur VPS public) :** Si vous souhaitez masquer l'IP réelle de votre serveur derrière Cloudflare, **transférez d'abord les serveurs DNS vers Cloudflare et configurez le pare-feu**. Ne créez jamais d'enregistrement `A` non proxifié ni de certificat Let's Encrypt direct depuis ce serveur. Consultez [Masquer l'IP d'origine et OPSEC](HIDE-ORIGIN-IP.md).

## Choisir votre mode de déploiement

| Parcours | Usage recommandé | Prérequis | Ports hôte exposés | Section |
| :--- | :--- | :--- | :--- | :--- |
| **Tester en local (60 s)** | Test et aperçu local | Go 1.26+ ou Docker | `127.0.0.1:8080` | [Voie 1](#voie-1-essayer-en-local-en-60-secondes) |
| **Production via Cloudflare Tunnel (recommandé)** | VPS public avec IP masquée | Docker + jeton Cloudflare Tunnel | **0 (aucun)** | [Voie 2](#voie-2-production-via-cloudflare-tunnel) |
| **Production via Cloudflare Proxy** | Port `:443` filtré sur IP CF | Docker + cert Origin CA + DNS CF | `80`, `443` | [Voie 3](#voie-3-production-via-cloudflare-proxy) |
| **Sans Cloudflare (Caddy direct)** | HTTPS simple via Let's Encrypt | Docker + domaine vers le VPS | `80`, `443` | [Voie 4](#voie-4-caddy-direct-sans-cloudflare) |

## Voie 1 Essayer en local en 60 secondes

**Prérequis :** Go `1.26+` et `make`, ou Docker avec Compose v2.

Lancement depuis les sources avec `make quickstart` :

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
make quickstart
```

Ou lancement immédiat sans compilation locale via l'image préconstruite GHCR :

```bash
curl -fsSLO https://raw.githubusercontent.com/XC01Q/SimpleCMS/main/docker-compose.quickstart.yml
docker compose -f docker-compose.quickstart.yml up -d
```

Sortie attendue :

```text
SimpleCMS quickstart listening at http://127.0.0.1:8080 (open /setup)
```

Vérifier l'état de santé :

```bash
curl -fsS http://127.0.0.1:8080/api/health
```

JSON attendu :

```json
{"status":"ok"}
```

Ouvrez `http://127.0.0.1:8080/setup` dans votre navigateur.

## Voie 2 Production via Cloudflare Tunnel

**Prérequis :** VPS Linux neuf avec Docker + Compose v2, domaine délégué à Cloudflare, trafic sortant HTTPS (`443`/UDP `7844`) autorisé et ports entrants `:80/:443/:8080` fermés.

1. Dans **Cloudflare Zero Trust**, créez un Tunnel et pointez un Public Hostname (`example.com`) sur `HTTP` -> `http://simplecms:8080`.
2. Copiez `.env.example`, générez un secret et renseignez votre jeton Tunnel :

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
cp .env.example .env
openssl rand -hex 32
```

Renseignez ces variables dans `.env` :

```env
SIMPLECMS_BASE_URL=https://example.com
SIMPLECMS_SECURE_COOKIES=true
SIMPLECMS_SECRET=<64-hex-chars-from-openssl>
SIMPLECMS_ADMIN_PATH=/_opsec-gate
SIMPLECMS_CF_MODE=tunnel
SIMPLECMS_CF_ORIGIN_LOCK=true
CLOUDFLARE_TUNNEL_TOKEN=<your-tunnel-token>
```

3. Démarrez le profil `tunnel` (`caddy` reste arrêté, aucun port hôte publié) :

```bash
docker compose --profile tunnel up --build -d
docker compose --profile tunnel ps
```

4. Vérifiez depuis le conteneur et depuis une machine externe :

```bash
docker compose exec simplecms wget -qO- http://127.0.0.1:8080/api/health
./scripts/check-origin.sh --ip=203.0.113.10 --domain=example.com
```

Ouvrez `https://example.com/setup`.

## Voie 3 Production via Cloudflare Proxy

**Prérequis :** VPS avec Docker + Compose v2, pare-feu Cloud / `DOCKER-USER` limitant `80/443` aux plages Cloudflare uniquement, certificat Origin CA dans `./certs/origin.pem` et `./certs/origin.key`, mode SSL/TLS `Full (strict)`.

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
cp .env.example .env
openssl rand -hex 32
```

Après avoir défini `SIMPLECMS_SECRET` dans `.env`, calculez `SIMPLECMS_ORIGIN_AUTH_TOKEN`, mettez à jour les CIDR Cloudflare puis démarrez Caddy et SimpleCMS :

```bash
docker compose build simplecms
docker compose run --rm --no-deps -T simplecms origin-auth-token
./scripts/update-cf-ips.sh
```

Mettez `.env` à jour (`SIMPLECMS_CF_MODE=proxy`, `SIMPLECMS_CF_ORIGIN_LOCK=true`, `SIMPLECMS_ORIGIN_AUTH_TOKEN=<token>`, `CADDYFILE=./Caddyfile.cloudflare`, `SIMPLECMS_DOMAIN=example.com`, `SIMPLECMS_BASE_URL=https://example.com`, `SIMPLECMS_SECURE_COOKIES=true`) et lancez :

```bash
docker compose --profile caddy up -d
./scripts/check-origin.sh --ip=203.0.113.10 --domain=example.com
```

Voir le [Guide d'intégration Cloudflare](CLOUDFLARE.md) pour la configuration API automatique et Turnstile.

## Voie 4 Caddy direct sans Cloudflare

**Prérequis :** VPS avec ports `80` et `443` ouverts, DNS `A`/`AAAA` vers l'IP du serveur.

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
./install.sh
```

Le script interactif demande votre domaine, le mode (`caddy` pour Let's Encrypt automatique), le chemin d'administration et démarre `docker compose --profile caddy up --build -d`.

## Choisir un préréglage de modules

SimpleCMS propose 4 profils prêts à l'emploi via `/setup`, `./install.sh --preset=...` ou `SIMPLECMS_PRESET` (modifiables ensuite dans `<ADMIN_PATH>/modules`) :

| Préréglage | Modules activés | Fond par défaut | Usage principal |
| :--- | :--- | :--- | :--- |
| `minimal` | `core`, `datalogs`, `seo` | `static` (CSS seul) | Blog personnel minimaliste |
| `blog` (par défaut) | `minimal` + `constructs`, `analytics`, `i18n`, `background` | `static` | Blog + portfolio et analytique sans comptes |
| `community` | `blog` + `rbac`, `accounts`, `moderation`, `comments`, `reactions`, `notifications` | `static` | Communauté multi-auteurs avec commentaires |
| `full` | `community` + `cloudflare` | `scene` (WebGL2) | Production complète avec Cloudflare et WebGL2 |

## Assistant d'installation et premier article Datalog

1. Ouvrez `/setup` (toutes les requêtes y redirigent tant que `settings.is_installed != "true"`).
2. Complétez **Nœud** (titre, domaine, sous-titre, langue), **Profil** (nom, stack, bio, avatar avec filtre Floyd-Steinberg optionnel et bannière), **Administrateur** (identifiant et mot de passe fort Argon2id), **Thème** (`gnome-dark` par défaut ou 4 autres), **Préréglage** (`minimal`, `blog`, `community`, `full`, ou `./install.sh --preset=...`) et **Modules** (`DATALOGS`, `CONSTRUCTS`, `CLI`, `TELEMETRY`, `ANALYTICS`).
3. Validez le formulaire ; `/setup` renvoie ensuite définitivement `404`.
4. Connectez-vous sur votre chemin d'administration (`/_sysadmin` par défaut ou `SIMPLECMS_ADMIN_PATH`).
5. Créez un billet dans **Datalogs**, passez son statut à `published` et ouvrez `/` ou `/{lang}/datalogs/<slug>` pour vérifier le rendu, JSON-LD, RSS et Sitemap.

## En cas de problème

1. **Invalid CSRF token sur `/setup` :** accès via `http://` avec `SIMPLECMS_SECURE_COOKIES=true`. Passez à `false` pour HTTP local ou utilisez HTTPS.
2. **Ports ouverts malgré UFW :** UFW ne filtre pas les ports publiés par Docker ; utilisez `--profile tunnel` ou configurez `DOCKER-USER`.
3. **Erreurs HTTP 521 / 522 / 525 / 526 sur Cloudflare :** mode SSL incorrect (`Flexible` provoque une boucle de redirections) ou pare-feu bloquant les IP Cloudflare sur `:443`.
4. **Avertissement `SIMPLECMS_SECRET` dans Cloudflare :** définissez une chaîne aléatoire d'au moins 16 caractères dans `.env` pour chiffrer le jeton API en AES-256-GCM.
5. **Blocage par Turnstile :** exécutez `./simplecms turnstile disable` (ou via `docker compose exec`) pour réinitialiser le mode à `off`.
6. **Conflit de port avec `make quickstart` :** un autre service occupe `127.0.0.1:8080` ; passez `SIMPLECMS_ADDR=127.0.0.1:8090` ou arrêtez ce service.

Autres solutions : [Dépannage](TROUBLESHOOTING.md).

## Et ensuite

- Configurez les métadonnées, IndexNow, redirections et l'audit dans le [Guide SEO et multilingue](SEO.md).
- Personnalisez les 5 thèmes Cyber-GNOME, le moteur WebGL2 à 14 scènes (`scene` / `rotate` / `static` / `off`) et le CLI dans le [Guide des arrière-plans](BACKGROUNDS.md).
- Gérez inscriptions, rôles, modération et notifications dans [Comptes et modération](ACCOUNTS.md).
- Planifiez sauvegardes `.zip` (`VACUUM INTO`), exports `.md` et mises à jour via [Vue d'ensemble](README.md) et `<ADMIN_PATH>/settings`.
- Avant de contribuer, lancez `make scripts-check` et `make ci`.

## Activer l'inscription et le RBAC

Sélectionnez le profil `community` ou `full` dans `/setup` ou `<ADMIN_PATH>/modules`, passez l'inscription sur `invite` ou `open` dans `<ADMIN_PATH>/users`, générez un code et testez `/register`.

```bash
# Example invite-enabled boot via environment variables
SIMPLECMS_PRESET=community ./simplecms
```
