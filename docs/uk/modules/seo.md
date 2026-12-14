[English](../../en/modules/seo.md) | [Русский](../../ru/modules/seo.md) | [Français](../../fr/modules/seo.md) | [Español](../../es/modules/seo.md) | [Deutsch](../../de/modules/seo.md) | [Українська](../../uk/modules/seo.md) | [日本語](../../ja/modules/seo.md)

# `seo` — Вбудоване SEO

Формує теги OpenGraph/Twitter, JSON-LD, OG-картки 1200x630, динамічний `/sitemap.xml`, фіди RSS/Atom, `/robots.txt`, редиректи, монітор 404 та пінги IndexNow.

## 1. Що робить модуль

- Формує теги OpenGraph/Twitter, JSON-LD, OG-картки 1200x630, динамічний `/sitemap.xml`, фіди RSS/Atom, `/robots.txt`, редиректи, монітор 404 та пінги IndexNow.
- Реалізує контракт `module.Module` у `internal/modules/seo` без прямих імпортів інших модулів.

## 2. Для кого призначений

- Адміністратори та власники сайтів, які керують складом CMS через пресети або `/_sysadmin/modules`.

## 3. Увімкнення та вимкнення

- Керується через `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` або `SIMPLECMS_MODULES` (`core` завжди увімкнений).

```bash
curl -fsS http://127.0.0.1:8080/sitemap.xml
```

## 4. Налаштування

| Ключ | Значення | Типово | Опис |
| :--- | :--- | :--- | :--- |
| `seo_title_pattern` | String | `%title% — %site%` | HTML `<title>` format |
| `seo_index_site` | `true` / `false` | `true` | Controls global indexing vs `Disallow: /` |
| `seo_show_generator` | `true` / `false` | `false` | Toggles `<meta name="generator">` |
| `seo_llms_txt_enabled` | `true` / `false` | `false` | Exposes `/llms.txt` |
| `seo_indexnow_key` | String | `""` | IndexNow verification key |

## 5. Змінні середовища

| Змінна | Типово | Обов'язкова | Опис |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_BASE_URL` | `http://localhost:8080` | No | Base URL for canonicals & sitemaps |

## 6. Права доступу

| Право | Ролі | Область |
| :--- | :--- | :--- |
| `seo.read` | Admin, Editor | View SEO audit, redirects, and 404 monitor |
| `seo.write` | Admin | Edit SEO settings, redirects, and trigger IndexNow |

## 7. Маршрути

| Метод | Шлях | Доступ | Поведінка коли вимкнено |
| :--- | :--- | :--- | :--- |
| `GET` | `/sitemap.xml`, `/robots.txt`, `/rss.xml`, `/atom.xml` | Public | Plain `404 Not Found` |
| `GET` | `/og/{slug}` | Public (rate-limited) | Plain `404 Not Found` |
| `GET` | `/_sysadmin/seo` | Admin + Auth | Plain `404 Not Found` |

## 8. Приватність і IP

- Жодних cookie для публічних відвідувачів.
- Сирі IP-адреси не зберігаються.
- Вихідні запити використовують таймаути, заборону редиректів і нейтральний `User-Agent`.

## 9. Типові сценарії

1. Оберіть пресет (`minimal`, `blog`, `community`, `full`) у `/_sysadmin/modules`.
2. Переконайтеся, що вимкнені маршрути повертають однаковий `404 Not Found`.

## 10. Діагностика та вирішення проблем

- **Маршрут повертає `404 Not Found`:** перевірте статус `seo` у `/_sysadmin/modules` або `SIMPLECMS_MODULES`.

## 11. Життєвий цикл даних після вимкнення або видалення

Вимкнення `seo` зупиняє маршрути та фонові завдання, повністю зберігаючи дані у SQLite.

## 12. Пов'язані модулі

Пов'язані модулі та документи:

- [`datalogs`](datalogs.md)
- [`i18n`](i18n.md)
- [`cloudflare`](cloudflare.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
