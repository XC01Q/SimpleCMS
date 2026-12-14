[English](../../en/modules/core.md) | [Русский](../../ru/modules/core.md) | [Français](../../fr/modules/core.md) | [Español](../../es/modules/core.md) | [Deutsch](../../de/modules/core.md) | [Українська](../../uk/modules/core.md) | [日本語](../../ja/modules/core.md)

# `core` — Базовое ядро узла

Обеспечивает запуск HTTP-сервера, мастер `/setup`, аутентификацию Argon2id, медиаменеджер, бэкапы `.zip`/`.md`, CLI `/api/cli`, SSE-телеметрию и панель `/_sysadmin/modules`.

## 1. Что делает модуль

- Обеспечивает запуск HTTP-сервера, мастер `/setup`, аутентификацию Argon2id, медиаменеджер, бэкапы `.zip`/`.md`, CLI `/api/cli`, SSE-телеметрию и панель `/_sysadmin/modules`.
- Реализует контракт `module.Module` в `internal/modules/core` без прямых импортов соседних модулей.

## 2. Для кого предназначен

- Администраторы и владельцы сайтов, настраивающие состав CMS через пресеты или `/_sysadmin/modules`.

## 3. Включение и отключение

- Включается и отключается через `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` или `SIMPLECMS_MODULES`. Модуль `core` всегда активен.

```bash
curl -fsS http://127.0.0.1:8080/api/health
```

## 4. Настройки

| Ключ | Значения | По умолчанию | Описание |
| :--- | :--- | :--- | :--- |
| `site_name` | String | `SimpleCMS` | Site title |
| `site_domain` | String | `""` | Primary domain |
| `default_theme` | `gnome-dark`, `blueprint-cyan`, `gits-phosphor`, `dedsec-crimson`, `night-city` | `gnome-dark` | Default UI theme |
| `default_animations` | `on`, `off` | `on` | UI transition toggle |

## 5. Переменные окружения

| Переменная | По умолчанию | Обязательна | Описание |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_ADDR` | `:8080` | No | HTTP listen address |
| `SIMPLECMS_ADMIN_PATH` | `/_sysadmin` | No | Customizable admin prefix |
| `SIMPLECMS_DB` | `./data/simplecms.db` | No | SQLite database path |
| `SIMPLECMS_SECRET` | `""` | No | Secret for signing & encryption |

## 6. Права доступа

| Право | Роли | Область |
| :--- | :--- | :--- |
| `core.admin` | Admin | Access admin console and module manager |
| `core.settings` | Admin | Update core settings and apply presets |
| `core.media` | Admin | Upload and delete media assets |
| `core.backup` | Admin | Export `.zip` SQLite backups and `.md` archives |

## 7. Маршруты

| Метод | Путь | Доступ | Поведение при отключении |
| :--- | :--- | :--- | :--- |
| `GET` | `/` | Public | Always enabled (`core`) |
| `GET/POST` | `/setup` | Pre-install only | `404 Not Found` once installed |
| `POST` | `/api/cli` | Rate-limited public CLI | Always enabled (`core`) |
| `GET` | `/_sysadmin/modules` | Admin + Auth | Always enabled (`core`) |
| `GET` | `/_sysadmin/backup.zip` | Admin + Auth | Always enabled (`core`) |

## 8. Приватность и IP

- Без cookie для обычных посетителей.
- Сырые IP-адреса не сохраняются в БД.
- Исходящие запросы используют таймауты, запрет редиректов и нейтральный `User-Agent`.

## 9. Типовые сценарии

1. Примените нужный пресет (`minimal`, `blog`, `community` или `full`) в `/_sysadmin/modules`.
2. Убедитесь, что при отключении маршруты отдают ровный `404 Not Found`.

## 10. Диагностика и устранение неполадок

- **Маршрут возвращает `404 Not Found`:** проверьте, включён ли `core` в `/_sysadmin/modules` или `SIMPLECMS_MODULES`.

## 11. Жизненный цикл данных при отключении или удалении

При выключении `core` скрываются пункты меню, останавливаются фоновые задачи, но таблицы SQLite и настройки полностью сохраняются.

## 12. Связанные модули

Связанные модули и руководства:

- [`datalogs`](datalogs.md)
- [`background`](background.md)
- [`cloudflare`](cloudflare.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
