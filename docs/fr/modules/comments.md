[English](../../en/modules/comments.md) | [Русский](../../ru/modules/comments.md) | [Français](../../fr/modules/comments.md) | [Español](../../es/modules/comments.md) | [Deutsch](../../de/modules/comments.md) | [Українська](../../uk/modules/comments.md) | [日本語](../../ja/modules/comments.md)

# `comments` — Commentaires imbriqués et anti-spam (`comments`)

Fournit des fils de commentaires imbriqués pour les articles et projets avec nettoyage Markdown strict, prémodération, fenêtre d'édition, SSE en direct, anti-spam et signalements.

## 1. Fonctionnalités principales

- Affiche des fils imbriqués (`comments_max_depth`, défaut 3) avec pagination HTMX, tri et mises à jour temps réel via `/comments/sse`.
- Nettoie le Markdown inline avec Goldmark + Bluemonday (sans images ni HTML brut) et ajoute `rel="nofollow ugc noopener"`.
- Émet `comment.created` vers `notifications` et transmet les signalements à `moderation` ou à `comment_reports`.

## 2. Public cible

- Blogs communautaires et sites techniques nécessitant des discussions protégées contre le spam.

## 3. Activation et désactivation

- Inclus dans `community` et `full` ; requiert `core`, `rbac` et `accounts` (`moderation`, `notifications`, `constructs` en option).

```bash
go test -cover ./internal/comments/...
```

## 4. Paramètres

| Key | Values | Default | Notes |
| :--- | :--- | :--- | :--- |
| `comments_policy` | `all_registered` / `verified_only` / `disabled` | `all_registered` | Global policy |
| `comments_max_depth` | `1..6` | `3` | Reply nesting depth |
| `comments_edit_window_min` | `0..1440` | `15` | Author edit timeout (min) |
| `comments_max_length` | `50..10000` | `2000` | Max comment characters |
| `comments_premod_first_n` | `0..50` | `1` | Premoderate first N user comments |
| `comments_autohide_reports` | `0..100` | `3` | Auto-hide threshold |
| `comments_min_account_age_links_hours` | `0..720` | `24` | Min account age for links |
| `comments_guest_enabled` | `true` / `false` | `false` | Guest commenting (+Turnstile + pending) |
| `comments_max_links` | `0..20` | `2` | Links limit per comment |
| `comments_stop_words` | Comma-separated | `""` | Blocked substrings |

## 5. Variables d'environnement

| Variable | Default | Required | Notes |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_PRESET` | `blog` | No | `community` or `full` activates `comments` |

## 6. Permissions

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `comment.moderate` | `admin`, `moderator` | Access `/_sysadmin/comments`, approve/hide/delete comments, resolve local reports |

## 7. Routes HTTP

| Method | Path | Protection | Disabled |
| :--- | :--- | :--- | :--- |
| `GET` | `/comments`, `/comments/sse` | Public (`target_type`, `target_id`) | `404 Not Found` |
| `POST` | `/comments` | Rate limiter + CSRF + Auth or Guest Turnstile | `404 Not Found` |
| `POST` | `/comments/{id}/edit`, `delete`, `report` | Auth + CSRF + IDOR ownership check | `404 Not Found` |
| `GET/POST` | `/_sysadmin/comments*` | Admin Auth + CSRF + `comment.moderate` / `core.settings` | `404 Not Found` |
| `GET` | `/_sysadmin/comments/export.json` | Admin Auth + `analytics.read` | `404 Not Found` |

## 8. Confidentialité et IP

- Aucune IP brute n'est stockée ; seules des empreintes salées sont utilisées pour la limitation de débit.
- Les pages publiques conservent une URL canonique propre sans `Comment` JSON-LD.

## 9. Scénarios courants

- Un lecteur publie un commentaire -> mis en file `pending` si `comments_premod_first_n > 0` -> approuvé dans `/_sysadmin/comments`.

## 10. Dépannage

- **Commentaires invités refusés :** vérifiez `comments_guest_enabled = true` et la configuration Turnstile.
- **404 à l'édition :** la fenêtre d'édition est expirée ou l'utilisateur n'est pas l'auteur.

## 11. Cycle de vie des données à la désactivation

- Désactiver `comments` renvoie `404` tout en préservant les tables SQLite.

## 12. Modules associés

- [`accounts`](accounts.md) | [`rbac`](rbac.md) | [`moderation`](moderation.md) | [`notifications`](notifications.md)
- [`ACCOUNTS.md`](../ACCOUNTS.md) | [`EVENTS.md`](../EVENTS.md)
