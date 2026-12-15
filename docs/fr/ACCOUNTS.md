[English](../en/ACCOUNTS.md) | [Русский](../ru/ACCOUNTS.md) | [Français](../fr/ACCOUNTS.md) | [Español](../es/ACCOUNTS.md) | [Deutsch](../de/ACCOUNTS.md) | [Українська](../uk/ACCOUNTS.md) | [日本語](../ja/ACCOUNTS.md)

# Comptes, auteurs et flux de modération

Ce guide décrit les rôles (`reader`, `author`, `maintainer`, `moderator`, `admin`), comment devenir auteur et comment examiner les soumissions.

## 1. Rôles et séparation des droits

- **`reader` :** Gère `/me` et peut signaler du contenu (`POST /reports`), sans accès à `<ADMIN_PATH>`.
- **`author` :** Détient `post.submit` / `project.submit`. Rédige dans `/me` et soumet à la file sans publication directe.
- **`maintainer` :** Auteur de confiance disposant de `*.publish_direct`.
- **`moderator` :** Détient `moderation.review` sur `/_sysadmin/moderation` uniquement (`403` sur rôles, paramètres, modules et utilisateurs).

## 2. Comment devenir auteur

1. Demandez une invitation liée au rôle `author` ou inscrivez-vous lorsque `registration_mode = open`.
2. Sauvegardez vos 8 codes de récupération affichés une seule fois après `/register` et ouvrez `/me`.
3. Créez un brouillon dans `/me/posts/new` (ou `/me/projects/new` si `constructs` est actif).
4. Vérifiez l'aperçu Markdown, complétez le SEO simplifié et cliquez sur **Soumettre**.
5. Suivez les retours dans `/me`. Modifier un article déjà publié crée une révision en attente sans affecter la page publique avant validation.

```bash
# Assign author role via SQLite/UI or invite flow, then verify permissions
go test ./internal/rbac/...
```

## 3. Comment examiner les demandes

1. Connectez-vous sur `<ADMIN_PATH>/login` en tant que `moderator` ou `admin`.
2. Filtrez la file ou utilisez les raccourcis (`j`/`k`, `a`, `c`, `r`, `?`).
3. Vérifiez les alertes automatiques et le diff ligne par ligne pour les révisions.
4. Approuvez, demandez des modifications (commentaire requis) ou rejetez (motif requis).
5. Traitez l'onglet **Signalements** avec journal d'audit et bouton d'annulation instantanée.

## 4. Documentation associée

- [Module `moderation`](modules/moderation.md) | [Module `accounts`](modules/accounts.md) | [Module `rbac`](modules/rbac.md) | [Module `comments`](modules/comments.md) | [Module `reactions`](modules/reactions.md) | [Module `notifications`](modules/notifications.md)
- [Sécurité et confidentialité](SECURITY.md) | [Configuration](CONFIGURATION.md)
