[English](../en/TROUBLESHOOTING.md) | [Русский](../ru/TROUBLESHOOTING.md) | [Français](../fr/TROUBLESHOOTING.md) | [Español](../es/TROUBLESHOOTING.md) | [Deutsch](../de/TROUBLESHOOTING.md) | [Українська](../uk/TROUBLESHOOTING.md) | [日本語](../ja/TROUBLESHOOTING.md)

# Guide de dépannage

Identifiez et corrigez rapidement les problèmes courants liés à l'installation, Docker, Cloudflare, l'interface, le SEO et les vérifications CI locales.

## 1. Assistant d'installation et authentification

- **Invalid CSRF token (`403`) sur `/setup` ou à la connexion :** vous avez ouvert le site en `http://` simple alors que `SIMPLECMS_SECURE_COOKIES=true`. Les navigateurs refusent les cookies `Secure` hors HTTPS. Réglez `SIMPLECMS_SECURE_COOKIES=false` pour les tests HTTP locaux ou passez en HTTPS via Caddy/Cloudflare.
- **`/setup` renvoie `404` :** l'installation est déjà finalisée (`settings.is_installed = "true"`). Modifiez vos réglages dans `<ADMIN_PATH>/settings`.
- **Bloqué par Cloudflare Turnstile :** si Cloudflare est inaccessible ou si les clés posent problème, désactivez Turnstile localement dans SQLite :

```bash
docker compose exec simplecms /usr/local/bin/simplecms turnstile disable
# Or with local binary:
./simplecms turnstile disable
```

## 2. Docker et Origin Lock

- **Les règles UFW semblent ignorées sur `:80` / `:443` / `:8080` :** Docker insère ses règles `NAT`/`FORWARD` avant la chaîne `INPUT` d'UFW. Utilisez `--profile tunnel` (zéro port publié) ou combinez pare-feu Cloud et `DOCKER-USER` (voir [Masquer l'IP d'origine](HIDE-ORIGIN-IP.md)).
- **Avertissement `SIMPLECMS_SECRET` absent dans l'admin Cloudflare :** définissez une clé aléatoire d'au moins 16 caractères dans `.env` pour chiffrer les jetons API en AES-256-GCM et stabiliser `X-Origin-Auth`.
- **Erreur de permissions d'écriture SQLite ou médias dans Docker :** le conteneur tourne en lecture seule sous un utilisateur non-root avec le volume `/data` (`simplecms_data`). Vérifiez les droits d'écriture de l'UID du conteneur en cas de bind mount.

## 3. Erreurs HTTP 5xx et Proxy Cloudflare

- **Boucle de redirections (`ERR_TOO_MANY_REDIRECTS`) :** le mode SSL/TLS Cloudflare est réglé sur `Flexible` alors que Caddy redirige HTTP->HTTPS. Passez SSL/TLS sur `Full (strict)`.
- **HTTP `521` ou `522` :** le pare-feu ou `DOCKER-USER` bloque les plages Cloudflare sur `:443`, ou `deploy/cloudflare-ips.caddy` est obsolète. Lancez `./scripts/update-cf-ips.sh` et vérifiez `docker compose ps`.
- **HTTP `525` ou `526` :** certificat/clé Origin CA absent ou invalide dans `./certs/origin.pem` et `./certs/origin.key` sous `Full (strict)`.
- **`VISIBLE_IP` affiche `127.0.0.1` ou `172.18.x.x` :** vérifiez que `Caddyfile.cloudflare` transmet `header_up X-Origin-Auth` identique à `SIMPLECMS_ORIGIN_AUTH_TOKEN` et que le sous-réseau Docker figure dans `SIMPLECMS_TRUSTED_PROXIES`.

## 4. Interface, fond génératif et SSE

- **Le fond génératif bascule sur `static` :** comportement normal lors de `prefers-reduced-motion: reduce`, `navigator.connection.saveData`, `hardwareConcurrency <= 2`, erreur Canvas 2D ou durée de trame moyenne > `24 ms`. Contrôlable via le HUD (`[BG: GEN|STATIC|OFF]`) ou CLI (`bg generative`).
- **Le journal SSE admin se coupe toutes les ~100 s derrière Cloudflare :** Cloudflare ferme les flux HTTP inactifs après ~100 secondes ; `EventSource` se reconnecte automatiquement.

- **Commentaires en attente ou formulaire invité absent :** avec `comments_premod_first_n > 0` ou `comments_guest_enabled=true`, approuvez-les dans `<ADMIN_PATH>/comments` ; les clés Turnstile sont requises pour les invités.
- **E-mails de notification non envoyés :** les hôtes SMTP locaux/privés sont bloqués pour protéger l'IP d'origine — utilisez un relais SMTP public (`SIMPLECMS_SMTP_HOST`) et `SIMPLECMS_SECRET`.

## 5. SEO, redirections et contrôles CI locaux

- **Une redirection est apparue après renommage d'article :** SimpleCMS crée automatiquement une `301` quand le `slug` d'un article publié change pour préserver le référencement ; gérez ces règles dans `<ADMIN_PATH>/seo` -> Redirections.
- **Échec de `./scripts/check-docs.sh` ou `./scripts/check-i18n.sh` :** enregistrez toujours les fichiers `.sh` en fins de ligne LF (`\n`) et lancez les contrôles avant de committer :

```bash
make scripts-check
make ci
```
