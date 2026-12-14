[English](../../en/modules/background.md) | [Русский](../../ru/modules/background.md) | [Français](../../fr/modules/background.md) | [Español](../../es/modules/background.md) | [Deutsch](../../de/modules/background.md) | [Українська](../../uk/modules/background.md) | [日本語](../../ja/modules/background.md)

# `background` — Arrière-plan génératif

Diffuse l'animation Canvas 2D (`web/static/js/background.js`) avec limitation adaptative des FPS, respect de `prefers-reduced-motion` et repli statique.

## 1. Ce que fait le module

- Diffuse l'animation Canvas 2D (`web/static/js/background.js`) avec limitation adaptative des FPS, respect de `prefers-reduced-motion` et repli statique.
- Implémente le contrat `module.Module` sous `internal/modules/background` sans importer directement d'autres modules.

## 2. À qui il est destiné

- Administrateurs et éditeurs utilisant les préréglages ou la gestion granulaire dans `/_sysadmin/modules`.

## 3. Activation et désactivation

- S'active ou se désactive via `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` ou `SIMPLECMS_MODULES` (`core` reste toujours actif).

```bash
curl -I http://127.0.0.1:8080/static/js/background.js
```

## 4. Paramètres

| Clé | Valeurs | Défaut | Description |
| :--- | :--- | :--- | :--- |
| `default_background` | `generative`, `static`, `off` | `static` (`generative` in `full`) | Background rendering mode |

## 5. Variables d'environnement

| Variable | Défaut | Requis | Description |
| :--- | :--- | :--- | :--- |
| — | — | — | None |

## 6. Permissions

| Permission | Rôles | Portée |
| :--- | :--- | :--- |
| `background.manage` | Admin | Configure default background rendering mode |

## 7. Routes

| Méthode | Chemin | Accès | Comportement si désactivé |
| :--- | :--- | :--- | :--- |
| `GET` | `/static/js/background.js` | Public static asset | Plain `404 Not Found` |

## 8. Confidentialité et IP

- Aucun cookie de suivi public.
- Aucune adresse IP brute conservée.
- Requêtes sortantes avec délais courts, redirections coupées et `User-Agent` neutre.

## 9. Scénarios courants

1. Appliquez un profil (`minimal`, `blog`, `community`, `full`) depuis `/_sysadmin/modules`.
2. Vérifiez que la désactivation renvoie `404 Not Found` sans perte de données.

## 10. Dépannage

- **Erreur `404 Not Found` :** vérifiez que `background` est activé dans `/_sysadmin/modules` ou `SIMPLECMS_MODULES`.

## 11. Cycle de vie des données à la désactivation ou suppression

La désactivation de `background` masque la navigation et arrête ses tâches de fond tout en conservant intactes les tables SQLite.

## 12. Modules associés

Modules liés :

- [`core`](core.md)
- [`datalogs`](datalogs.md)
- [`constructs`](constructs.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
