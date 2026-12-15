[English](../../en/modules/moderation.md) | [Русский](../../ru/modules/moderation.md) | [Français](../../fr/modules/moderation.md) | [Español](../../es/modules/moderation.md) | [Deutsch](../../de/modules/moderation.md) | [Українська](../../uk/modules/moderation.md) | [日本語](../../ja/modules/moderation.md)

# `moderation` — Модерація контенту та черга перевірки (`moderation`)

Забезпечує цикл премодерації (`draft -> pending -> changes_requested | rejected | published`), кабінет автора в `/me`, автоперевірки, скарги користувачів, оборотні дії та автопідвищення довіри.

## 1. Призначення

- Недеструктивно розширює таблиці `posts` і `constructs` (`moderation_status`, `publish_status`, `moderator_verified`, `author_id`).
- Надає авторам редактори `/me/posts/*` та `/me/projects/*` з живим HTMX-переглядом без права прямої публікації.
- Зберігає правки опублікованих записів як ревізії в `moderation_submissions`, лишаючи публічну версію незмінною до схвалення.

## 2. Для кого призначено

- Спільноти та багатоавторські вузли з ролями `author`, `moderator` і `admin`.

## 3. Увімкнення та вимкнення

- Увімкнено в пресетах `community` і `full`; потребує `core`, `rbac`, `accounts`, `datalogs`.

```bash
go test -cover ./internal/moderation/...
```

## 4. Налаштування

| Ключ | Допустимі значення | За замовчуванням | Опис |
| :--- | :--- | :--- | :--- |
| `mod_auto_trust_enabled` | `true` / `false` | `false` | Автопідвищення до `maintainer` після порога схвалень |
| `mod_auto_trust_threshold` | `1..1000` | `5` | Кількість схвалених заявок |
| `mod_max_links` | `0..500` | `10` | Ліміт посилань для автоперевірки |
| `mod_stop_words` | Через кому | `""` | Список стоп-слів |
| `mod_show_verified_badge` | `true` / `false` | `true` | Показувати значок перевірки модератором |
| `mod_max_image_kb` | `64..10240` | `5120` | Максимальний розмір зображення (КБ) |

## 5. Змінні середовища

| Змінна | За замовчуванням | Обов'язкова | Опис |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_PRESET` | `blog` | Ні | `community` або `full` активує модуль автоматично |

## 6. Дозволи

| Дозвіл | Ролі | Область |
| :--- | :--- | :--- |
| `moderation.review` | `moderator`, `admin` | Черга `/_sysadmin/moderation`, diff та скарги |

## 7. Маршрути

| Метод | Шлях | Авторизація / права | Поведінка після вимкнення |
| :--- | :--- | :--- | :--- |
| `GET/POST` | `/me/posts/*`, `/me/projects/*` | Сесія користувача (`*.submit` + IDOR) | Однорідний `404 Not Found` |
| `POST` | `/reports` | Сесія користувача + CSRF | Однорідний `404 Not Found` |
| `GET/POST` | `/_sysadmin/moderation*` | Адмін-сесія (`moderation.review`) | Однорідний `404 Not Found` |
| `POST` | `/_sysadmin/moderation/settings` | Адмін-сесія (`core.settings`) | Однорідний `404 Not Found` |

## 8. Приватність і захист IP

- Сирі IP не зберігаються; попередній перегляд містить `X-Robots-Tag: noindex, nofollow`.
- Несхвалені проєкти ігноруються фоновим healthcheck-воркером.

## 9. Типові сценарії

1. Автор створює чернетку в `/me/posts/new` та надсилає її на перевірку.
2. Модератор переглядає прапорці та diff у `/_sysadmin/moderation`, схвалює або просить правки.
3. Скарги через `/reports` обробляються оборотними діями зі збереженим знімком.

## 10. Усунення несправностей

- **Немає блоку «Мої проєкти»:** увімкніть модуль `constructs`.
- **Помилка 403 при прямій публікації:** надішліть на модерацію або увімкніть `mod_auto_trust_enabled`.

## 11. Життєвий цикл даних при вимкненні

Усі записи в таблицях `moderation_*` зберігаються при вимкненні модуля.

## 12. Пов'язані модулі

- [`accounts`](accounts.md) | [`rbac`](rbac.md) | [`datalogs`](datalogs.md) | [`constructs`](constructs.md)
- [ACCOUNTS.md](../ACCOUNTS.md) | [EVENTS.md](../EVENTS.md)
