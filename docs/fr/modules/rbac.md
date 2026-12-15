[English](../../en/modules/rbac.md) | [Русский](../../ru/modules/rbac.md) | [Français](../../fr/modules/rbac.md) | [Español](../../es/modules/rbac.md) | [Deutsch](../../de/modules/rbac.md) | [Українська](../../uk/modules/rbac.md) | [日本語](../../ja/modules/rbac.md)

# `rbac` — Contrôle d’accès basé sur les rôles (`rbac`)

Fournit un RBAC multi-rôles (`reader`, `author`, `maintainer`, `moderator`, `admin`), la fonction unifiée `can(ctx, user, perm, res)` et une protection contre l’auto-verrouillage.

## 1. Ce que fait le module

- Fournit un RBAC multi-rôles (`reader`, `author`, `maintainer`, `moderator`, `admin`), la fonction unifiée `can(ctx, user, perm, res)` et une protection contre l’auto-verrouillage.
- Gère `roles`, `permissions`, `role_permissions` et `user_roles` dans SQLite, préserve les administrateurs existants et interdit toute vérification directe du nom de rôle.

## 2. À qui il est destiné

- Opérateurs gérant des équipes rédactionnelles, des modérateurs et des rôles sur mesure.

## 3. Activation et désactivation

- Activé par défaut dans `community` et `full`, ou configurable dans `/_sysadmin/modules` et `SIMPLECMS_MODULES`. Dépend de `core`.

```bash
go test -v ./internal/rbac/...
```

## 4. Paramètres

| Key | Allowed Values | Default | Description |
| :--- | :--- | :--- | :--- |
| — | — | — | Configured via roles & permissions UI at `/_sysadmin/roles` |

## 5. Variables d'environnement

| Variable | Default | Required | Description |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_PRESET` | `blog` | No | Set `community` or `full` to enable `rbac` by preset |

## 6. Permissions

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `role.manage` | `admin` | Create/edit/delete roles and assign or revoke user roles |

## 7. Routes

| Method | Path | Auth / Permission | Behavior When Disabled |
| :--- | :--- | :--- | :--- |
| `GET` | `/_sysadmin/roles` | Admin + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/create` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/{name}/update` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/{name}/delete` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/assign` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/revoke` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |

## 8. Confidentialité et IP

- Aucun cookie ni adresse IP enregistrée.
- Chaque modification est tracée dans `audit_log`.

## 9. Scénarios courants

1. Passez au profil `community` et créez un rôle dans `/_sysadmin/roles`.
2. Attribuez plusieurs rôles à un compte pour cumuler leurs permissions.

## 10. Dépannage

- **Blocage de sécurité :** SimpleCMS empêche de retirer le dernier accès `role.manage` actif.

## 11. Cycle de vie des données à la désactivation ou suppression

Désactiver `rbac` renvoie `404` sur `/_sysadmin/roles` tout en préservant l’ensemble des tables SQLite.

## 12. Modules associés

- [`accounts`](accounts.md)
- [`core`](core.md)
- [SECURITY.md](../SECURITY.md) | [MODULES.md](../MODULES.md)
