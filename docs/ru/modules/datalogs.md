[English](../../en/modules/datalogs.md) | [Русский](../../ru/modules/datalogs.md) | [Français](../../fr/modules/datalogs.md) | [Español](../../es/modules/datalogs.md) | [Deutsch](../../de/modules/datalogs.md) | [Українська](../../uk/modules/datalogs.md) | [日本語](../../ja/modules/datalogs.md)

# `datalogs` — Публикации Datalogs

Управляет статьями блога (черновики, публикация, отложенный выход), рендерингом Markdown + Chroma, фильтрацией HTML `bluemonday`, ревизиями и событиями EventBus.

## 1. Что делает модуль

- Управляет статьями блога (черновики, публикация, отложенный выход), рендерингом Markdown + Chroma, фильтрацией HTML `bluemonday`, ревизиями и событиями EventBus.
- Реализует контракт `module.Module` в `internal/modules/datalogs` без прямых импортов соседних модулей.

## 2. Для кого предназначен

- Администраторы и владельцы сайтов, настраивающие состав CMS через пресеты или `/_sysadmin/modules`.

## 3. Включение и отключение

- Включается и отключается через `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` или `SIMPLECMS_MODULES`. Модуль `core` всегда активен.

```bash
curl -fsS http://127.0.0.1:8080/datalogs
```

## 4. Настройки

| Ключ | Значения | По умолчанию | Описание |
| :--- | :--- | :--- | :--- |
| `feature_datalogs` | `true` / `false` | `true` | Enables or disables public/admin blog routes |

## 5. Переменные окружения

| Переменная | По умолчанию | Обязательна | Описание |
| :--- | :--- | :--- | :--- |
| — | — | — | None (uses `SIMPLECMS_PRESET` / `SIMPLECMS_MODULES`) |

## 6. Права доступа

| Право | Роли | Область |
| :--- | :--- | :--- |
| `datalogs.read` | Admin, Editor | View posts and drafts |
| `datalogs.write` | Admin, Editor | Create, edit, publish, and delete posts |

## 7. Маршруты

| Метод | Путь | Доступ | Поведение при отключении |
| :--- | :--- | :--- | :--- |
| `GET` | `/datalogs` | Public | Plain `404 Not Found` |
| `GET` | `/datalogs/{slug}` | Public | Plain `404 Not Found` |
| `GET` | `/_sysadmin/posts` | Admin + Auth | Plain `404 Not Found` |
| `POST` | `/_sysadmin/posts/save` | Admin + Auth + CSRF | Plain `404 Not Found` |
| `POST` | `/_sysadmin/posts/{id}/delete` | Admin + Auth + CSRF | Plain `404 Not Found` |

## 8. Приватность и IP

- Без cookie для обычных посетителей.
- Сырые IP-адреса не сохраняются в БД.
- Исходящие запросы используют таймауты, запрет редиректов и нейтральный `User-Agent`.

## 9. Типовые сценарии

1. Примените нужный пресет (`minimal`, `blog`, `community` или `full`) в `/_sysadmin/modules`.
2. Убедитесь, что при отключении маршруты отдают ровный `404 Not Found`.

## 10. Диагностика и устранение неполадок

- **Маршрут возвращает `404 Not Found`:** проверьте, включён ли `datalogs` в `/_sysadmin/modules` или `SIMPLECMS_MODULES`.

## 11. Жизненный цикл данных при отключении или удалении

При выключении `datalogs` скрываются пункты меню, останавливаются фоновые задачи, но таблицы SQLite и настройки полностью сохраняются.

## 12. Связанные модули

Связанные модули и руководства:

- [`seo`](seo.md)
- [`i18n`](i18n.md)
- [`cloudflare`](cloudflare.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
