[English](../en/SECURITY.md) | [Русский](../ru/SECURITY.md) | [Français](../fr/SECURITY.md) | [Español](../es/SECURITY.md) | [Deutsch](../de/SECURITY.md) | [Українська](../uk/SECURITY.md) | [日本語](../ja/SECURITY.md)

# Security Model, Sessions, RBAC, and Privacy

SimpleCMS isolates public account sessions from operator administration, enforces unified RBAC permissions, and avoids leaking server origin IPs or visitor tracking identifiers.

## 1. Dual Session Isolation and Hidden Admin Path

- **Admin sessions (`simplecms_session`):** `HttpOnly`, `SameSite=Strict`, bound strictly to `<ADMIN_PATH>` (`SIMPLECMS_ADMIN_PATH`).
- **User sessions (`simplecms_user_session`):** `HttpOnly`, `SameSite=Lax`, signed with an independent HMAC secret (`user_session_secret`). A user session cookie never unlocks `<ADMIN_PATH>`.
- **Zero disclosure:** `/login`, `/register`, `/recover`, and `/me` never render links or redirects pointing to `SIMPLECMS_ADMIN_PATH`.

## 2. RBAC Enforcement and Self-Lockout Protection

- All authorization checks route through `rbac.Service.Can(ctx, user, perm, resource)` and template `{{if can .User "perm"}}`; direct `.Role` string comparisons are blocked by automated AST tests.
- Modifying or deleting roles rejects stripping `role.manage` if zero active administrators would keep access (`ErrSelfLockout`).

## 3. Passwords, Rate Limits, Vault, and Recovery Codes

- Passwords require `>= 10` characters, upper/lower/digits, check against a built-in common-password denylist, and hash with Argon2id.
- Login/registration enforces dual per-salted-IP-hash and per-account rate limiting with progressive cooldown backoff plus optional Cloudflare Turnstile verification.
- Optional user emails encrypt via AES-256-GCM (HKDF from `SIMPLECMS_SECRET`); offline resets consume single-use SHA-256 recovery codes (`POST /recover`).

## 4. External SMTP OPSEC and GDPR Data Portability

- Outbound mail requires an external SMTP relay (`SIMPLECMS_SMTP_HOST`) and blocks loopback/private hosts (`127.0.0.1`, `localhost`, `10.0.0.0/8`) so `Received:` headers never reveal the origin VPS IP.
- `/me/export` delivers a JSON archive with zero password hashes or secrets; `/me/delete` cascades sessions, recovery codes, and roles while letting users keep or purge authored posts.

## 5. Threat Model and Operator Responsibilities

| Threat / Asset | Protected by SimpleCMS | Remaining Operator Responsibility |
| :--- | :--- | :--- |
| Brute-force & account takeover | Argon2id hashes, denylist, dual rate limiters, Turnstile fail-closed, `HttpOnly` signed cookies | Choose strong passwords (`>= 10` chars), keep HTTPS & `SIMPLECMS_SECURE_COOKIES=true` |
| XSS, CSRF, SQLi, IDOR, open redirect | Parameterized SQLite queries, `bluemonday` sanitization, strict `script-src 'self'` CSP, session-bound CSRF, RBAC `Can(...)` ownership checks | Avoid disabling core middleware; audit custom modules/scenes against `CONTRIBUTING.md` |
| Origin VPS IP discovery | `X-Origin-Auth` constant-time Origin Lock, Tunnel-compatible loopback mode, stripped server banners, zero raw IP logs, external SMTP relay rule | Move DNS to Cloudflare before first VPS boot, restrict `:80/:443` via `DOCKER-USER`/cloud firewall, run [Hide Origin IP](HIDE-ORIGIN-IP.md) checks |
| Secret leakage & backups | Encrypted vault (`SIMPLECMS_SECRET`), redacted `/me/export` and SSE streams, secret-free telemetry | Store strong `SIMPLECMS_SECRET` safely, encrypt off-site backups, report vulnerabilities per [SECURITY.md](../../SECURITY.md) |

```bash
go test -v ./internal/rbac ./internal/accounts
go test -v ./internal/server -run TestAccountsRBACFullLifecycleE2E
```
