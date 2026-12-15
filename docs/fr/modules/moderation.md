[English](../../en/modules/moderation.md) | [Русский](../../ru/modules/moderation.md) | [Français](../../fr/modules/moderation.md) | [Español](../../es/modules/moderation.md) | [Deutsch](../../de/modules/moderation.md) | [Українська](../../uk/modules/moderation.md) | [日本語](../../ja/modules/moderation.md)

# `moderation` — Modération de contenu et file d'attente (`moderation`)

Fournit un flux de révision avant publication (`draft -> pending -> changes_requested | rejected | published`), l'espace auteur `/me`, les contrôles automatiques, les signalements et les actions réversibles.

## 1. Ce que fait le module

- Étend `posts` et `constructs` sans perte de données (`moderation_status`, `publish_status`, `moderator_verified`, `author_id`).
- Offre aux auteurs des éditeurs `/me/posts/*` et `/me/projects/*` avec aperçu HTMX sans contournement de `post.publish_direct`.
- Place les modifications d'articles déjà publiés dans `moderation_submissions` tout en gardant la version publique active jusqu'à validation.

## 2. Public cible

- Sites communautaires et blogs multi-auteurs dotés des rôles `author`, `moderator` et `admin`.

## 3. Activation et désactivation

- Actif dans `community` et `full` ; requiert `core`, `rbac`, `accounts` et `datalogs` (`constructs` et `notifications` optionnels).

```bash
go test -cover ./internal/moderation/...
```

## 4. Paramètres

| Clé | Valeurs | Défaut | Description |
| :--- | :--- | :--- | :--- |
| `mod_auto_trust_enabled` | `true` / `false` | `false` | Promotion automatique vers `maintainer` après N approbations |
| `mod_auto_trust_threshold` | `1..1000` | `5` | Seuil de publications approuvées |
| `mod_max_links` | `0..500` | `10` | Limite de liens avant alerte `too_many_links` |
| `mod_stop_words` | Liste CSV | `""` | Mots interdits inspectés avant la file |
| `mod_show_verified_badge` | `true` / `false` | `true` | Affiche le badge vérifié sur les pages publiques |
| `mod_max_image_kb` | `64..10240` | `5120` | Taille maximale autorisée par image (Ko) |

## 5. Variables d'environnement

| Variable | Défaut | Requise | Description |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_PRESET` | `blog` | Non | `community` ou `full` active `moderation` automatiquement |

## 6. Permissions

| Permission | Rôles | Portée |
| :--- | :--- | :--- |
| `moderation.review` | `moderator`, `admin` | File `/_sysadmin/moderation`, diffs et signalements |

## 7. Routes

| Méthode | Chemin | Auth / Permission | Comportement si désactivé |
| :--- | :--- | :--- | :--- |
| `GET/POST` | `/me/posts/*`, `/me/projects/*` | Session utilisateur (`*.submit` + IDOR) | `404 Not Found` uniforme |
| `POST` | `/reports` | Utilisateur connecté + CSRF | `404 Not Found` uniforme |
| `GET/POST` | `/_sysadmin/moderation*` | Session admin (`moderation.review`) | `404 Not Found` uniforme |
| `POST` | `/_sysadmin/moderation/settings` | Session admin (`core.settings`) | `404 Not Found` uniforme |

## 8. Confidentialité et IP

- Aucune IP brute enregistrée ; aperçus non publiés protégés par `X-Robots-Tag: noindex, nofollow`.
- Les sondes `constructs` ignorent les projets non publiés.

## 9. Scénarios courants

1. Un auteur rédige un brouillon dans `/me/posts/new` et clique sur **Soumettre**.
2. Un modérateur inspecte les alertes et le diff dans `/_sysadmin/moderation`, puis approuve ou demande des modifications.
3. Les signalements `POST /reports` permettent des actions réversibles depuis l'instantané JSON.

## 10. Dépannage

- **Absence de « Mes projets » dans `/me` :** vérifiez l'activation du module `constructs`.
- **Erreur 403 en publication directe :** utilisez l'envoi en file ou activez `mod_auto_trust_enabled`.

## 11. Cycle de vie des données à la désactivation

Les tables SQLite `moderation_*` restent intactes lorsque les routes renvoient `404 Not Found`.

## 12. Modules associés

- [`accounts`](accounts.md) | [`rbac`](rbac.md) | [`datalogs`](datalogs.md) | [`constructs`](constructs.md)
- [ACCOUNTS.md](../ACCOUNTS.md) | [EVENTS.md](../EVENTS.md)
