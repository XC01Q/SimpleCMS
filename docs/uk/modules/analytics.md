[English](../../en/modules/analytics.md) | [Русский](../../ru/modules/analytics.md) | [Français](../../fr/modules/analytics.md) | [Español](../../es/modules/analytics.md) | [Deutsch](../../de/modules/analytics.md) | [Українська](../../uk/modules/analytics.md) | [日本語](../../ja/modules/analytics.md)

# `analytics` — Приватна аналітика

Збирає статистику без cookie за допомогою добових гешів SHA-256 через асинхронний буферизований канал Go без збереження сирих IP.

## 1. Що робить модуль

- Збирає статистику без cookie за допомогою добових гешів SHA-256 через асинхронний буферизований канал Go без збереження сирих IP.
- Реалізує контракт `module.Module` у `internal/modules/analytics` без прямих імпортів інших модулів.

## 2. Для кого призначений

- Адміністратори та власники сайтів, які керують складом CMS через пресети або `/_sysadmin/modules`.

## 3. Увімкнення та вимкнення

- Керується через `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` або `SIMPLECMS_MODULES` (`core` завжди увімкнений).

```bash
sqlite3 ./data/simplecms.db "SELECT COUNT(*) FROM pageviews;"
```

## 4. Налаштування

| Ключ | Значення | Типово | Опис |
| :--- | :--- | :--- | :--- |
| `feature_analytics` | `true` / `false` | `true` | Enables async pageview collection & SVG charts |

## 5. Змінні середовища

| Змінна | Типово | Обов'язкова | Опис |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_METRICS_TOKEN` | `""` | No | Optional Bearer token for `/metrics` |

## 6. Права доступу

| Право | Ролі | Область |
| :--- | :--- | :--- |
| `analytics.read` | Admin | View aggregated traffic charts and active readers |

## 7. Маршрути

| Метод | Шлях | Доступ | Поведінка коли вимкнено |
| :--- | :--- | :--- | :--- |
| Middleware | All public `GET` routes | Automatic | Skips collection cleanly |

## 8. Приватність і IP

- Жодних cookie для публічних відвідувачів.
- Сирі IP-адреси не зберігаються.
- Вихідні запити використовують таймаути, заборону редиректів і нейтральний `User-Agent`.

## 9. Типові сценарії

1. Оберіть пресет (`minimal`, `blog`, `community`, `full`) у `/_sysadmin/modules`.
2. Переконайтеся, що вимкнені маршрути повертають однаковий `404 Not Found`.

## 10. Діагностика та вирішення проблем

- **Маршрут повертає `404 Not Found`:** перевірте статус `analytics` у `/_sysadmin/modules` або `SIMPLECMS_MODULES`.

## 11. Життєвий цикл даних після вимкнення або видалення

Вимкнення `analytics` зупиняє маршрути та фонові завдання, повністю зберігаючи дані у SQLite.

## 12. Пов'язані модулі

Пов'язані модулі та документи:

- [`core`](core.md)
- [`cloudflare`](cloudflare.md)
- [`datalogs`](datalogs.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
