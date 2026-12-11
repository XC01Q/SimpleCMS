# Contributing Translations & Localization (i18n)

SimpleCMS supports **7 languages**: `en` (base & fallback), `ru`, `fr`, `es`, `de`, `uk`, and `ja`.

> **Community Note:** While all 7 UI locales and documentation sets are checked programmatically for completeness, placeholder safety, and terminology consistency against [GLOSSARY.md](GLOSSARY.md), translations may be refined further by native speakers. Pull requests improving phrasing, idiomatic clarity, or technical style are welcome!

## Structure

- Embedded UI catalogs: `web/locales/<lang>.json`
- Glossary: `docs/i18n/GLOSSARY.md`
- Documentation per language: `docs/<lang>/` (`en`, `ru`, `fr`, `es`, `de`, `uk`, `ja`)

## How to Submit a Translation Improvement

1. Check [GLOSSARY.md](GLOSSARY.md) to keep protocol/module names consistent (`DATALOGS`, `CONSTRUCTS`, `Origin Lock`, `Turnstile`, `IndexNow`, etc.).
2. Preserve all `{placeholder}` tokens verbatim in JSON values (for example `{count}`, `{name}`, `{slug}`).
3. For Slavic locales (`ru`, `uk`), maintain `.one`, `.few`, and `.many` plural variants; for `ja`, keep `.other` unified while preserving matching JSON keys.
4. Run verification before opening a PR:
   ```bash
   go test ./internal/i18n/...
   ./scripts/check-i18n.sh
   ./scripts/check-docs.sh
   ```
