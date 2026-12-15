[English](../../en/modules/rbac.md) | [Русский](../../ru/modules/rbac.md) | [Français](../../fr/modules/rbac.md) | [Español](../../es/modules/rbac.md) | [Deutsch](../../de/modules/rbac.md) | [Українська](../../uk/modules/rbac.md) | [日本語](../../ja/modules/rbac.md)

# `rbac` — ロールベースアクセス制御 (`rbac`)

複数ロール対応の RBAC（`reader` / `author` / `maintainer` / `moderator` / `admin`）、統合 `can(ctx, user, perm, res)` 判定、自己ロックアウト防止を提供します。

## 1. モジュールの役割

- 複数ロール対応の RBAC（`reader` / `author` / `maintainer` / `moderator` / `admin`）、統合 `can(ctx, user, perm, res)` 判定、自己ロックアウト防止を提供します。
- SQLite で `roles` / `permissions` / `role_permissions` / `user_roles` を管理し、既存管理者を自動移行しつつロール名直書きの権限バイパスを禁止します。

## 2. 対象ユーザー

- 複数の執筆者・モデレーター・独自権限ロールを運用するサイト管理者向けです。

## 3. 有効化と無効化

- `community` および `full` プリセットで有効化され、`/_sysadmin/modules` や `SIMPLECMS_MODULES` でも切り替え可能です（依存: `core`）。

```bash
go test -v ./internal/rbac/...
```

## 4. 設定項目

| Key | Allowed Values | Default | Description |
| :--- | :--- | :--- | :--- |
| — | — | — | Configured via roles & permissions UI at `/_sysadmin/roles` |

## 5. 環境変数

| Variable | Default | Required | Description |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_PRESET` | `blog` | No | Set `community` or `full` to enable `rbac` by preset |

## 6. 権限一覧

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `role.manage` | `admin` | Create/edit/delete roles and assign or revoke user roles |

## 7. ルート一覧

| Method | Path | Auth / Permission | Behavior When Disabled |
| :--- | :--- | :--- | :--- |
| `GET` | `/_sysadmin/roles` | Admin + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/create` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/{name}/update` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/{name}/delete` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/assign` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/revoke` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |

## 8. プライバシーと IP の扱い

- Cookie および IP アドレスは保存しません。
- すべてのロール変更は `audit_log` へ記録されます。

## 9. よくある利用シナリオ

1. `community` プリセットを適用し、`/_sysadmin/roles` でカスタムロールを作成します。
2. 1 人のユーザーに複数ロールを割り当てて権限を合算します。

## 10. トラブルシューティング

- **自己ロックアウト警告：** 有効な `role.manage` 保持者が 0 人になる操作は拒否されます。

## 11. 無効化・削除時のデータ保護

`rbac` を無効化すると `/_sysadmin/roles` は `404` を返し、SQLite のロールデータは保持されます。

## 12. 関連モジュール

- [`accounts`](accounts.md)
- [`core`](core.md)
- [SECURITY.md](../SECURITY.md) | [MODULES.md](../MODULES.md)
