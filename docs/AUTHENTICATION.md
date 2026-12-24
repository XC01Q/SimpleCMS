# Authentication, 2FA, OAuth & Admin Route Hardening

SimpleCMS separates administrator authentication from public community accounts and layers optional TOTP two-factor authentication, OAuth 2.0 / OIDC sign-in, configurable admin routes, concealment mode, and IP allowlisting. Security controls are managed in `<ADMIN_PATH>/security` and via environment variables.

## Core Session & Password Security

- **Dual isolated sessions:** Admin and public user sessions use separate `HttpOnly` cookies (`SameSite=Strict` for admin, `SameSite=Lax` for public users) and separate server-side tables (`sessions` and `user_sessions`). Active session totals in `<ADMIN_PATH>/security` use real non-expired database counts (`CountActive` / `CountActiveByUser`).
- **Password hashing:** Passwords are hashed with **Argon2id** (`internal/auth/password.go`) and checked against a built-in common-password list.
- **CSRF protection:** Every mutating route (`POST`, `PUT`, `PATCH`, `DELETE`), including HTMX requests, requires a valid session-bound CSRF token.
- **Rate limiting:** Login, registration, setup, and `/api/cli` endpoints enforce per-IP rate limits using daily-salted SHA-256 hashes (raw visitor IPs are never persisted).
- **Uniform errors:** Failed logins return identical messages regardless of whether an account exists.

## TOTP Two-Factor Authentication (2FA)

Implemented in [`internal/auth/totp.go`](../internal/auth/totp.go) (requires `SIMPLECMS_SECRET` so the AES-256-GCM vault is enabled to encrypt TOTP secrets at rest):

- **Enrollment:** Generates a 6-digit SHA-1 TOTP secret (30-second period) and returns both a CSP-safe PNG `data:` QR code and a manual setup key. Activation occurs only after confirming a valid first code.
- **Skew & replay protection:** Accepts a `±1` time-step skew window and stores `last_used_step` atomically, rejecting any code from the same or an earlier step (`ErrTOTPReplay`).
- **Recovery codes:** Activating 2FA generates **10 single-use recovery codes** shown once in plaintext and stored only as hashes. Each code is consumed atomically on use.
- **Challenge limits:** Login 2FA challenges expire after **5 minutes** and lock after **5 failed attempts**. Attempt accounting is enforced atomically in SQL (`ReserveAuthChallengeAttempt` — `BEGIN IMMEDIATE` on SQLite and row-level conditional `UPDATE` with `RowsAffected` / `FOR UPDATE` follow-up on PostgreSQL and MySQL) so limits hold across multi-node deployments. Expired challenges are pruned automatically via `PruneExpiredAuthChallenges`.
- **Global policy (`admin_require_2fa`):** Administrators can enforce 2FA for all admin accounts from `<ADMIN_PATH>/security`.
- **Disable & recovery:** Normal 2FA removal requires password re-authentication and revokes all other sessions for the user via `DeleteByUserIDExcept` while keeping the current session active. If an administrator loses both their authenticator app and recovery codes, run the emergency CLI command against the database (which also revokes all active sessions for that user):

```bash
./simplecms 2fa reset --user <username>
```

## OAuth 2.0 & OpenID Connect (OIDC)

Implemented in [`internal/oauth/`](../internal/oauth/) and [`internal/handler/oauth_handler.go`](../internal/handler/oauth_handler.go):

- **Supported providers:** `google` (OIDC), `github` (OAuth 2.0), `microsoft` (OIDC; validates tenant issuer URLs), and generic `oidc` (any HTTPS public issuer supporting discovery).
- **CSRF & PKCE:** Login and link flows use **PKCE S256** and a single-use `HttpOnly`, `SameSite=Lax` state cookie (`simplecms_oauth_state`, 10-minute TTL).
- **OIDC token verification:** Validates ID token signature, issuer (`iss`), audience (`aud`), expiry (`exp`), and `nonce`.
- **SSRF protection:** Outbound provider requests use a safe transport, neutral `User-Agent` (`SimpleCMS/1.0`), 10-second timeout, disabled redirects, and public-host/HTTPS validation (loopback HTTP is rejected outside tests).
- **Strict identity mapping:** External accounts are keyed strictly by `(provider, subject)`. SimpleCMS **never auto-links accounts by email address**.
- **POST-only account linking:** Initiating a link requires `POST <ADMIN_PATH>/security/oauth/link/{provider}` with a valid CSRF token and `confirm_password` (when the user has a local password). Legacy `GET /auth/{provider}/login?purpose=link` and `GET` link initiation requests are rejected. Because strict CSP `form-action 'self'` blocks cross-origin `302` redirects after form `POST` submissions in Chromium, `POST` link initiation responds with a `200 OK` HTML meta-refresh trampoline (`Referrer-Policy: no-referrer`, `Cache-Control: no-store`, zero inline scripts). Cancelled or failed callbacks while authenticated redirect back to `<ADMIN_PATH>/security?err=oauth_failed`.
- **Hardened unlinking & atomic last-method guard:** Unlinking an external provider requires `confirm_password` (when a local password exists) and `totp_code` (when 2FA is enabled). Removal executes through an atomic database-level `DeleteUserIdentityIfNotLast` check (`ErrLastLoginMethod`) to prevent concurrent or multi-node requests from leaving an account with zero login methods.
- **2FA-after-OAuth:** If an account has TOTP 2FA enabled (or `admin_require_2fa` applies), OAuth sign-in creates a 2FA challenge instead of a full session and completes login only after the TOTP or recovery code check succeeds.

