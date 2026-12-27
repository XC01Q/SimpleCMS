# Security Policy

## Supported Versions

| Version | Supported |
| :--- | :--- |
| `1.0.x` (pre-release) | Yes |
| `< 1.0` | No |

## Reporting a Vulnerability

If you discover a security vulnerability in **SimpleCMS**, please report it privately rather than opening a public GitHub issue:

- **Contact:** `security@example.com` (maintainer placeholder — replace with the maintainer's security alias before public distribution, or when deploying a fork or downstream distribution).
- **What to include:** affected version or commit hash, reproduction steps or proof-of-concept request (`httptest` or HTTP trace without live secrets), affected endpoint/module, and potential impact.
- **Response targets:** initial acknowledgement within **72 hours**, triage assessment within **7 days**, and coordinated disclosure after a patched release and advisory are ready.

## Security Controls Overview

- **TOTP 2FA & Recovery:** Optional SHA-1 6-digit TOTP with AES-256-GCM encrypted secrets, `±1` skew with step replay protection, 10 single-use hashed recovery codes, distributed SQL atomic attempt limiting (`ReserveAuthChallengeAttempt`) with expired challenge pruning, global `admin_require_2fa` policy, revocation of other sessions on 2FA disable (`DeleteByUserIDExcept`), and emergency CLI reset (`./simplecms 2fa reset --user <username>`) that revokes active sessions.
- **OAuth 2.0 / OIDC:** `google`, `github`, `microsoft`, and generic `oidc` with PKCE S256, CSRF state cookies, full ID token verification, SSRF-safe transport, strict `(provider, subject)` mapping (no email auto-linking), POST-only account linking (CSRF + `confirm_password`, `GET ?purpose=link` rejected), hardened unlinking (`confirm_password`, `totp_code` when 2FA enabled, atomic DB-level `DeleteUserIdentityIfNotLast` guard), and 2FA-after-OAuth enforcement.
- **Admin Route Hardening:** Customizable admin prefix (`SIMPLECMS_ADMIN_PATH`), optional concealment mode (`SIMPLECMS_ADMIN_CONCEAL`, defense-in-depth only), fail-closed IPv4/IPv6/CIDR allowlisting (`SIMPLECMS_ADMIN_IP_ALLOWLIST`) with self-lockout prevention, server-side RBAC admin nav gating (`WithAdminNav` hides the admin button and path from non-admins), strict `403`/`404` isolation for non-admin sessions, `401` for unauthenticated mutating/HTMX/SSE/API requests, session revocation on demotion, and emergency CLI recovery (`./simplecms ipallow disable`, `./simplecms admin-path reset`).
- **Media Privacy & Upload Limits:** Configurable `SIMPLECMS_MAX_UPLOAD_BYTES` (default `5 MiB`, clamped `64 KiB..50 MiB`), magic-byte/MIME validation and re-encoding, orphan cleanup on replace/delete, and public-access gating (`IsMediaPubliclyAccessible`) preventing draft/pending-only post covers, unpublished construct assets, or private profile avatars from leaking publicly.
- **Hardened Backups:** Archives scrub plaintext signing secrets and omit live sessions, auth challenges, OAuth states, `.env`, and `SIMPLECMS_SECRET`; restores reject direct cross-engine archives, verify SHA-256 checksums, enforce zip-slip/symlink/bomb limits, run live in-place SQLite `PRAGMA integrity_check`, `PRAGMA foreign_key_check`, schema-version compatibility checks, and orphan runtime row pruning with automatic rollback on failure, and take a pre-restore safety snapshot.
- **CI Supply-Chain Hardening:** GitHub Actions workflows pin actions to full 40-character commit SHAs, set `persist-credentials: false`, use least-privilege `permissions:`, verify downloaded tool archives with SHA-256 checksums, and run with zero `continue-on-error` bypasses.

For operator deployment hardening, Origin IP protection, dual session isolation, and RBAC details, see:

- [Authentication, 2FA, OAuth & Admin Route Hardening](docs/AUTHENTICATION.md)
- [Backups & Restore](docs/BACKUPS.md)
- [Database Engines & Portability](docs/DATABASE.md)
- [Security Model, Sessions, RBAC, and Privacy](docs/en/SECURITY.md)
- [Hide Origin IP and OPSEC Guide](docs/en/HIDE-ORIGIN-IP.md)
