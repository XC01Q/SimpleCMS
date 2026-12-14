[English](../../en/modules/analytics.md) | [Русский](../../ru/modules/analytics.md) | [Français](../../fr/modules/analytics.md) | [Español](../../es/modules/analytics.md) | [Deutsch](../../de/modules/analytics.md) | [Українська](../../uk/modules/analytics.md) | [日本語](../../ja/modules/analytics.md)

# `analytics` — Приватная аналитика

Собирает статистику без cookie на основе суточно ротируемых хешей SHA-256 через асинхронный буферизованный канал Go без сохранения сырых IP.

## 1. Что делает модуль

- Собирает статистику без cookie на основе суточно ротируемых хешей SHA-256 через асинхронный буферизованный канал Go без сохранения сырых IP.
- Реализует контракт `module.Module` в `internal/modules/analytics` без прямых импортов соседних модулей.

## 2. Для кого предназначен

- Администраторы и владельцы сайтов, настраивающие состав CMS через пресеты или `/_sysadmin/modules`.

## 3. Включение и отключение

- Включается и отключается через `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` или `SIMPLECMS_MODULES`. Модуль `core` всегда активен.

```bash
sqlite3 ./data/simplecms.db "SELECT COUNT(*) FROM pageviews;"
```

## 4. Настройки

| Ключ | Значения | По умолчанию | Описание |
| :--- | :--- | :--- | :--- |
| `feature_analytics` | `true` / `false` | `true` | Enables async pageview collection & SVG charts |

## 5. Переменные окружения

| Переменная | По умолчанию | Обязательна | Описание |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_METRICS_TOKEN` | `""` | No | Optional Bearer token for `/metrics` |

## 6. Права доступа

| Право | Роли | Область |
| :--- | :--- | :--- |
| `analytics.read` | Admin | View aggregated traffic charts and active readers |

## 7. Маршруты

| Метод | Путь | Доступ | Поведение при отключении |
| :--- | :--- | :--- | :--- |
| Middleware | All public `GET` routes | Automatic | Skips collection cleanly |

## 8. Приватность и IP

- Без cookie для обычных посетителей.
- Сырые IP-адреса не сохраняются в БД.
- Исходящие запросы используют таймауты, запрет редиректов и нейтральный `User-Agent`.

## 9. Типовые сценарии

1. Примените нужный пресет (`minimal`, `blog`, `community` или `full`) в `/_sysadmin/modules`.
2. Убедитесь, что при отключении маршруты отдают ровный `404 Not Found`.

## 10. Диагностика и устранение неполадок

- **Маршрут возвращает `404 Not Found`:** проверьте, включён ли `analytics` в `/_sysadmin/modules` или `SIMPLECMS_MODULES`.

## 11. Жизненный цикл данных при отключении или удалении

При выключении `analytics` скрываются пункты меню, останавливаются фоновые задачи, но таблицы SQLite и настройки полностью сохраняются.

## 12. Связанные модули

Связанные модули и руководства:

- [`core`](core.md)
- [`cloudflare`](cloudflare.md)
- [`datalogs`](datalogs.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