> **Callback URL format:** `<BASE_URL>/auth/<provider>/callback` (for example, `https://example.com/auth/github/callback`).
>
> **Browser verification note:** Verified end-to-end in Google Chrome `159.0.8154.113` (POST link → meta-refresh trampoline → mock OIDC approve → linked → unlink, zero CSP/console errors). Safari has not been verified locally.

## Configurable Admin Route & Concealment Mode

- **Prefix configuration:** Set `SIMPLECMS_ADMIN_PATH` (default `/_sysadmin`) or change it in `<ADMIN_PATH>/security` when not locked by environment variable.
- **Validation (`config.ValidateAdminPath`):** Requires a leading `/`, max length 64 bytes, only `[a-zA-Z0-9/_-]`, no `..`, `//`, whitespace, CR/LF, backslashes, `?`, or `#`, and rejects reserved prefixes (`/static`, `/media`, `/api`, `/datalogs`, `/constructs`, `/login`, `/register`, `/logout`, `/me`, `/setup`, `/comments`, `/reactions`, `/reports`, `/metrics`, `/rss.xml`, `/atom.xml`, `/sitemap.xml`, `/robots.txt`, `/llms.txt`, `/og`, `/auth`, `/.well-known`, and language prefixes `/en`, `/ru`, `/fr`, `/es`, `/de`, `/uk`, `/ja`).
- **Concealment mode (`SIMPLECMS_ADMIN_CONCEAL` / `admin_conceal`):** When enabled, unauthenticated requests to admin routes and the legacy `/_sysadmin` path return plain uniform `404 Not Found` instead of redirecting to login.

> **Important:** A custom admin path and concealment mode are **defense-in-depth only** — they reduce automated scanner noise and are **not** a substitute for strong passwords, 2FA, CSRF protection, and RBAC.

## Admin IP Allowlisting

Implemented in [`internal/security/ipallow.go`](../internal/security/ipallow.go):

- **Configuration:** Set `SIMPLECMS_ADMIN_IP_ALLOWLIST` (comma- or newline-separated IPv4, IPv6, and CIDR entries) or configure in `<ADMIN_PATH>/security` (`admin_ip_allowlist_enabled`, `admin_ip_allowlist_cidrs`).
- **Normalization & fail-closed behavior:** IPv4-mapped IPv6 addresses are normalized to IPv4. When enabled with entries, invalid or empty client IPs are denied.
- **Trusted proxy requirement:** Behind Caddy, Docker bridges, or Cloudflare, ensure `SIMPLECMS_TRUSTED_PROXIES` accurately matches your upstream proxy CIDRs so the effective client IP is resolved correctly.
- **Self-lockout prevention:** Enabling an allowlist in the admin UI requires the caller's current visible IP to match one of the configured entries (`ValidateSelfIncluded`).

## Emergency CLI Recovery

Run these commands on the server host with access to the database and matching `.env` / environment variables:

```bash
# Disable TOTP 2FA and remove recovery codes for a specific user
./simplecms 2fa reset --user <username>

# Disable admin IP allowlist enforcement in the database
./simplecms ipallow disable

# Reset custom admin_path to /_sysadmin and disable admin_conceal
./simplecms admin-path reset

# Disable Cloudflare Turnstile enforcement in the database
./simplecms turnstile disable
```

Note: If `SIMPLECMS_ADMIN_PATH`, `SIMPLECMS_ADMIN_CONCEAL`, or `SIMPLECMS_ADMIN_IP_ALLOWLIST` is set via environment variable, update or unset the environment variable and restart SimpleCMS as well.

## Related Documentation

- [Security Model & RBAC](en/SECURITY.md)
- [Accounts & Moderation](en/ACCOUNTS.md)
- [Configuration Reference](en/CONFIGURATION.md)
- [Backups & Restore](BACKUPS.md)
