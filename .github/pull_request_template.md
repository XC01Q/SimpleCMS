## Summary

<!-- Describe what this PR changes, which module or prompt stage it belongs to, and justify any new Go dependency if added. -->

## Definition of Done (`AGENTS.md`)

- [ ] Rules in [`AGENTS.md`](../AGENTS.md) respected (no cross-module internal imports, disabled modules return `404` and preserve data)
- [ ] `make ci` passes locally (`vet`, `lint`, `sec-check`, `test -race`, `scripts-check`, `build`)
- [ ] All GitHub Actions CI jobs pass (zero `continue-on-error` or skipped checks)
- [ ] Security checked: parameterized SQL, CSRF on all mutations, Auth + IDOR ownership check, rate limits on public POSTs, CSP untouched, zero leaked secrets
- [ ] Privacy checked: neutral User-Agent/timeouts/host allowlists on outbound calls, no raw IPs persisted, placeholders only
- [ ] i18n complete across all 7 languages (`en, ru, fr, es, de, uk, ja`) with `make i18n-check` passing and zero hardcoded UI text
- [ ] Documentation updated (`docs/<lang>/modules/<id>.md` across all 7 languages, `CONFIGURATION.md` + `.env.example` parity, `make docs-check` passing)
- [ ] Unit + E2E (`httptest`) + negative security tests added (`>= 80%` coverage on security-critical packages)
- [ ] Zero `TODO` / `FIXME` / stubs; reversible migrations tested on existing data
- [ ] Asset/JS budgets and Lighthouse `Performance`/`Accessibility` baselines preserved
- [ ] Final summary follows [`docs/_templates/PROMPT-REPORT.md`](../docs/_templates/PROMPT-REPORT.md)
