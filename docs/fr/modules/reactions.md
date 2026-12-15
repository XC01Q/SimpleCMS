[English](../../en/modules/reactions.md) | [Русский](../../ru/modules/reactions.md) | [Français](../../fr/modules/reactions.md) | [Español](../../es/modules/reactions.md) | [Deutsch](../../de/modules/reactions.md) | [Українська](../../uk/modules/reactions.md) | [日本語](../../ja/modules/reactions.md)

# `reactions` — Réactions, favoris et abonnements (`reactions`)

Ajoute des réactions atomiques, des favoris enregistrés dans `/me` et des abonnements aux auteurs ou articles.

## 1. Fonctionnalités principales

- Garantit un vote unique par utilisateur et cible via transaction SQLite atomique.
- Permet aux membres d'ajouter des favoris dans `/me` et de s'abonner aux auteurs.
- Affiche les compteurs en lecture seule sans cookies aux visiteurs anonymes.

## 2. Public cible

- Sites souhaitant des réactions légères, favoris et abonnements.

## 3. Activation et désactivation

- Inclus dans `community` et `full` ; requiert `core` et `accounts`.

```bash
go test -cover ./internal/reactions/...
```

## 4. Paramètres

| Key | Values | Default | Notes |
| :--- | :--- | :--- | :--- |
| `reactions_allowed_kinds` | CSV of kinds | `like,heart,fire,rocket,eyes` | Enabled reaction pills |
| `reactions_enable_dislike` | `true` / `false` | `false` | Adds optional `dislike` button |

## 5. Variables d'environnement

| Variable | Default | Required | Notes |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_PRESET` | `blog` | No | `community` or `full` activates `reactions` |

## 6. Permissions

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `core.admin` | `admin` | Access `/_sysadmin/reactions` and configure allowed reaction types |
| `analytics.read` | `admin` | Export `/_sysadmin/reactions/export.json` |

## 7. Routes HTTP

| Method | Path | Protection | Disabled |
| :--- | :--- | :--- | :--- |
| `POST` | `/reactions/toggle`, `/bookmarks/toggle`, `/subscriptions/toggle` | User Auth + CSRF + Rate limiter | `404 Not Found` |
| `GET/POST` | `/_sysadmin/reactions*` | Admin Auth + CSRF | `404 Not Found` |

## 8. Confidentialité et IP

- Enregistre uniquement l'ID utilisateur des membres connectés, sans trace IP ni animation si `prefers-reduced-motion` est actif.

## 9. Scénarios courants

- Un lecteur clique sur une réaction HTMX -> `ToggleReaction` met à jour le compteur atomiquement et émet `reaction.added`.

## 10. Dépannage

- **Les visiteurs anonymes ne peuvent pas voter :** une session `/login` est requise (`401`).

## 11. Cycle de vie des données à la désactivation

- Désactiver `reactions` renvoie `404` et conserve toutes les données en base.

## 12. Modules associés

- [`accounts`](accounts.md) | [`comments`](comments.md) | [`notifications`](notifications.md)
