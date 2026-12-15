[English](../../en/modules/notifications.md) | [Русский](../../ru/modules/notifications.md) | [Français](../../fr/modules/notifications.md) | [Español](../../es/modules/notifications.md) | [Deutsch](../../de/modules/notifications.md) | [Українська](../../uk/modules/notifications.md) | [日本語](../../ja/modules/notifications.md)

# `notifications` — Notifications in-app et SMTP externe (`notifications`)

Fournit le badge SSE en direct, la boîte `/me/notifications`, l'agrégation des réactions, le plafond de rétention et les e-mails localisés via SMTP externe uniquement.

## 1. Fonctionnalités principales

- Écoute `comment.created`, `reaction.added`, `post.published` et les décisions de modération.
- Agrège les réactions répétées non lues avec pluriels localisés (`notif.and_more`) et applique `notifications_max_per_user`.
- Met à jour le badge HUD en direct via `/me/notifications/sse`.

## 2. Public cible

- Sites interactifs souhaitant notifier auteurs et abonnés sans exposer l'IP d'origine.

## 3. Activation et désactivation

- Inclus dans `community` et `full` ; requiert `core` et `accounts`.

```bash
go test -cover ./internal/notifications/...
```

## 4. Paramètres

| Key | Values | Default | Notes |
| :--- | :--- | :--- | :--- |
| `notifications_max_per_user` | `10..2000` | `200` | Max notifications retained per account |
| `notifications_email_enabled` | `true` / `false` | `false` | Allows opt-in email notifications when external SMTP is validated |

## 5. Variables d'environnement

| Variable | Default | Required | Notes |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_SMTP_HOST` | `""` | No | Must be a public external SMTP relay (`localhost`/private IPs blocked) |
| `SIMPLECMS_SMTP_PORT` | `587` | No | Relay TCP port |
| `SIMPLECMS_SMTP_USER` | `""` | No | Relay username |
| `SIMPLECMS_SMTP_PASS` | `""` | No | Relay secret/password |
| `SIMPLECMS_SMTP_FROM` | `""` | No | Sender address |

## 6. Permissions

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| Authenticated session | Any active account | Manage own `/me/notifications` inbox and preferences (IDOR-isolated) |

## 7. Routes HTTP

| Method | Path | Protection | Disabled |
| :--- | :--- | :--- | :--- |
| `GET` | `/me/notifications`, `/me/notifications/sse` | Authenticated user session (IDOR-scoped) | `404 Not Found` |
| `POST` | `/me/notifications/{id}/read`, `read-all`, `prefs` | Authenticated user session + CSRF + Rate limiter | `404 Not Found` |

## 8. Confidentialité et IP

- **Aucun envoi direct depuis le VPS :** les hôtes SMTP locaux ou privés sont rejetés par `ValidateRelayConfig`.
- **Aucune fuite d'URL interne :** le préfixe admin caché et les hôtes privés ne figurent jamais dans les e-mails.

## 9. Scénarios courants

- `reader` commente l'article de `author` -> la cloche HUD se met à jour en SSE -> `author` consulte `/me/notifications`.

## 10. Dépannage

- **E-mails non envoyés :** vérifiez que `SIMPLECMS_SMTP_HOST` pointe vers un relais public externe et que `SIMPLECMS_SECRET` est configuré.

## 11. Cycle de vie des données à la désactivation

- Désactiver `notifications` masque la cloche, arrête les écouteurs et renvoie `404` tout en conservant la base.

## 12. Modules associés

- [`accounts`](accounts.md) | [`comments`](comments.md) | [`reactions`](reactions.md) | [`moderation`](moderation.md)
- [`EVENTS.md`](../EVENTS.md) | [`TROUBLESHOOTING.md`](../TROUBLESHOOTING.md)
