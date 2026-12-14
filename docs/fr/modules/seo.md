[English](../../en/modules/seo.md) | [Русский](../../ru/modules/seo.md) | [Français](../../fr/modules/seo.md) | [Español](../../es/modules/seo.md) | [Deutsch](../../de/modules/seo.md) | [Українська](../../uk/modules/seo.md) | [日本語](../../ja/modules/seo.md)

# `seo` — Boîte à outils SEO

Génère les balises OpenGraph/Twitter, JSON-LD, cartes OG 1200x630, `/sitemap.xml`, flux RSS/Atom, `/robots.txt`, redirections, moniteur 404 et pings IndexNow.

## 1. Ce que fait le module

- Génère les balises OpenGraph/Twitter, JSON-LD, cartes OG 1200x630, `/sitemap.xml`, flux RSS/Atom, `/robots.txt`, redirections, moniteur 404 et pings IndexNow.
- Implémente le contrat `module.Module` sous `internal/modules/seo` sans importer directement d'autres modules.

## 2. À qui il est destiné

- Administrateurs et éditeurs utilisant les préréglages ou la gestion granulaire dans `/_sysadmin/modules`.

## 3. Activation et désactivation

- S'active ou se désactive via `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` ou `SIMPLECMS_MODULES` (`core` reste toujours actif).

```bash
curl -fsS http://127.0.0.1:8080/sitemap.xml
```

## 4. Paramètres

| Clé | Valeurs | Défaut | Description |
| :--- | :--- | :--- | :--- |
| `seo_title_pattern` | String | `%title% — %site%` | HTML `<title>` format |
| `seo_index_site` | `true` / `false` | `true` | Controls global indexing vs `Disallow: /` |
| `seo_show_generator` | `true` / `false` | `false` | Toggles `<meta name="generator">` |
| `seo_llms_txt_enabled` | `true` / `false` | `false` | Exposes `/llms.txt` |
| `seo_indexnow_key` | String | `""` | IndexNow verification key |

## 5. Variables d'environnement

| Variable | Défaut | Requis | Description |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_BASE_URL` | `http://localhost:8080` | No | Base URL for canonicals & sitemaps |

## 6. Permissions

| Permission | Rôles | Portée |
| :--- | :--- | :--- |
| `seo.read` | Admin, Editor | View SEO audit, redirects, and 404 monitor |
| `seo.write` | Admin | Edit SEO settings, redirects, and trigger IndexNow |

## 7. Routes

| Méthode | Chemin | Accès | Comportement si désactivé |
| :--- | :--- | :--- | :--- |
| `GET` | `/sitemap.xml`, `/robots.txt`, `/rss.xml`, `/atom.xml` | Public | Plain `404 Not Found` |
| `GET` | `/og/{slug}` | Public (rate-limited) | Plain `404 Not Found` |
| `GET` | `/_sysadmin/seo` | Admin + Auth | Plain `404 Not Found` |

## 8. Confidentialité et IP

- Aucun cookie de suivi public.
- Aucune adresse IP brute conservée.
- Requêtes sortantes avec délais courts, redirections coupées et `User-Agent` neutre.

## 9. Scénarios courants

1. Appliquez un profil (`minimal`, `blog`, `community`, `full`) depuis `/_sysadmin/modules`.
2. Vérifiez que la désactivation renvoie `404 Not Found` sans perte de données.

## 10. Dépannage

- **Erreur `404 Not Found` :** vérifiez que `seo` est activé dans `/_sysadmin/modules` ou `SIMPLECMS_MODULES`.

## 11. Cycle de vie des données à la désactivation ou suppression

La désactivation de `seo` masque la navigation et arrête ses tâches de fond tout en conservant intactes les tables SQLite.

## 12. Modules associés

Modules liés :

- [`datalogs`](datalogs.md)
- [`i18n`](i18n.md)
- [`cloudflare`](cloudflare.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
