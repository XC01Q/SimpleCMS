[English](../../en/modules/seo.md) | [Русский](../../ru/modules/seo.md) | [Français](../../fr/modules/seo.md) | [Español](../../es/modules/seo.md) | [Deutsch](../../de/modules/seo.md) | [Українська](../../uk/modules/seo.md) | [日本語](../../ja/modules/seo.md)

# `seo` — Встроенное SEO

Формирует теги OpenGraph/Twitter, JSON-LD, карточки OG 1200x630, динамический `/sitemap.xml`, RSS/Atom, `/robots.txt`, редиректы, монитор 404 и пинги IndexNow.

## 1. Что делает модуль

- Формирует теги OpenGraph/Twitter, JSON-LD, карточки OG 1200x630, динамический `/sitemap.xml`, RSS/Atom, `/robots.txt`, редиректы, монитор 404 и пинги IndexNow.
- Реализует контракт `module.Module` в `internal/modules/seo` без прямых импортов соседних модулей.

## 2. Для кого предназначен

- Администраторы и владельцы сайтов, настраивающие состав CMS через пресеты или `/_sysadmin/modules`.

## 3. Включение и отключение

- Включается и отключается через `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` или `SIMPLECMS_MODULES`. Модуль `core` всегда активен.

```bash
curl -fsS http://127.0.0.1:8080/sitemap.xml
```

## 4. Настройки

| Ключ | Значения | По умолчанию | Описание |
| :--- | :--- | :--- | :--- |
| `seo_title_pattern` | String | `%title% — %site%` | HTML `<title>` format |
| `seo_index_site` | `true` / `false` | `true` | Controls global indexing vs `Disallow: /` |
| `seo_show_generator` | `true` / `false` | `false` | Toggles `<meta name="generator">` |
| `seo_llms_txt_enabled` | `true` / `false` | `false` | Exposes `/llms.txt` |
| `seo_indexnow_key` | String | `""` | IndexNow verification key |

## 5. Переменные окружения

| Переменная | По умолчанию | Обязательна | Описание |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_BASE_URL` | `http://localhost:8080` | No | Base URL for canonicals & sitemaps |

## 6. Права доступа

| Право | Роли | Область |
| :--- | :--- | :--- |
| `seo.read` | Admin, Editor | View SEO audit, redirects, and 404 monitor |
| `seo.write` | Admin | Edit SEO settings, redirects, and trigger IndexNow |

## 7. Маршруты

| Метод | Путь | Доступ | Поведение при отключении |
| :--- | :--- | :--- | :--- |
| `GET` | `/sitemap.xml`, `/robots.txt`, `/rss.xml`, `/atom.xml` | Public | Plain `404 Not Found` |
| `GET` | `/og/{slug}` | Public (rate-limited) | Plain `404 Not Found` |
| `GET` | `/_sysadmin/seo` | Admin + Auth | Plain `404 Not Found` |

## 8. Приватность и IP

- Без cookie для обычных посетителей.
- Сырые IP-адреса не сохраняются в БД.
- Исходящие запросы используют таймауты, запрет редиректов и нейтральный `User-Agent`.

## 9. Типовые сценарии

1. Примените нужный пресет (`minimal`, `blog`, `community` или `full`) в `/_sysadmin/modules`.
2. Убедитесь, что при отключении маршруты отдают ровный `404 Not Found`.

## 10. Диагностика и устранение неполадок

- **Маршрут возвращает `404 Not Found`:** проверьте, включён ли `seo` в `/_sysadmin/modules` или `SIMPLECMS_MODULES`.

## 11. Жизненный цикл данных при отключении или удалении

При выключении `seo` скрываются пункты меню, останавливаются фоновые задачи, но таблицы SQLite и настройки полностью сохраняются.

## 12. Связанные модули

Связанные модули и руководства:

- [`datalogs`](datalogs.md)
- [`i18n`](i18n.md)
- [`cloudflare`](cloudflare.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
