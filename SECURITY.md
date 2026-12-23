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

For operator deployment hardening, Origin IP protection, dual session isolation, and RBAC details, see:

- [Security Model, Sessions, RBAC, and Privacy](docs/en/SECURITY.md)
- [Hide Origin IP and OPSEC Guide](docs/en/HIDE-ORIGIN-IP.md)
