[English](../../en/modules/datalogs.md) | [Русский](../../ru/modules/datalogs.md) | [Français](../../fr/modules/datalogs.md) | [Español](../../es/modules/datalogs.md) | [Deutsch](../../de/modules/datalogs.md) | [Українська](../../uk/modules/datalogs.md) | [日本語](../../ja/modules/datalogs.md)

# `datalogs` — Публікації Datalogs

Керує статтями блогу (чернетки, публікація, відкладений вихід), рендерингом Markdown + Chroma, очищенням HTML `bluemonday`, ревізіями та подіями EventBus.

## 1. Що робить модуль

- Керує статтями блогу (чернетки, публікація, відкладений вихід), рендерингом Markdown + Chroma, очищенням HTML `bluemonday`, ревізіями та подіями EventBus.
- Реалізує контракт `module.Module` у `internal/modules/datalogs` без прямих імпортів інших модулів.

## 2. Для кого призначений

- Адміністратори та власники сайтів, які керують складом CMS через пресети або `/_sysadmin/modules`.

## 3. Увімкнення та вимкнення

- Керується через `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` або `SIMPLECMS_MODULES` (`core` завжди увімкнений).

```bash
curl -fsS http://127.0.0.1:8080/datalogs
```

## 4. Налаштування

| Ключ | Значення | Типово | Опис |
| :--- | :--- | :--- | :--- |
| `feature_datalogs` | `true` / `false` | `true` | Enables or disables public/admin blog routes |

## 5. Змінні середовища

| Змінна | Типово | Обов'язкова | Опис |
| :--- | :--- | :--- | :--- |
| — | — | — | None (uses `SIMPLECMS_PRESET` / `SIMPLECMS_MODULES`) |

## 6. Права доступу

| Право | Ролі | Область |
| :--- | :--- | :--- |
| `datalogs.read` | Admin, Editor | View posts and drafts |
| `datalogs.write` | Admin, Editor | Create, edit, publish, and delete posts |

## 7. Маршрути

| Метод | Шлях | Доступ | Поведінка коли вимкнено |
| :--- | :--- | :--- | :--- |
| `GET` | `/datalogs` | Public | Plain `404 Not Found` |
| `GET` | `/datalogs/{slug}` | Public | Plain `404 Not Found` |
| `GET` | `/_sysadmin/posts` | Admin + Auth | Plain `404 Not Found` |
| `POST` | `/_sysadmin/posts/save` | Admin + Auth + CSRF | Plain `404 Not Found` |
| `POST` | `/_sysadmin/posts/{id}/delete` | Admin + Auth + CSRF | Plain `404 Not Found` |

## 8. Приватність і IP

- Жодних cookie для публічних відвідувачів.
- Сирі IP-адреси не зберігаються.
- Вихідні запити використовують таймаути, заборону редиректів і нейтральний `User-Agent`.

## 9. Типові сценарії

1. Оберіть пресет (`minimal`, `blog`, `community`, `full`) у `/_sysadmin/modules`.
2. Переконайтеся, що вимкнені маршрути повертають однаковий `404 Not Found`.

## 10. Діагностика та вирішення проблем

- **Маршрут повертає `404 Not Found`:** перевірте статус `datalogs` у `/_sysadmin/modules` або `SIMPLECMS_MODULES`.

## 11. Життєвий цикл даних після вимкнення або видалення

Вимкнення `datalogs` зупиняє маршрути та фонові завдання, повністю зберігаючи дані у SQLite.

## 12. Пов'язані модулі

Пов'язані модулі та документи:

- [`seo`](seo.md)
- [`i18n`](i18n.md)
- [`cloudflare`](cloudflare.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
