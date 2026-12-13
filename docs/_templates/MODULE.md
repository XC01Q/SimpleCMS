# Module Documentation Template

Copy this template to `docs/<lang>/modules/<id>.md` for all 7 supported languages (`en`, `ru`, `fr`, `es`, `de`, `uk`, `ja`). Keep section order identical across all 7 languages and keep fenced code blocks, CLI commands, environment variables, filenames, and URLs untranslated and byte-identical.

Add this 7-language header on line 1 (replacing `<id>` with the module slug):

```markdown
[English](../../en/modules/<id>.md) | [Русский](../../ru/modules/<id>.md) | [Français](../../fr/modules/<id>.md) | [Español](../../es/modules/<id>.md) | [Deutsch](../../de/modules/<id>.md) | [Українська](../../uk/modules/<id>.md) | [日本語](../../ja/modules/<id>.md)
```

---

# `<MODULE_ID>` — `<Module Title>`

Short 1-2 sentence overview of the module.

## 1. What It Does

- Core capabilities and responsibilities of the module.
- How it integrates with `internal/domain` events or existing modules.

## 2. Who It Is For

- Target users or operators (admins, authors, readers, API consumers) and recommended deployment scenarios.

## 3. Enabling and Disabling

- How to toggle via `/setup` presets, `<ADMIN_PATH>/settings`, or CLI/config.
- Required prerequisites (if any).

```bash
# Example CLI/verification command (keep identical across all 7 languages)
./simplecms module list
```

## 4. Settings

| Key | Allowed Values | Default | Description |
| :--- | :--- | :--- | :--- |
| `module_<id>_enabled` | `true` / `false` | `false` | Enables or disables the module at runtime. |

## 5. Environment Variables

Document any module-specific variables here **and** in `.env.example` + all 7 `docs/<lang>/CONFIGURATION.md` files. Write `None` if no new variables are added.

| Variable | Default | Required | Description |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_<VAR>` | `""` | No | Example variable description. |

## 6. Permissions

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `<id>.read` | Admin, Editor | Read module resources. |
| `<id>.write` | Admin | Mutate module settings and data (with CSRF + ownership check). |

## 7. Routes

| Method | Path | Auth / Permission | Behavior When Disabled |
| :--- | :--- | :--- | :--- |
| `GET` | `/<id>` | Public | Plain `404 Not Found` |
| `POST` | `<ADMIN_PATH>/<id>` | Auth + CSRF + `<id>.write` | Plain `404 Not Found` |

## 8. Privacy and IP

- Cookies set (if any; prefer zero cookies on public pages).
- IP handling (daily-salted SHA-256 hashes only; raw IPs never stored).
- Outbound network requests (host allowlists, neutral User-Agent, timeouts, no redirects, opt-out toggle).

## 9. Common Scenarios

1. **Scenario 1:** Step-by-step operator workflow.
2. **Scenario 2:** Integration or preset usage example.

## 10. Troubleshooting

- **Symptom:** Likely cause and exact verification/fix command.

## 11. Data Lifecycle on Disable or Removal

- What happens to database tables, uploaded files, and cached artifacts when disabled (preserved by default).
- Safe manual purge or export procedure if complete removal is needed.

## 12. Related Modules

- Link related module docs or core guides (for example `CONFIGURATION.md` or `CLOUDFLARE.md`).
