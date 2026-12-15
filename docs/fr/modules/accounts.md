[English](../../en/modules/accounts.md) | [Русский](../../ru/modules/accounts.md) | [Français](../../fr/modules/accounts.md) | [Español](../../es/modules/accounts.md) | [Deutsch](../../de/modules/accounts.md) | [Українська](../../uk/modules/accounts.md) | [日本語](../../ja/modules/accounts.md)

# `accounts` — Comptes et portail utilisateur (`accounts`)

Ajoute l’inscription configurable (`closed`, `invite`, `open`), des sessions distinctes (`simplecms_user_session`), le portail `/me`, des codes de récupération uniques et l’export/suppression JSON.

## 1. Ce que fait le module

- Ajoute l’inscription configurable (`closed`, `invite`, `open`), des sessions distinctes (`simplecms_user_session`), le portail `/me`, des codes de récupération uniques et l’export/suppression JSON.
- Étend `users` sans perturber l’administrateur initial, réutilise le tramage Floyd-Steinberg pour les avatars, applique une limitation double avec délai progressif et expose des slots de modèle.

## 2. À qui il est destiné

- Communautés, blogs multi-auteurs et plateformes sur invitation.

## 3. Activation et désactivation

- Activé dans `community` et `full` ; dépend de `core` et `rbac`.

```bash
go test -v ./internal/accounts/...
```

## 4. Paramètres

| Key | Allowed Values | Default | Description |
| :--- | :--- | :--- | :--- |
| `registration_mode` | `closed`, `invite`, `open` | `closed` | Public sign-up mode |
| `smtp_enabled` | `true` / `false` | `false` | Enables outbound email via external SMTP relay |
| `smtp_host` | External hostname | `""` | External SMTP relay host (loopback/private blocked) |
| `smtp_port` | `1..65535` | `587` | External SMTP relay TCP port |
| `smtp_user` | String | `""` | External SMTP authentication username |
| `smtp_pass_enc` | Vault encrypted string | `""` | External SMTP password encrypted with `SIMPLECMS_SECRET` |
| `smtp_from` | Email address | `""` | Sender envelope `From` header |

## 5. Variables d'environnement

| Variable | Default | Required | Description |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_SMTP_HOST` | `""` | No | External SMTP relay host |
| `SIMPLECMS_SMTP_PORT` | `587` | No | External SMTP relay port |
| `SIMPLECMS_SMTP_USER` | `""` | No | External SMTP username |
| `SIMPLECMS_SMTP_PASS` | `""` | No | External SMTP password |
| `SIMPLECMS_SMTP_FROM` | `""` | No | Sender address for relay delivery |

## 6. Permissions

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `user.manage` | `admin` | Manage user statuses, registration mode, invites, and SMTP relay settings |

## 7. Routes

| Method | Path | Auth / Permission | Behavior When Disabled |
| :--- | :--- | :--- | :--- |
| `GET/POST` | `/login`, `/register`, `/recover` | Public (`noindex`, CSRF, rate-limited) | Plain `404 Not Found` |
| `GET/POST` | `/me`, `/me/*` | User session (`simplecms_user_session`) + CSRF | Plain `404 Not Found` |
| `GET` | `/u/{username}` | Public (only when `public_profile=true`) | Plain `404 Not Found` |
| `GET/POST` | `/_sysadmin/users`, `/_sysadmin/invites/*` | Admin + CSRF + `user.manage` | Plain `404 Not Found` |

## 8. Confidentialité et IP

- Le cookie `simplecms_user_session` (`SameSite=Lax`) est totalement isolé de `<ADMIN_PATH>`.
- Seul un hash SHA-256 quotidien de l’IP est utilisé en mémoire pour la limitation ; `last_seen_at` est arrondi à l’heure.
- L’e-mail optionnel est chiffré par le coffre (`SIMPLECMS_SECRET`) et le SMTP exige un relais externe.

## 9. Scénarios courants

1. Activez `registration_mode = invite` sous `/_sysadmin/users` et générez un code.
2. Inscrivez-vous sur `/register`, conservez vos 8 codes de récupération puis gérez vos sessions dans `/me`.

## 10. Dépannage

- **Code refusé :** chaque invitation est à usage unique.
- **Relais SMTP bloqué :** les hôtes locaux sont refusés pour ne pas divulguer l’IP d’origine.

## 11. Cycle de vie des données à la désactivation ou suppression

Désactiver `accounts` renvoie `404 Not Found` sur toutes ses routes tout en conservant les comptes et articles dans SQLite.

## 12. Modules associés

- [`rbac`](rbac.md)
- [`moderation`](moderation.md)
- [`core`](core.md)
- [SECURITY.md](../SECURITY.md) | [ACCOUNTS.md](../ACCOUNTS.md) | [CONFIGURATION.md](../CONFIGURATION.md)
