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

```bash
go test -v ./internal/rbac ./internal/accounts
go test -v ./internal/server -run TestAccountsRBACFullLifecycleE2E
```
