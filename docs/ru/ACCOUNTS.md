[English](../en/ACCOUNTS.md) | [Русский](../ru/ACCOUNTS.md) | [Français](../fr/ACCOUNTS.md) | [Español](../es/ACCOUNTS.md) | [Deutsch](../de/ACCOUNTS.md) | [Українська](../uk/ACCOUNTS.md) | [日本語](../ja/ACCOUNTS.md)

# Аккаунты, авторы и процесс модерации

Руководство описывает роли (`reader`, `author`, `maintainer`, `moderator`, `admin`), порядок получения прав автора и правила проверки заявок модераторами.

## 1. Роли и разграничение прав

- **`reader`:** Входит через `/login`, управляет профилем `/me`, кодами восстановления и жалобами (`POST /reports`). Не имеет доступа к `<ADMIN_PATH>`.
- **`author`:** Имеет `post.submit` и `project.submit`. Создаёт черновики в `/me`, проверяет предпросмотр (`noindex`) и отправляет заявки. Не может публиковать в обход очереди.
- **`maintainer`:** Доверенный автор с `*.publish_direct` (назначается вручную или через автоповышение доверия).
- **`moderator`:** Имеет `moderation.review`. Работает только в `/_sysadmin/moderation`; доступ к `/_sysadmin/roles`, `settings`, `modules` и `users` закрыт ошибкой `403 Forbidden`.

## 2. Как стать автором

1. Получите инвайт-код с ролью `author` у администратора (или зарегистрируйтесь при `registration_mode = open` и дождитесь назначения роли).
2. Завершите регистрацию на `/register`, сохраните 8 одноразовых кодов восстановления и перейдите в `/me`.
3. Нажмите **Новый пост** (`/me/posts/new`) или **Новый проект** (`/me/projects/new`, если модуль `constructs` активен).
4. Напишите статью в Markdown (очищается Goldmark + Bluemonday), задайте SEO title/description/OG и нажмите **Отправить на проверку**.
5. Следите за статусом и комментариями модератора в `/me`. Правка уже опубликованной статьи создаёт новую ревизию, не ломая текущую публикацию до одобрения.

```bash
# Assign author role via SQLite/UI or invite flow, then verify permissions
go test ./internal/rbac/...
```

## 3. Как проверять заявки

1. Войдите через `<ADMIN_PATH>/login` под учётной записью `moderator` или `admin` (модератор автоматически попадает в `<ADMIN_PATH>/moderation`).
2. Отфильтруйте очередь по типу, статусу или `@author`; используйте горячие клавиши (`j`/`k` навигация, `a` одобрение, `c` правки, `r` отказ, `?` справка).
3. Проверьте **Флаги автопроверки** (санитизация, лимит ссылок, стоп-слова, magic bytes изображений, дубликаты) и раскройте **Diff изменений** для ревизий.
4. Примите решение: **Одобрить**, **Запросить правки** (комментарий обязателен) или **Отклонить** (причина обязательна).
5. Обрабатывайте жалобы во вкладке **Жалобы** (`hide`, `delete`, `warn`, `mute`, `ban`) — любое действие фиксируется в `audit_log` и обратимо кнопкой **Откатить**.

## 4. Связанная документация

- [Модуль `moderation`](modules/moderation.md) | [Модуль `accounts`](modules/accounts.md) | [Модуль `rbac`](modules/rbac.md) | [Модуль `comments`](modules/comments.md) | [Модуль `reactions`](modules/reactions.md) | [Модуль `notifications`](modules/notifications.md)
- [Модель безопасности](SECURITY.md) | [Справочник конфигурации](CONFIGURATION.md)
