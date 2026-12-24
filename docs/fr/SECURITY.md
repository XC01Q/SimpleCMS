[English](../en/SECURITY.md) | [Русский](../ru/SECURITY.md) | [Français](../fr/SECURITY.md) | [Español](../es/SECURITY.md) | [Deutsch](../de/SECURITY.md) | [Українська](../uk/SECURITY.md) | [日本語](../ja/SECURITY.md)

# Modèle de sécurité, sessions, RBAC et vie privée

SimpleCMS sépare hermétiquement les sessions publiques des sessions d’administration, applique un contrôle RBAC unifié et protège l’IP d’origine.

## 1. Double isolation des sessions et chemin d’administration masqué

- **Session admin (`simplecms_session`) :** `HttpOnly`, `SameSite=Strict`, réservée à `<ADMIN_PATH>`.
- **Session utilisateur (`simplecms_user_session`) :** `HttpOnly`, `SameSite=Lax`, signée par un secret distinct ; n’ouvre jamais `<ADMIN_PATH>`.
- **Zéro fuite :** `/login`, `/register` et `/me` ne divulguent ni ne redirigent vers `SIMPLECMS_ADMIN_PATH`.

## 2. Application du RBAC et anti-verrouillage

- Toute autorisation passe par `rbac.Service.Can(...)` et `{{if can ...}}` (vérifié par test AST).
- Impossible de supprimer la dernière permission active `role.manage` (`ErrSelfLockout`).

## 3. Mots de passe, limitation de débit, coffre et récupération

- Mots de passe Argon2id (>= 10 caractères + liste noire de mots de passe courants).
- Limitation par hash IP quotidien et par compte avec délai progressif + Turnstile.
- E-mails optionnels chiffrés AES-256-GCM ; codes de récupération à usage unique.

## 4. OPSEC SMTP externe et portabilité des données

- Relais SMTP externe obligatoire (hôtes locaux bloqués).
- `/me/export` produit un JSON sans secrets ; `/me/delete` efface le compte proprement.

## 5. Modèle de menaces et responsabilités de l’opérateur

| Menace / actif | Protégé par SimpleCMS | Responsabilité restante de l’opérateur |
| :--- | :--- | :--- |
| Force brute et prise de contrôle | Argon2id, liste noire, double limitation de débit, Turnstile fail-closed, cookies `HttpOnly` signés | Définir des mots de passe forts (`>= 10` car.), activer HTTPS et `SIMPLECMS_SECURE_COOKIES=true` |
| XSS, CSRF, SQLi, IDOR, redirection | Requêtes SQLite paramétrées, `bluemonday`, CSP `script-src 'self'`, jetons CSRF, RBAC `Can(...)` | Conserver les middlewares de sécurité et vérifier tout module tiers selon `CONTRIBUTING.md` |
| Découverte de l’IP d’origine | Origin Lock `X-Origin-Auth`, Tunnel sans port ouvert, en-têtes neutralisés, zéro IP brute, relais SMTP | Basculer le DNS sur Cloudflare avant le démarrage, filtrer `:80/:443` via `DOCKER-USER` ([Hide Origin IP](HIDE-ORIGIN-IP.md)) |
| Fuite de secrets et sauvegardes | Coffre chiffré (`SIMPLECMS_SECRET`), `/me/export` et SSE expurgés, télémétrie anonyme | Protéger `SIMPLECMS_SECRET`, chiffrer les sauvegardes distantes, signaler les failles via [SECURITY.md](../../SECURITY.md) |

```bash
go test -v ./internal/rbac ./internal/accounts
go test -v ./internal/server -run TestAccountsRBACFullLifecycleE2E
```
