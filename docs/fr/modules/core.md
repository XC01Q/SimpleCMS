[English](../../en/modules/core.md) | [Русский](../../ru/modules/core.md) | [Français](../../fr/modules/core.md) | [Español](../../es/modules/core.md) | [Deutsch](../../de/modules/core.md) | [Українська](../../uk/modules/core.md) | [日本語](../../ja/modules/core.md)

# `core` — Noyau du nœud

Fournit le démarrage HTTP, l'assistant `/setup`, l'authentification Argon2id, les médias, les sauvegardes `.zip`/`.md`, la CLI `/api/cli`, la télémétrie SSE et `/_sysadmin/modules`.

## 1. Ce que fait le module

- Fournit le démarrage HTTP, l'assistant `/setup`, l'authentification Argon2id, les médias, les sauvegardes `.zip`/`.md`, la CLI `/api/cli`, la télémétrie SSE et `/_sysadmin/modules`.
- Implémente le contrat `module.Module` sous `internal/modules/core` sans importer directement d'autres modules.

## 2. À qui il est destiné

- Administrateurs et éditeurs utilisant les préréglages ou la gestion granulaire dans `/_sysadmin/modules`.

## 3. Activation et désactivation

- S'active ou se désactive via `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` ou `SIMPLECMS_MODULES` (`core` reste toujours actif).

```bash
curl -fsS http://127.0.0.1:8080/api/health
```

## 4. Paramètres

| Clé | Valeurs | Défaut | Description |
| :--- | :--- | :--- | :--- |
| `site_name` | String | `SimpleCMS` | Site title |
| `site_domain` | String | `""` | Primary domain |
| `default_theme` | `gnome-dark`, `blueprint-cyan`, `gits-phosphor`, `dedsec-crimson`, `night-city` | `gnome-dark` | Default UI theme |
| `default_animations` | `on`, `off` | `on` | UI transition toggle |

## 5. Variables d'environnement

| Variable | Défaut | Requis | Description |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_ADDR` | `:8080` | No | HTTP listen address |
| `SIMPLECMS_ADMIN_PATH` | `/_sysadmin` | No | Customizable admin prefix |
| `SIMPLECMS_DB` | `./data/simplecms.db` | No | SQLite database path |
| `SIMPLECMS_SECRET` | `""` | No | Secret for signing & encryption |

## 6. Permissions

| Permission | Rôles | Portée |
| :--- | :--- | :--- |
| `core.admin` | Admin | Access admin console and module manager |
| `core.settings` | Admin | Update core settings and apply presets |
| `core.media` | Admin | Upload and delete media assets |
| `core.backup` | Admin | Export `.zip` SQLite backups and `.md` archives |

## 7. Routes

| Méthode | Chemin | Accès | Comportement si désactivé |
| :--- | :--- | :--- | :--- |
| `GET` | `/` | Public | Always enabled (`core`) |
| `GET/POST` | `/setup` | Pre-install only | `404 Not Found` once installed |
| `POST` | `/api/cli` | Rate-limited public CLI | Always enabled (`core`) |
| `GET` | `/_sysadmin/modules` | Admin + Auth | Always enabled (`core`) |
| `GET` | `/_sysadmin/backup.zip` | Admin + Auth | Always enabled (`core`) |

## 8. Confidentialité et IP

- Aucun cookie de suivi public.
- Aucune adresse IP brute conservée.
- Requêtes sortantes avec délais courts, redirections coupées et `User-Agent` neutre.

## 9. Scénarios courants

1. Appliquez un profil (`minimal`, `blog`, `community`, `full`) depuis `/_sysadmin/modules`.
2. Vérifiez que la désactivation renvoie `404 Not Found` sans perte de données.

## 10. Dépannage

- **Erreur `404 Not Found` :** vérifiez que `core` est activé dans `/_sysadmin/modules` ou `SIMPLECMS_MODULES`.

## 11. Cycle de vie des données à la désactivation ou suppression

La désactivation de `core` masque la navigation et arrête ses tâches de fond tout en conservant intactes les tables SQLite.

## 12. Modules associés

Modules liés :

- [`datalogs`](datalogs.md)
- [`background`](background.md)
- [`cloudflare`](cloudflare.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
