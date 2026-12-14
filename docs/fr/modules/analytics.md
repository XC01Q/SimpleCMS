[English](../../en/modules/analytics.md) | [Русский](../../ru/modules/analytics.md) | [Français](../../fr/modules/analytics.md) | [Español](../../es/modules/analytics.md) | [Deutsch](../../de/modules/analytics.md) | [Українська](../../uk/modules/analytics.md) | [日本語](../../ja/modules/analytics.md)

# `analytics` — Analytique respectueuse de la vie privée

Collecte les vues sans cookie via un hachage SHA-256 quotidien sur canal Go asynchrone et génère des graphiques SVG sans jamais stocker d'IP brute.

## 1. Ce que fait le module

- Collecte les vues sans cookie via un hachage SHA-256 quotidien sur canal Go asynchrone et génère des graphiques SVG sans jamais stocker d'IP brute.
- Implémente le contrat `module.Module` sous `internal/modules/analytics` sans importer directement d'autres modules.

## 2. À qui il est destiné

- Administrateurs et éditeurs utilisant les préréglages ou la gestion granulaire dans `/_sysadmin/modules`.

## 3. Activation et désactivation

- S'active ou se désactive via `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` ou `SIMPLECMS_MODULES` (`core` reste toujours actif).

```bash
sqlite3 ./data/simplecms.db "SELECT COUNT(*) FROM pageviews;"
```

## 4. Paramètres

| Clé | Valeurs | Défaut | Description |
| :--- | :--- | :--- | :--- |
| `feature_analytics` | `true` / `false` | `true` | Enables async pageview collection & SVG charts |

## 5. Variables d'environnement

| Variable | Défaut | Requis | Description |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_METRICS_TOKEN` | `""` | No | Optional Bearer token for `/metrics` |

## 6. Permissions

| Permission | Rôles | Portée |
| :--- | :--- | :--- |
| `analytics.read` | Admin | View aggregated traffic charts and active readers |

## 7. Routes

| Méthode | Chemin | Accès | Comportement si désactivé |
| :--- | :--- | :--- | :--- |
| Middleware | All public `GET` routes | Automatic | Skips collection cleanly |

## 8. Confidentialité et IP

- Aucun cookie de suivi public.
- Aucune adresse IP brute conservée.
- Requêtes sortantes avec délais courts, redirections coupées et `User-Agent` neutre.

## 9. Scénarios courants

1. Appliquez un profil (`minimal`, `blog`, `community`, `full`) depuis `/_sysadmin/modules`.
2. Vérifiez que la désactivation renvoie `404 Not Found` sans perte de données.

## 10. Dépannage

- **Erreur `404 Not Found` :** vérifiez que `analytics` est activé dans `/_sysadmin/modules` ou `SIMPLECMS_MODULES`.

## 11. Cycle de vie des données à la désactivation ou suppression

La désactivation de `analytics` masque la navigation et arrête ses tâches de fond tout en conservant intactes les tables SQLite.

## 12. Modules associés

Modules liés :

- [`core`](core.md)
- [`cloudflare`](cloudflare.md)
- [`datalogs`](datalogs.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
