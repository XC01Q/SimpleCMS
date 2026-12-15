[English](../../en/modules/moderation.md) | [Русский](../../ru/modules/moderation.md) | [Français](../../fr/modules/moderation.md) | [Español](../../es/modules/moderation.md) | [Deutsch](../../de/modules/moderation.md) | [Українська](../../uk/modules/moderation.md) | [日本語](../../ja/modules/moderation.md)

# `moderation` — Модерация контента и очередь проверки (`moderation`)

Реализует цикл премодерации (`draft -> pending -> changes_requested | rejected | published`), кабинет автора в `/me`, автопроверки перед очередью, жалобы пользователей, обратимые действия и опциональное автоповышение доверия.

## 1. Назначение

- Неразрушающе расширяет таблицы `posts` и `constructs` (`moderation_status`, `publish_status`, `moderator_verified`, `author_id`), сохраняя совместимость с пресетами `blog` и `minimal`.
- Предоставляет авторам редакторы `/me/posts/*` и `/me/projects/*` с живым HTMX-предпросмотром и комментариями модератора без прямой публикации до получения `*.publish_direct`.
- Сохраняет правки уже опубликованных записей во временную ревизию `moderation_submissions`, оставляя публичную версию неизменной до одобрения.

## 2. Целевая аудитория

- Сообщества и многоавторские блоги, где записи авторов (`author`) проверяются ролями `moderator` или `admin`.

## 3. Включение и отключение

- Включён в пресетах `community` и `full`; требует `core`, `rbac`, `accounts` и `datalogs` (`constructs` и `notifications` опциональны).

```bash
go test -cover ./internal/moderation/...
```

## 4. Настройки

| Ключ | Допустимые значения | По умолчанию | Описание |
| :--- | :--- | :--- | :--- |
| `mod_auto_trust_enabled` | `true` / `false` | `false` | Автоматически выдаёт `maintainer` после порога одобрений |
| `mod_auto_trust_threshold` | `1..1000` | `5` | Количество одобренных заявок для повышения доверия |
| `mod_max_links` | `0..500` | `10` | Лимит уникальных ссылок до флага `too_many_links` |
| `mod_stop_words` | Через запятую | `""` | Список стоп-слов для автопроверки |
| `mod_show_verified_badge` | `true` / `false` | `true` | Отображать значок «Проверено модератором» на сайте |
| `mod_max_image_kb` | `64..10240` | `5120` | Макс. допустимый размер изображений (КБ) |

## 5. Переменные окружения

| Переменная | По умолчанию | Обязательна | Описание |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_PRESET` | `blog` | Нет | Установите `community` или `full` для автоактивации |

## 6. Разрешения

| Разрешение | Роли | Область |
| :--- | :--- | :--- |
| `moderation.review` | `moderator`, `admin` | Просмотр очереди `/_sysadmin/moderation`, diff и жалобы |

## 7. Маршруты

| Метод | Путь | Аутентификация / права | Поведение при отключении |
| :--- | :--- | :--- | :--- |
| `GET/POST` | `/me/posts/*`, `/me/projects/*` | Сессия пользователя (`*.submit` + IDOR) | Обычный `404 Not Found` |
| `POST` | `/reports` | Сессия пользователя + CSRF + rate limiter | Обычный `404 Not Found` |
| `GET/POST` | `/_sysadmin/moderation*` | Сессия админ-панели (`moderation.review` + CSRF) | Обычный `404 Not Found` |
| `POST` | `/_sysadmin/moderation/settings` | Сессия админ-панели (`core.settings` + CSRF) | Обычный `404 Not Found` |

## 8. Приватность и защита IP

- Журнал `audit_log`, заявки и жалобы хранят только идентификаторы пользователей без сырых IP-адресов.
- Неодобренные записи отдают `404` гостям и помечаются `X-Robots-Tag: noindex, nofollow` в предпросмотре.
- Внешние healthcheck-запросы выполняются только для одобренных проектов (`publish_status = 'published'`).

## 9. Типовые сценарии

1. Автор создаёт черновик в `/me/posts/new`, проверяет Markdown и отправляет заявку на проверку.
2. Модератор в `/_sysadmin/moderation` изучает флаги автопроверки и diff, затем одобряет, просит правки или отклоняет.
3. Пользователи отправляют жалобы через `POST /reports`, а модератор применяет или откатывает `hide`/`delete`/`warn`/`mute`/`ban`.

## 10. Устранение неполадок

- **Нет блока «Мои проекты» в `/me`:** убедитесь, что модуль `constructs` включён в `/_sysadmin/modules`.
- **Ошибка 403 при прямой публикации:** у роли `author` есть только `post.submit`; отправьте на проверку или включите `mod_auto_trust_enabled`.

## 11. Жизненный цикл данных при отключении

При выключении модуля все его маршруты возвращают `404 Not Found`, а таблицы `moderation_submissions`, `moderation_reports` и `moderation_actions` сохраняются.

## 12. Связанные модули

- [`accounts`](accounts.md) | [`rbac`](rbac.md) | [`datalogs`](datalogs.md) | [`constructs`](constructs.md)
- [ACCOUNTS.md](../ACCOUNTS.md) | [EVENTS.md](../EVENTS.md)
