[English](../en/CLOUDFLARE.md) | [Русский](../ru/CLOUDFLARE.md) | [Français](../fr/CLOUDFLARE.md) | [Español](../es/CLOUDFLARE.md) | [Deutsch](../de/CLOUDFLARE.md) | [Українська](../uk/CLOUDFLARE.md) | [日本語](../ja/CLOUDFLARE.md)

# Guide d'intégration Cloudflare

Instructions étape par étape pour connecter **SimpleCMS** à Cloudflare : choix du mode, préparation du domaine, Tunnel et Proxy, Origin Lock (`X-Origin-Auth`), configuration automatique via API, Turnstile, WAF, purge du cache, IP réelle et diagnostics.

## 1. Comparaison des modes

| Critère | `tunnel` (Cloudflare Tunnel) | `proxy` (Caddy + Origin Lock) | `off` (Caddy direct) |
| :--- | :--- | :--- | :--- |
| **Ports entrants sur le serveur** | **0 (tous fermés)** | `80`, `443` | `80`, `443` |
| **Protection de l'IP d'origine** | Maximale (connexion sortante uniquement) | Élevée (pare-feu restreint aux CIDR CF) | Aucune (IP visible dans le DNS) |
| **TLS sur l'origine** | Non requis | Certificat Origin CA Cloudflare (`/certs`) | Let's Encrypt via Caddy |
| **Complexité opérationnelle** | Faible (un seul jeton de tunnel) | Moyenne (Origin CA + `update-cf-ips.sh`) | Minimale |
| **Limites du proxy gratuit Cloudflare** | Coupure SSE inactif vers ~100 s ; envoi ~100 Mo max | Identique (~100 s SSE, ~100 Mo upload) | Aucune limite de proxy |

> **Note sur SSE et les envois :** le client SimpleCMS reconnecte automatiquement `EventSource` lorsque Cloudflare ferme les flux inactifs après ~100 secondes. Les téléversements médias dans l'administration restent bien en deçà des 100 Mo.

## 2. Préparation du domaine et ordre irréversible

> **Critique :** transférez vos serveurs DNS vers Cloudflare **avant** de créer des enregistrements `A`/`AAAA` contenant l'IP de votre nouveau VPS. L'historique DNS et les journaux Certificate Transparency sont permanents. Voir [Masquer l'IP d'origine et OPSEC](HIDE-ORIGIN-IP.md).

À ne jamais faire avant d'activer le proxy ou Tunnel Cloudflare :

1. Ne créez jamais un enregistrement DNS non proxifié (nuage gris) pointant vers l'IP réelle du serveur.
2. N'émettez jamais de certificat public Let's Encrypt HTTP-01 directement depuis cette IP.
3. Ne publiez pas d'enregistrements `MX`, `SPF` ou `mail.` exposant l'IP du serveur web.

## 3. Option 1 Cloudflare Tunnel

Le mode Tunnel n'ouvre aucun port web entrant sur l'hôte (`docker-compose.yml` isole `cloudflared` dans le profil `--profile tunnel` et laisse `caddy` arrêté).

1. Dans **Cloudflare Zero Trust -> Networks -> Tunnels -> Create a tunnel**, choisissez **Cloudflared**, nommez le nœud et copiez le jeton.
2. Sous **Public Hostname**, configurez `example.com`, type `HTTP` et URL `simplecms:8080`.
3. Ajoutez ces variables à `.env` :

```env
SIMPLECMS_BASE_URL=https://example.com
SIMPLECMS_SECURE_COOKIES=true
SIMPLECMS_CF_MODE=tunnel
SIMPLECMS_CF_ORIGIN_LOCK=true
CLOUDFLARE_TUNNEL_TOKEN=<your-tunnel-token>
```

4. Démarrez le profil `tunnel` et vérifiez l'absence de ports hôte exposés :

```bash
docker compose --profile tunnel up --build -d
docker compose --profile tunnel ps
```

