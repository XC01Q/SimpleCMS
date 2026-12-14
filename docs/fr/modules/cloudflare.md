[English](../../en/modules/cloudflare.md) | [Русский](../../ru/modules/cloudflare.md) | [Français](../../fr/modules/cloudflare.md) | [Español](../../es/modules/cloudflare.md) | [Deutsch](../../de/modules/cloudflare.md) | [Українська](../../uk/modules/cloudflare.md) | [日本語](../../ja/modules/cloudflare.md)

# `cloudflare` — Intégration Cloudflare

Gère Cloudflare Tunnel/Proxy Origin Lock (`X-Origin-Auth`), la vérification Turnstile, l'assistant API Plan/Apply, l'audit de fuite IP et la purge du cache.

## 1. Ce que fait le module

- Gère Cloudflare Tunnel/Proxy Origin Lock (`X-Origin-Auth`), la vérification Turnstile, l'assistant API Plan/Apply, l'audit de fuite IP et la purge du cache.
- Implémente le contrat `module.Module` sous `internal/modules/cloudflare` sans importer directement d'autres modules.

## 2. À qui il est destiné

- Administrateurs et éditeurs utilisant les préréglages ou la gestion granulaire dans `/_sysadmin/modules`.

## 3. Activation et désactivation

- S'active ou se désactive via `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` ou `SIMPLECMS_MODULES` (`core` reste toujours actif).

```bash
./simplecms turnstile disable
```

## 4. Paramètres

| Clé | Valeurs | Défaut | Description |
| :--- | :--- | :--- | :--- |
| `cf_mode` | `off`, `proxy`, `tunnel` | `off` | Active Cloudflare edge mode |
| `cf_origin_lock` | `true` / `false` | `false` | Enforces proxy/tunnel origin protection |
| `cf_turnstile_mode` | `off`, `login`, `login+cli+setup` | `off` | Turnstile CAPTCHA scope |

## 5. Variables d'environnement

| Variable | Défaut | Requis | Description |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_CF_MODE` | `off` | No | Overrides `cf_mode` (`off`/`proxy`/`tunnel`) |
| `SIMPLECMS_ORIGIN_AUTH_TOKEN` | `""` | No | Shared `X-Origin-Auth` header token in proxy mode |
| `SIMPLECMS_TURNSTILE_SITEKEY` | `""` | No | Turnstile sitekey override |
| `SIMPLECMS_TURNSTILE_SECRET` | `""` | No | Turnstile secret override |

## 6. Permissions

| Permission | Rôles | Portée |
| :--- | :--- | :--- |
| `cloudflare.read` | Admin | View IP leak checklist, Turnstile, and token status |
| `cloudflare.manage` | Admin | Run Cloudflare API Plan/Apply and store encrypted tokens |

## 7. Routes

| Méthode | Chemin | Accès | Comportement si désactivé |
| :--- | :--- | :--- | :--- |
| `GET` | `/_sysadmin/cloudflare` | Admin + Auth | Plain `404 Not Found` |
| `POST` | `/_sysadmin/cloudflare/plan` | Admin + Auth + CSRF + Password | Plain `404 Not Found` |
| `POST` | `/_sysadmin/cloudflare/apply` | Admin + Auth + CSRF + Password | Plain `404 Not Found` |

## 8. Confidentialité et IP

- Aucun cookie de suivi public.
- Aucune adresse IP brute conservée.
- Requêtes sortantes avec délais courts, redirections coupées et `User-Agent` neutre.

## 9. Scénarios courants

1. Appliquez un profil (`minimal`, `blog`, `community`, `full`) depuis `/_sysadmin/modules`.
2. Vérifiez que la désactivation renvoie `404 Not Found` sans perte de données.

## 10. Dépannage

- **Erreur `404 Not Found` :** vérifiez que `cloudflare` est activé dans `/_sysadmin/modules` ou `SIMPLECMS_MODULES`.

## 11. Cycle de vie des données à la désactivation ou suppression

La désactivation de `cloudflare` masque la navigation et arrête ses tâches de fond tout en conservant intactes les tables SQLite.

## 12. Modules associés

Modules liés :

- [`core`](core.md)
- [`seo`](seo.md)
- [`analytics`](analytics.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
