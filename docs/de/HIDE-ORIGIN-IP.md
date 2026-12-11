[English](../en/HIDE-ORIGIN-IP.md) | [Русский](../ru/HIDE-ORIGIN-IP.md) | [Français](../fr/HIDE-ORIGIN-IP.md) | [Español](../es/HIDE-ORIGIN-IP.md) | [Deutsch](../de/HIDE-ORIGIN-IP.md) | [Українська](../uk/HIDE-ORIGIN-IP.md) | [日本語](../ja/HIDE-ORIGIN-IP.md)

# Origin-IP verbergen und OPSEC-Handbuch

Praxisleitfaden zum Verbergen der echten Origin-Server-IP hinter Cloudflare und zur Minimierung von HTTP-, DNS-, TLS- und Repository-Fingerprints.

## 1. Bedrohungsmodell und IP-Leaks

Selbst hinter Cloudflare finden automatisierte Scanner Server-IPs über sechs typische Kanäle:

1. **Weltweite IPv4-Scans (Shodan, Censys, ZMap):** Bots fragen `:80`, `:443` und `:8080` ab und gleichen Seitentitel, Favicons, TLS-Zertifikate oder `/api/health` ab.
2. **Certificate-Transparency-Logs (crt.sh):** Ein einziges direkt vom VPS ausgestelltes Let's-Encrypt-Zertifikat verknüpft Domain und Origin-IP dauerhaft.
3. **Historische DNS-Einträge (SecurityTrails, ViewDNS):** Ein einziger unproxied `A`/`AAAA`-Record vor Cloudflare bleibt ewig in öffentlichen Archiven.
4. **E-Mail und Subdomains:** `MX`, `SPF` (`ip4:...`) oder graue Subdomains (`mail.`, `direct.`, `dev.`) legen die echte Adresse offen.
5. **HTTP-Fingerabdrücke:** Header `Server`, `X-Powered-By`, `<meta name="generator">`, vorhersehbares `/_sysadmin`, markante `401`/`403`-Seiten oder geschwätzige Health-Endpoints.
6. **Ausgehende Server-Anfragen:** Externe Construct-Healthchecks, IndexNow-Pings oder API-Calls verwenden die Server-IP, sofern nicht deaktiviert.

## 2. Startreihenfolge und Checkliste

Sobald eine Origin-IP in DNS-Historie, CT-Logs oder Mail-Headern auftaucht, hilft nur der Umzug auf einen neuen VPS samt frischer IP. Halte diese Reihenfolge exakt ein:

- [ ] **1.** Miete einen frischen VPS mit sauberer IP ohne Domain-Historie.
- [ ] **2.** Übertrage die Nameserver der Domain zu Cloudflare, **ohne** unproxied DNS-Einträge anzulegen.
- [ ] **3.** Konfiguriere Cloud-Firewall des Anbieters und `DOCKER-USER`:
  - **Tunnel-Modus:** eingehendes `80`, `443`, `8080` komplett schließen (SSH nur per Key oder VPN/Tailscale).
  - **Proxy-Modus:** `8080` blockieren und `80`/`443` ausschließlich für Cloudflare `ips-v4` und `ips-v6` freigeben.
- [ ] **4.** Setze ein starkes `SIMPLECMS_SECRET`, wähle ein zufälliges `SIMPLECMS_ADMIN_PATH` (z. B. `/_k9m2p7-console`) und aktiviere `tunnel` oder `proxy` (`Caddyfile.cloudflare` + `X-Origin-Auth` + Origin CA).
- [ ] **5.** Starte SimpleCMS und schließe `/setup` sofort ab (danach liefert `/setup` dauerhaft `404`).
- [ ] **6.** Prüfe von einem externen Host aus mit `scripts/check-origin.sh`.

```bash
./scripts/check-origin.sh --ip=203.0.113.10 --domain=example.com
```

## 3. Cloud-Firewall, DOCKER-USER und UFW-Warnung

> **UFW-Warnung:** Docker schreibt `NAT`- und `FORWARD`-Ketten (`DOCKER`, `PREROUTING`) direkt in `iptables`/`nftables` und **umgeht dabei die von UFW verwaltete `INPUT`-Kette**. Ein in Compose veröffentlichter Port bleibt trotz `ufw deny 443` aus dem Internet erreichbar.

Erzwinge immer zwei Ebenen:

1. **Cloud-Firewall des Hosters:** verwirft unerwünschte Pakete vor dem Netzwerkinterface der VM (nur SSH im `tunnel`-Modus; nur Cloudflare IPv4/IPv6 + SSH im `proxy`-Modus).
2. **`DOCKER-USER`-iptables-Kette (für `proxy`-Modus):**

```bash
iptables -F DOCKER-USER
iptables -A DOCKER-USER -m conntrack --ctstate ESTABLISHED,RELATED -j RETURN
iptables -A DOCKER-USER -i lo -j RETURN
for cidr in $(curl -fsSL https://www.cloudflare.com/ips-v4); do
  iptables -A DOCKER-USER -p tcp --dport 443 -s "$cidr" -j RETURN
done
iptables -A DOCKER-USER -i eth0 -j DROP
```

Ersetze `eth0` durch dein externes Interface (z. B. `ens3`) und übertrage die Regeln analog auf `ip6tables` für IPv6. Prüfe offene Sockets und Container:

```bash
ss -tulpn | grep -E ':(80|443|8080)\b'
docker compose --profile tunnel ps
```

## 4. Maßnahmen nach einem IP-Leak

Falls die aktuelle IP bereits in DNS-Archiven, crt.sh oder Shodan gelistet ist:

1. Erstelle einen neuen VPS mit frischer IPv4/IPv6-Adresse.
2. Exportiere ein vollständiges `.zip`-Backup über `<ADMIN_PATH>/settings` (oder sichere das Docker-Volume `simplecms_data`).
3. Härte Firewall, Tunnel/Origin Lock und Origin-CA-Zertifikat auf dem neuen VPS, **bevor** du DNS oder Tunnel umstellst.
4. Lösche den alten VPS oder wechsle dessen IP.

## 5. Leak-Kanäle und Gegenmaßnahmen

| Leak-Vektor | Mechanismus | Schutz in SimpleCMS / Infrastruktur |
| :--- | :--- | :--- |
| **Direkter HTTP/HTTPS-Scan per IP** | Abfragen auf `:80`, `:443`, `:8080` | `OriginLockMiddleware` nutzt `Hijack+Close`, Caddy erzwingt `@cf_only` + `abort`, Firewall / `tunnel`. |
| **Gefälschter `CF-Ray`-Header** | Nicht vertrauenswürdiger Peer sendet `CF-Ray` | Caddy entfernt eingehendes `X-Origin-Auth` und setzt HKDF-Token, geprüft mit `subtle.ConstantTimeCompare`. |
| **`MX` / `SPF` / E-Mail-Header** | SMTP auf demselben VPS oder `ip4:` im SPF | Betreibe keinen Mailserver auf dem Web-VPS; nutze einen externen Relay ohne Origin-IP im DNS. |
| **Graue Subdomains** | Unproxied `mail.`-, `ftp.`-, `dev.`-Einträge | Exponierte Einträge entfernen oder hinter Cloudflare Proxy/Tunnel legen. |
| **Ausgehende Anfragen (Ping / SSRF)** | Construct-Healthchecks, IndexNow, CF API | Neutraler `Mozilla/5.0`-User-Agent, Redirects deaktiviert, `SIMPLECMS_DISABLE_HEALTHCHECKS=true`. |
| **SSH / Provider-Panels** | Offene Ports `22`, `8000`, `9090` | SSH hinter VPN/Tailscale oder nicht-standardisierten Port legen; unnötige Panels abschalten. |

## 6. Reduzierung von Site-Fingerprints

SimpleCMS minimiert technische Merkmale automatisch; die Individualisierung liegt bei dir:

- **In SimpleCMS integriert:** entfernt `Server` und `X-Powered-By`; deaktiviert `<meta name="generator">` standardmäßig; beschränkt `/api/health` auf Loopback (`{"status":"ok"}`); antwortet einheitlich mit `404` auf `/metrics` ohne gültiges Bearer-Token, `/setup` nach Installation und `/_sysadmin` bei angepasstem `SIMPLECMS_ADMIN_PATH`; führt Dummy-Argon2id-Prüfungen bei unbekannten Logins aus.
- **Deine Aufgabe:** tausche Standard-Favicon und Styles aus, wähle ein zufälliges `SIMPLECMS_ADMIN_PATH` und hoste keine identischen Kopien auf mehreren Servern.

## 7. Repository- und CI-Anonymität

Für eigene Forks oder Deployment-Repositories:

```bash
git config user.name "YourHandle"
git config user.email "ID+YourHandle@users.noreply.github.com"
gitleaks detect --source . --verbose --redact --config .gitleaks.toml
```

Halte `.env`, `*.db`, `certs/`, `*.pem` und `*.key` über [`.gitignore`](../../.gitignore) ungetrackt. Die CI führt automatisch [`.gitleaks.toml`](../../.gitleaks.toml) aus.

## 8. Regelmäßige Audits mit check-origin.sh

Führe [`scripts/check-origin.sh`](../../scripts/check-origin.sh) **von einer externen Maschine** (anderer VPS oder VPN-Client) nach jeder Firewall-, Compose- oder Caddy-Änderung aus:

```bash
./scripts/check-origin.sh --ip=203.0.113.10 --domain=example.com
```

Exit `0` (`[OK]` bei allen Checks) bestätigt, dass weder direkte Ports noch gefälschte `CF-*`-Header noch DNS-Einträge den Origin verraten. Jedes `[LEAK]` (Exit `1`) erfordert sofortige Korrektur.

## 9. Ehrliche Betriebsgrenzen

Origin-Schutz schirmt gegen öffentliche Scanner und fremde Zuordnung ab, nicht aber gegen Infrastrukturbetreiber:

1. **Hoster und Rechenzentrum:** kennen stets Vertragsinhaber, physische IP-Zuweisung und verschlüsselte Verkehrsmengen.
2. **Cloudflare Edge:** sieht deine Origin-IP (DNS-Ziel oder Tunnel-Egress) und terminiert TLS auf Edge-Knoten.
3. **Traffic- und Timing-Korrelation:** Backbone-Beobachter können Zeitpunkte und Byte-Größen großer Uploads oder SSE-Streams korrelieren.
4. **Behördliche Auskünfte:** rechtsgültige Anfragen an Hoster oder Cloudflare unterliegen deren jeweiligem Recht.