5. Si le jeton du tunnel est compromis ou perdu, régénérez-le dans Zero Trust, mettez à jour `.env` et recréez `cloudflared` :

```bash
docker compose --profile tunnel up -d --force-recreate cloudflared
```

## 4. Option 2 Cloudflare Proxy avec Origin Lock

Le mode Proxy n'accepte le trafic `80`/`443` que depuis les plages IP Cloudflare via `Caddyfile.cloudflare`, supprime tout en-tête `X-Origin-Auth` client et injecte le jeton HKDF `SIMPLECMS_ORIGIN_AUTH_TOKEN` vérifié en temps constant par SimpleCMS.

1. Dans **Cloudflare DNS**, créez un enregistrement `A`/`AAAA`/`CNAME` proxifié (nuage orange) pour `example.com`.
2. Dans **SSL/TLS -> Overview**, choisissez **Full (strict)**, puis sous **Edge Certificates** activez **Always Use HTTPS** et **Minimum TLS Version: TLS 1.2**.
3. Dans **SSL/TLS -> Origin Server -> Create Certificate**, enregistrez `./certs/origin.pem` et `./certs/origin.key` (`certs/` est ignoré par git).
4. Calculez `SIMPLECMS_ORIGIN_AUTH_TOKEN` à partir de `SIMPLECMS_SECRET` (16 caractères min.) :

```bash
docker compose build simplecms
ORIGIN_TOK=$(docker compose run --rm --no-deps -T simplecms origin-auth-token)
```

5. Renseignez `.env` :

```env
SIMPLECMS_CF_MODE=proxy
SIMPLECMS_CF_ORIGIN_LOCK=true
SIMPLECMS_ORIGIN_AUTH_TOKEN=<ORIGIN_TOK>
SIMPLECMS_SECURE_COOKIES=true
CADDYFILE=./Caddyfile.cloudflare
SIMPLECMS_DOMAIN=example.com
SIMPLECMS_BASE_URL=https://example.com
```

6. Actualisez [deploy/cloudflare-ips.caddy](../../deploy/cloudflare-ips.caddy) et démarrez le profil `caddy` :

```bash
./scripts/update-cf-ips.sh
docker compose --profile caddy up -d
```

7. Planifiez `./scripts/update-cf-ips.sh` via cron pour recharger les plages Cloudflare sans coupure. SimpleCMS rafraîchit également sa liste en mémoire toutes les 24 heures.

## 5. Jeton API et configuration automatique

Ouvrez `<SIMPLECMS_ADMIN_PATH>/cloudflare` pour vérifier le jeton, contrôler les fuites IP, lancer un **Plan** en lecture seule et appliquer les modifications choisies après confirmation du mot de passe (**Apply**).

Permissions minimales requises pour le jeton API Cloudflare :

