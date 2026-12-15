[English](../../en/modules/rbac.md) | [Русский](../../ru/modules/rbac.md) | [Français](../../fr/modules/rbac.md) | [Español](../../es/modules/rbac.md) | [Deutsch](../../de/modules/rbac.md) | [Українська](../../uk/modules/rbac.md) | [日本語](../../ja/modules/rbac.md)

# `rbac` — Рольова модель доступу (`rbac`)

Забезпечує багаторольовий RBAC (`reader`, `author`, `maintainer`, `moderator`, `admin`), єдину функцію `can(ctx, user, perm, res)` у коді й шаблонах та захист від самоблокування.

## 1. Що робить модуль

- Забезпечує багаторольовий RBAC (`reader`, `author`, `maintainer`, `moderator`, `admin`), єдину функцію `can(ctx, user, perm, res)` у коді й шаблонах та захист від самоблокування.
- Керує таблицями `roles`, `permissions`, `role_permissions` і `user_roles` у SQLite, зберігає наявного адміна й забороняє обхід `Can(...)` за назвою ролі.

## 2. Для кого призначений

- Адміністратори вузла з командою авторів, модераторів і власними ролями.

## 3. Увімкнення та вимкнення

- Активується пресетами `community` і `full` або перемикачем у `/_sysadmin/modules` та `SIMPLECMS_MODULES`. Залежить від `core`.

```bash
go test -v ./internal/rbac/...
```

## 4. Налаштування

| Key | Allowed Values | Default | Description |
| :--- | :--- | :--- | :--- |
| — | — | — | Configured via roles & permissions UI at `/_sysadmin/roles` |

## 5. Змінні середовища

| Variable | Default | Required | Description |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_PRESET` | `blog` | No | Set `community` or `full` to enable `rbac` by preset |

## 6. Права доступу

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `role.manage` | `admin` | Create/edit/delete roles and assign or revoke user roles |

## 7. Маршрути

| Method | Path | Auth / Permission | Behavior When Disabled |
| :--- | :--- | :--- | :--- |
| `GET` | `/_sysadmin/roles` | Admin + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/create` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/{name}/update` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/{name}/delete` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/assign` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/revoke` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |

## 8. Приватність і IP

- Жодних cookie чи збереження IP.
- Усі зміни фіксуються в `audit_log` без секретів.

## 9. Типові сценарії

1. Оберіть пресет `community` і створіть роль на `/_sysadmin/roles`.
2. Призначте користувачу кілька ролей для об'єднання прав.

## 10. Діагностика та вирішення проблем

- **Помилка самоблокування:** неможливо зняти останнє активне право `role.manage`.

## 11. Життєвий цикл даних після вимкнення або видалення

Вимкнення `rbac` повертає `404` на `/_sysadmin/roles` і повністю зберігає таблиці SQLite.

## 12. Пов'язані модулі

- [`accounts`](accounts.md)
- [`core`](core.md)
- [SECURITY.md](../SECURITY.md) | [MODULES.md](../MODULES.md)
