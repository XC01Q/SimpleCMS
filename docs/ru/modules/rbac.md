[English](../../en/modules/rbac.md) | [Русский](../../ru/modules/rbac.md) | [Français](../../fr/modules/rbac.md) | [Español](../../es/modules/rbac.md) | [Deutsch](../../de/modules/rbac.md) | [Українська](../../uk/modules/rbac.md) | [日本語](../../ja/modules/rbac.md)

# `rbac` — Ролевая модель доступа (`rbac`)

Реализует многоролевой контроль доступа (`reader`, `author`, `maintainer`, `moderator`, `admin`), единую проверку `can(ctx, user, perm, res)` в обработчиках и шаблонах и защиту от самоблокировки.

## 1. Что делает модуль

- Реализует многоролевой контроль доступа (`reader`, `author`, `maintainer`, `moderator`, `admin`), единую проверку `can(ctx, user, perm, res)` в обработчиках и шаблонах и защиту от самоблокировки.
- Хранит `roles`, `permissions`, `role_permissions` и `user_roles` в SQLite, автоматически мигрирует существующего администратора, синхронизирует права других модулей и запрещает обход `Can(...)` по имени роли.

## 2. Для кого предназначен

- Администраторы узла с несколькими авторами, модераторами и кастомными ролями.

## 3. Включение и отключение

- Включается в пресетах `community` и `full`, а также через `/_sysadmin/modules` и `SIMPLECMS_MODULES`. Зависит от `core`.

```bash
go test -v ./internal/rbac/...
```

## 4. Настройки

| Key | Allowed Values | Default | Description |
| :--- | :--- | :--- | :--- |
| — | — | — | Configured via roles & permissions UI at `/_sysadmin/roles` |

## 5. Переменные окружения

| Variable | Default | Required | Description |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_PRESET` | `blog` | No | Set `community` or `full` to enable `rbac` by preset |

## 6. Права доступа

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `role.manage` | `admin` | Create/edit/delete roles and assign or revoke user roles |

## 7. Маршруты

| Method | Path | Auth / Permission | Behavior When Disabled |
| :--- | :--- | :--- | :--- |
| `GET` | `/_sysadmin/roles` | Admin + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/create` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/{name}/update` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/{name}/delete` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/assign` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/revoke` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |

## 8. Приватность и IP

- Не устанавливает cookie и не собирает IP-адреса.
- Все изменения ролей фиксируются в `audit_log` без секретов.

## 9. Типовые сценарии

1. Выберите пресет `community` и создайте кастомную роль в `/_sysadmin/roles`.
2. Выдайте пользователю несколько ролей (например `author` и `moderator`) для объединения прав.

## 10. Диагностика и устранение неполадок

- **Ошибка самоблокировки:** система запрещает снимать последнее активное право `role.manage`.

## 11. Жизненный цикл данных при отключении или удалении

При выключении `rbac` маршруты `/_sysadmin/roles` возвращают `404`, все таблицы ролей в SQLite сохраняются нетронутыми.

## 12. Связанные модули

- [`accounts`](accounts.md)
- [`core`](core.md)
- [SECURITY.md](../SECURITY.md) | [MODULES.md](../MODULES.md)
