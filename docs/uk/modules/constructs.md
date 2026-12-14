[English](../../en/modules/constructs.md) | [Русский](../../ru/modules/constructs.md) | [Français](../../fr/modules/constructs.md) | [Español](../../es/modules/constructs.md) | [Deutsch](../../de/modules/constructs.md) | [Українська](../../uk/modules/constructs.md) | [日本語](../../ja/modules/constructs.md)

# `constructs` — Вітрина проєктів Constructs

Керує картками проєктів, тегами стека, посиланнями на репозиторії, спарклайнами затримки й опціональним воркером healthcheck.

## 1. Що робить модуль

- Керує картками проєктів, тегами стека, посиланнями на репозиторії, спарклайнами затримки й опціональним воркером healthcheck.
- Реалізує контракт `module.Module` у `internal/modules/constructs` без прямих імпортів інших модулів.

## 2. Для кого призначений

- Адміністратори та власники сайтів, які керують складом CMS через пресети або `/_sysadmin/modules`.

## 3. Увімкнення та вимкнення

- Керується через `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` або `SIMPLECMS_MODULES` (`core` завжди увімкнений).

```bash
curl -fsS http://127.0.0.1:8080/constructs
```

## 4. Налаштування

| Ключ | Значення | Типово | Опис |
| :--- | :--- | :--- | :--- |
| `feature_constructs` | `true` / `false` | `true` | Enables project showcase |
| `feature_healthchecks` | `true` / `false` | `true` | Enables periodic outbound HTTP probes |

## 5. Змінні середовища

| Змінна | Типово | Обов'язкова | Опис |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_DISABLE_HEALTHCHECKS` | `false` | No | Disables background outbound probes globally |

## 6. Права доступу

| Право | Ролі | Область |
| :--- | :--- | :--- |
| `constructs.read` | Admin, Editor | View constructs inventory |
| `constructs.write` | Admin, Editor | Save, probe, or delete constructs |

## 7. Маршрути

| Метод | Шлях | Доступ | Поведінка коли вимкнено |
| :--- | :--- | :--- | :--- |
| `GET` | `/constructs` | Public | Plain `404 Not Found` |
| `GET` | `/_sysadmin/constructs` | Admin + Auth | Plain `404 Not Found` |
| `POST` | `/_sysadmin/constructs/save` | Admin + Auth + CSRF | Plain `404 Not Found` |
| `POST` | `/_sysadmin/constructs/{id}/probe` | Admin + Auth + CSRF | Plain `404 Not Found` |

## 8. Приватність і IP

- Жодних cookie для публічних відвідувачів.
- Сирі IP-адреси не зберігаються.
- Вихідні запити використовують таймаути, заборону редиректів і нейтральний `User-Agent`.

## 9. Типові сценарії

1. Оберіть пресет (`minimal`, `blog`, `community`, `full`) у `/_sysadmin/modules`.
2. Переконайтеся, що вимкнені маршрути повертають однаковий `404 Not Found`.

## 10. Діагностика та вирішення проблем

- **Маршрут повертає `404 Not Found`:** перевірте статус `constructs` у `/_sysadmin/modules` або `SIMPLECMS_MODULES`.

## 11. Життєвий цикл даних після вимкнення або видалення

Вимкнення `constructs` зупиняє маршрути та фонові завдання, повністю зберігаючи дані у SQLite.

## 12. Пов'язані модулі

Пов'язані модулі та документи:

- [`seo`](seo.md)
- [`i18n`](i18n.md)
- [`core`](core.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
