[English](../en/HIDE-ORIGIN-IP.md) | [Русский](../ru/HIDE-ORIGIN-IP.md) | [Français](../fr/HIDE-ORIGIN-IP.md) | [Español](../es/HIDE-ORIGIN-IP.md) | [Deutsch](../de/HIDE-ORIGIN-IP.md) | [Українська](../uk/HIDE-ORIGIN-IP.md) | [日本語](../ja/HIDE-ORIGIN-IP.md)

# Hide Origin IP and OPSEC Guide

Practical guide to concealing your origin server IP behind Cloudflare and minimizing HTTP, DNS, TLS, and repository fingerprints.

## 1. Threat Model: How Origin IPs Leak

Even behind Cloudflare, automated scanners and adversaries discover VPS IPs through six common channels:

1. **Internet-wide IPv4 scanning (Shodan, Censys, ZMap):** bots probe `:80`, `:443`, and `:8080`, matching site titles, favicons, TLS certs, or `/api/health`.
2. **Certificate Transparency logs (crt.sh):** issuing even one public Let's Encrypt certificate directly from the VPS binds your domain and origin IP in append-only CT logs.
3. **Historical DNS records (SecurityTrails, ViewDNS):** creating a single unproxied `A`/`AAAA` record before Cloudflare permanently records your server IP.
4. **Mail and subdomains:** `MX`, `SPF` (`ip4:...`), or grey-cloud records (`mail.`, `direct.`, `dev.`) expose your host directly.
5. **HTTP response fingerprints:** `Server`, `X-Powered-By`, `<meta name="generator">`, predictable `/_sysadmin` URLs, distinct `401`/`403` error templates, or verbose health endpoints.
6. **Outbound server requests:** external Construct healthchecks, IndexNow pings, or API calls originate from your server IP unless disabled or routed carefully.

## 2. First-Run Order and Checklist

Once an origin IP appears in DNS history, CT logs, or mail headers, the only clean remedy is migrating to a fresh IP/VPS. Follow this exact order before DNS goes live:

- [ ] **1.** Provision a fresh VPS with a clean IP never linked to your domain.
- [ ] **2.** Move domain nameservers to Cloudflare **without** creating any unproxied DNS records.
- [ ] **3.** Configure provider Cloud Firewall and host `DOCKER-USER`:
  - **Tunnel mode:** block inbound `80`, `443`, `8080` completely (keep SSH only via key auth or VPN/Tailscale).
  - **Proxy mode:** block `8080`, restrict `80`/`443` solely to Cloudflare `ips-v4` and `ips-v6`.
- [ ] **4.** Set strong `SIMPLECMS_SECRET`, randomize `SIMPLECMS_ADMIN_PATH` (for example `/_k9m2p7-console`), and enable `tunnel` or `proxy` (`Caddyfile.cloudflare` + `X-Origin-Auth` + Origin CA).
- [ ] **5.** Boot SimpleCMS and complete `/setup` immediately (after completion `/setup` permanently returns `404`).
- [ ] **6.** Verify from a separate host using `scripts/check-origin.sh`.

```bash
./scripts/check-origin.sh --ip=203.0.113.10 --domain=example.com
```

## 3. Firewall Rules: Cloud Firewall, DOCKER-USER, and UFW Warning

> **UFW Warning:** Docker writes `NAT` and `FORWARD` chains (`DOCKER`, `PREROUTING`) directly into `iptables`/`nftables`, **bypassing the `INPUT` chain managed by UFW**. A port published in Compose remains reachable on the internet even when `ufw deny 443` is enabled.

Always enforce two layers:

1. **Host Provider Cloud Firewall:** drops unwanted packets before reaching your VM network interface (allow only SSH in `tunnel` mode; allow only Cloudflare IPv4/IPv6 + SSH in `proxy` mode).
2. **`DOCKER-USER` iptables chain (for `proxy` mode):**

```bash
iptables -F DOCKER-USER
iptables -A DOCKER-USER -m conntrack --ctstate ESTABLISHED,RELATED -j RETURN
iptables -A DOCKER-USER -i lo -j RETURN
for cidr in $(curl -fsSL https://www.cloudflare.com/ips-v4); do
  iptables -A DOCKER-USER -p tcp --dport 443 -s "$cidr" -j RETURN
done
iptables -A DOCKER-USER -i eth0 -j DROP
```

Replace `eth0` with your external NIC (such as `ens3`) and apply matching `ip6tables` rules for IPv6. Verify listening sockets and running containers:

