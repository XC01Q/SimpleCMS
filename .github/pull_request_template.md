## Summary

<!-- Describe what this PR changes, which module or subsystem it affects, and justify any new Go dependency if added. -->

## Verification Checklist

- [ ] Architecture boundaries in [`CONTRIBUTING.md`](../CONTRIBUTING.md) respected (no cross-module internal imports, disabled modules return `404` and preserve stored data)
- [ ] `make scripts-check` passes (shell syntax, `shellcheck`, i18n keys, doc link/anchor/parity checks)
- [ ] `make ci` passes (`go vet`, `golangci-lint`, `govulncheck`, `gosec`, `gitleaks`, `go test -race`, `build`)
- [ ] Security checked: parameterized SQL, CSRF on all mutations, authentication + ownership checks, rate limits on public POST routes, strict CSP preserved, zero leaked secrets
- [ ] Privacy checked: neutral `User-Agent`, short timeouts, and host allowlists on outbound calls; no raw IPs persisted; placeholders only
- [ ] Translations updated across all 7 languages (`en`, `ru`, `fr`, `es`, `de`, `uk`, `ja`) with no hardcoded UI text
- [ ] Documentation updated (`docs/<lang>/modules/<id>.md` across all 7 languages and `CONFIGURATION.md` / `.env.example` parity where applicable)
- [ ] Unit, E2E (`httptest`), and negative security tests added; zero `TODO` / `FIXME` / stubs
- [ ] Static asset budgets preserved (zero Node.js / npm / frontend bundlers)

See [`CONTRIBUTING.md`](../CONTRIBUTING.md) for local setup and commit conventions.