- `Zone -> Zone -> Read`
- `Zone -> DNS -> Edit`
- `Zone -> Zone Settings -> Edit` (SSL/TLS, Always Use HTTPS, Min TLS, HSTS optionnel)
- `Zone -> SSL and Certificates -> Edit` (génération Origin CA)
- `Zone -> Firewall Services -> Edit` (règle WAF optionnelle pour l'admin)
- `Zone -> Cache Purge -> Purge` (purge du cache depuis l'onglet SEO)
- `Account -> Cloudflare Tunnel -> Edit` (création automatique de Tunnel)
- `Account -> Turnstile -> Edit` (création automatique de widget Turnstile)

Garanties de sécurité :

- Le jeton est chiffré au repos avec AES-256-GCM via HKDF depuis `SIMPLECMS_SECRET` ; l'enregistrement et **Apply** exigent le mot de passe administrateur.
- **Plan** n'exécute aucune requête de modification et signale les permissions manquantes.
- **Disconnect** efface les secrets locaux chiffrés sans supprimer vos ressources Cloudflare (révoquez le jeton dans le tableau de bord Cloudflare séparément).

## 6. Turnstile et récupération d'urgence

Les paramètres Turnstile se gèrent dans `<ADMIN_PATH>/cloudflare` ou via `SIMPLECMS_TURNSTILE_SITEKEY` et `SIMPLECMS_TURNSTILE_SECRET`.

- Modes de protection : `off`, `login`, `login+cli+setup`.
- Styles de widget : `managed`, `non-interactive`, `invisible` (suit `data-theme`).
- La connexion est en mode **fail-closed**. En cas d'auto-blocage ou de panne Cloudflare, désactivez Turnstile directement dans SQLite :

```bash
docker compose exec simplecms /usr/local/bin/simplecms turnstile disable
# Local binary:
./simplecms turnstile disable
```

## 7. Règles WAF, limitation de débit et cache

1. **Règle WAF personnalisée :** `URI Path starts with <VOTRE_SIMPLECMS_ADMIN_PATH>` -> **Managed Challenge** ou filtrage **Block** par IP.
2. **Rate Limiting Rule :** limitez `POST <ADMIN_PATH>/login` et `POST /api/cli` (par ex. 10 req/min par IP).
3. **Cache Rules :** mettez en cache `/static/*`, `/media/*` et `/og/*` (Edge TTL 1 mois) ; activez **Bypass Cache** sur `<ADMIN_PATH>*`, `/api/*` et `/setup*`.
4. **Purge Cache :** avec un jeton doté de `Cache Purge` et `cf_zone_id`, la publication purge automatiquement les URL modifiées et un bouton manuel existe dans `<ADMIN_PATH>/seo`.

## 8. Vérification Real IP, analytique et Prometheus

Le bloc `1. CLOUDFLARE_STATUS` sur `<ADMIN_PATH>/cloudflare` affiche :

- `VISIBLE_IP` : IP cliente lue depuis `CF-Connecting-IP` (`X-Forwarded-For` est ignoré en modes `proxy` et `tunnel`).
- `CF_RAY` et `CF_COUNTRY` : nœud edge et pays.
- `CF_IP_RANGES` : nombre de plages CIDR chargées et horodatage.

`GET /metrics` pour Prometheus n'est actif que si `SIMPLECMS_METRICS_TOKEN` est défini et renvoie `404` sinon.

## 9. Erreurs courantes Cloudflare

| Symptôme / Statut | Cause probable | Solution |
| :--- | :--- | :--- |
| **HTTP 521 (Web server is down)** | SimpleCMS/Caddy arrêté, `:443` fermé ou `DOCKER-USER` bloque CF | Vérifiez `docker compose ps`, le pare-feu et [deploy/cloudflare-ips.caddy](../../deploy/cloudflare-ips.caddy). |
| **HTTP 522 (Connection timed out)** | Pare-feu Cloud bloque l'entrée Cloudflare sur `:443` | Autorisez les CIDR CF sur TCP `443` ou passez à `--profile tunnel`. |
| **HTTP 525 / 526 (Erreur SSL)** | Mode `Full (strict)` avec `./certs/origin.pem` absent ou invalide | Vérifiez le certificat/clé Origin CA et le mode `Full (strict)`. |
| **HTTP 1020 / Access Denied** | Bloqué par une règle WAF Cloudflare ou Zero Trust | Inspectez **Security -> Events** dans Cloudflare Dashboard. |
| **Boucle de redirections (`ERR_TOO_MANY_REDIRECTS`)** | SSL réglé sur `Flexible` alors que Caddy redirige HTTP vers HTTPS | Passez SSL/TLS en mode **Full (strict)**. |
| **`VISIBLE_IP` affiche `172.18.x.x` ou `127.0.0.1`** | `X-Origin-Auth` absent/erroné ou pont Docker absent de `SIMPLECMS_TRUSTED_PROXIES` | Vérifiez `SIMPLECMS_ORIGIN_AUTH_TOKEN` et `SIMPLECMS_TRUSTED_PROXIES`. |
| **Déconnexion SSE toutes les ~100 s** | Expiration des flux inactifs côté proxy Cloudflare (~100 s) | Comportement normal ; `EventSource` se reconnecte automatiquement. |