```bash
ss -tulpn | grep -E ':(80|443|8080)\b'
docker compose --profile tunnel ps
```

## 4. Recovery After an IP Leak

If your current IP was previously exposed in DNS archives, CT logs, or Shodan:

1. Provision a new VPS with a clean IPv4/IPv6 address.
2. Export a full `.zip` backup from `<ADMIN_PATH>/settings` (or copy the `simplecms_data` Docker volume).
3. Harden the firewall, Tunnel/Origin Lock, and Origin CA cert on the new VPS **before** switching DNS or Tunnel endpoints.
4. Decommission or re-IP the old VPS.

## 5. Leak Channels and Mitigations

| Leak Vector | Mechanism | Mitigation in SimpleCMS / Infra |
| :--- | :--- | :--- |
| **Direct HTTP/HTTPS IP scan** | Probing `:80`, `:443`, `:8080` | `OriginLockMiddleware` uses `Hijack+Close`, Caddy enforces `@cf_only` + `abort`, provider firewall / `tunnel`. |
| **Forged `CF-Ray` header** | Untrusted peer sends `CF-Ray` | Caddy strips incoming `X-Origin-Auth` and injects HKDF token verified with `subtle.ConstantTimeCompare`. |
| **`MX` / `SPF` / mail headers** | Co-located mail server or `ip4:` in SPF | Never run SMTP on the web VPS; use an external mail relay with no origin IP in DNS. |
| **Grey-cloud subdomains** | Unproxied `mail.`, `ftp.`, `dev.` records | Remove exposed records or route them through Cloudflare Tunnel/Proxy. |
| **Outbound requests (Ping / SSRF)** | Project healthchecks, IndexNow, CF API | Neutral `Mozilla/5.0` User-Agent, redirects disabled, optional `SIMPLECMS_DISABLE_HEALTHCHECKS=true`, UI warnings. |
| **SSH / admin panels** | Open ports `22`, `8000`, `9090` | Move SSH behind VPN/Tailscale or non-standard port; disable provider management panels. |

## 6. Site Fingerprinting Reduction

SimpleCMS minimizes identifying markers automatically, while leaving site customization to you:

- **Built into SimpleCMS:** strips `Server` and `X-Powered-By`; disables `<meta name="generator">` by default; restricts `/api/health` to loopback returning strictly `{"status":"ok"}`; returns plain `404` on `/metrics` without a valid Bearer token, on `/setup` after install, and on legacy `/_sysadmin` when `SIMPLECMS_ADMIN_PATH` is customized; runs dummy Argon2id verification on unknown logins to keep responses uniform.
- **Your responsibility:** replace default branding/favicon, randomize `SIMPLECMS_ADMIN_PATH`, and avoid hosting identical copies across servers.

## 7. Repository and CI Anonymity

When maintaining your own fork or automated deployment repo:

```bash
git config user.name "YourHandle"
git config user.email "ID+YourHandle@users.noreply.github.com"
gitleaks detect --source . --verbose --redact --config .gitleaks.toml
```

Keep `.env`, `*.db`, `certs/`, `*.pem`, and `*.key` untracked via [`.gitignore`](../../.gitignore). CI automatically runs [`.gitleaks.toml`](../../.gitleaks.toml) checks.

## 8. Regular Audits with check-origin.sh

Run [`scripts/check-origin.sh`](../../scripts/check-origin.sh) **from an external machine** (separate VPS or VPN client) after every firewall, Compose, or Caddy change:

```bash
./scripts/check-origin.sh --ip=203.0.113.10 --domain=example.com
```

Exit `0` (`[OK]` on every probe) confirms direct `:80`, `:443`, `:8080`, forged `CF-*` headers, and DNS records do not expose your origin IP. Any `[LEAK]` (exit `1`) requires immediate firewall and Origin Lock review.

## 9. Honest Operational Limits

Origin-hiding protects against public internet scans and unauthorized third-party attribution, not omniscient infrastructure observers:

1. **Hosting provider and datacenter:** always know account ownership, physical IP allocation, and raw encrypted traffic volumes.
2. **Cloudflare edge:** sees your origin IP (DNS target or Tunnel egress) and terminates TLS traffic on its edge nodes.
3. **Traffic and timing correlation:** backbone-level observers can correlate timestamps and byte sizes of large uploads, publishes, or SSE streams.
4. **Legal process:** lawful requests served to your host or Cloudflare are handled under their respective policies.
