[English](../en/ACCOUNTS.md) | [Русский](../ru/ACCOUNTS.md) | [Français](../fr/ACCOUNTS.md) | [Español](../es/ACCOUNTS.md) | [Deutsch](../de/ACCOUNTS.md) | [Українська](../uk/ACCOUNTS.md) | [日本語](../ja/ACCOUNTS.md)

# Акаунти, автори та процес модерації

Посібник описує ролі (`reader`, `author`, `maintainer`, `moderator`, `admin`), шлях отримання прав автора та порядок перевірки заявок модераторами.

## 1. Ролі та розмежування прав

- **`reader`:** Керує `/me` та подає скарги (`POST /reports`) без доступу до `<ADMIN_PATH>`.
- **`author`:** Має `post.submit` і `project.submit`. Пише чернетки в `/me` та надсилає їх на перевірку без прямої публікації.
- **`maintainer`:** Довірений автор із правами `*.publish_direct`.
- **`moderator`:** Має `moderation.review` лише в `/_sysadmin/moderation` (`403` на ролях, налаштуваннях, модулях і користувачах).

## 2. Як стати автором

1. Отримайте код-запрошення для ролі `author` (або зареєструйтеся при `registration_mode = open`).
2. Збережіть 8 одноразових кодів відновлення після `/register` і відкрийте `/me`.
3. Натисніть **Новий пост** (`/me/posts/new`) або **Новий проєкт** (`/me/projects/new`, якщо увімкнено `constructs`).
4. Перевірте живий перегляд Markdown, заповніть базове SEO та надішліть на перевірку.
5. Відстежуйте коментарі модератора у `/me`. Правка вже опублікованого запису створює нову ревізію, не змінюючи публічну сторінку до схвалення.

```bash
# Assign author role via SQLite/UI or invite flow, then verify permissions
go test ./internal/rbac/...
```

## 3. Як перевіряти заявки

1. Увійдіть через `<ADMIN_PATH>/login` з роллю `moderator` або `admin`.
2. Фільтруйте чергу або перемикайтесь клавішами (`j`/`k`, `a`, `c`, `r`, `?`).
3. Перевірте прапорці автоперевірки та рядковий diff для ревізій.
4. Схваліть, запросіть правки (коментар обов'язковий) або відхиліть (причина обов'язкова).
5. Опрацьовуйте скарги на вкладці **Скарги** з можливістю повного відкату кожної дії.

## 4. Пов'язана документація

- [Модуль `moderation`](modules/moderation.md) | [Модуль `accounts`](modules/accounts.md) | [Модуль `rbac`](modules/rbac.md) | [Модуль `comments`](modules/comments.md) | [Модуль `reactions`](modules/reactions.md) | [Модуль `notifications`](modules/notifications.md)
- [Модель безпеки](SECURITY.md) | [Довідник конфігурації](CONFIGURATION.md)
