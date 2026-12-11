[English](../en/CLOUDFLARE.md) | [Русский](../ru/CLOUDFLARE.md) | [Français](../fr/CLOUDFLARE.md) | [Español](../es/CLOUDFLARE.md) | [Deutsch](../de/CLOUDFLARE.md) | [Українська](../uk/CLOUDFLARE.md) | [日本語](../ja/CLOUDFLARE.md)

# Cloudflare-Integrationshandbuch

Schritt-für-Schritt-Anleitung für die Anbindung von **SimpleCMS** an Cloudflare: Moduswahl, Domain-Vorbereitung, Tunnel vs. Proxy, Origin Lock (`X-Origin-Auth`), API-Auto-Setup, Turnstile, WAF, Cache-Purge, echte IP und Diagnose.

## 1. Modusvergleich

| Kriterium | `tunnel` (Cloudflare Tunnel) | `proxy` (Caddy + Origin Lock) | `off` (Direkter Caddy) |
| :--- | :--- | :--- | :--- |
| **Eingehende Ports am Server** | **0 (alle geschlossen)** | `80`, `443` | `80`, `443` |
| **Schutz der Origin-IP** | Maximal (nur ausgehende Verbindung) | Hoch (Firewall auf CF-CIDRs begrenzt) | Keiner (IP im DNS sichtbar) |
| **TLS am Origin** | Nicht nötig | Cloudflare Origin Certificate (`/certs`) | Let's Encrypt über Caddy |
| **Betriebsaufwand** | Niedrig (ein Tunnel-Token) | Mittel (Origin CA + `update-cf-ips.sh`) | Minimal |
| **Limits des kostenlosen CF-Proxy** | Inaktives SSE bricht nach ~100 s ab; Upload ~100 MB | Identisch (~100 s SSE-Timeout, ~100 MB Upload) | Keine Proxy-Limits |

> **Hinweis zu SSE und Uploads:** Das Frontend von SimpleCMS verbindet `EventSource` automatisch neu, wenn Cloudflare inaktive Streams nach ~100 Sekunden trennt. Medien-Uploads im Admin-UI liegen bereits deutlich unter dem 100-MB-Limit.

## 2. Domain-Vorbereitung und unumkehrbare Reihenfolge

> **Kritisch:** Übertrage deine Domain-Nameserver zu Cloudflare, **bevor** du DNS-`A`/`AAAA`-Einträge mit der IP deines neuen VPS anlegst. Historische DNS-Logs und Certificate-Transparency-Einträge sind dauerhaft. Siehe [Origin-IP verbergen und OPSEC](HIDE-ORIGIN-IP.md).

Vor Aktivierung von Cloudflare Proxy oder Tunnel niemals tun:

1. Lege keinen unproxied (graue Wolke) DNS-Eintrag auf deine echte VPS-IP an.
2. Stelle kein öffentliches Let's-Encrypt-HTTP-01-Zertifikat direkt von dieser IP aus.
3. Veröffentliche keine `MX`-, `SPF`- oder `mail.`-Records auf die Webserver-IP.

## 3. Option 1 Cloudflare Tunnel

Im Tunnel-Modus öffnet der Host keinerlei eingehende Web-Ports (`docker-compose.yml` isoliert `cloudflared` unter `--profile tunnel` und lässt `caddy` gestoppt).

1. Wähle in **Cloudflare Zero Trust -> Networks -> Tunnels -> Create a tunnel** den Typ **Cloudflared**, vergib einen Namen und kopiere das Token.
2. Konfiguriere unter **Public Hostname** die Domain `example.com`, Service `HTTP` und URL `simplecms:8080`.
3. Ergänze `.env`:

```env
SIMPLECMS_BASE_URL=https://example.com
SIMPLECMS_SECURE_COOKIES=true
SIMPLECMS_CF_MODE=tunnel
SIMPLECMS_CF_ORIGIN_LOCK=true
CLOUDFLARE_TUNNEL_TOKEN=<your-tunnel-token>
```

4. Starte das Profil `tunnel` und bestätige, dass keine Host-Ports veröffentlicht sind:

```bash
docker compose --profile tunnel up --build -d
docker compose --profile tunnel ps
```

5. Bei Verlust oder Rotation des Tokens erneuere es in Zero Trust, aktualisiere `.env` und starte `cloudflared` neu:

```bash
docker compose --profile tunnel up -d --force-recreate cloudflared
```

## 4. Option 2 Cloudflare Proxy mit Origin Lock

Der Proxy-Modus akzeptiert Traffic auf `80`/`443` ausschließlich aus Cloudflare-IP-Bereichen über `Caddyfile.cloudflare`, entfernt fremde `X-Origin-Auth`-Header und injiziert das HKDF-abgeleitete `SIMPLECMS_ORIGIN_AUTH_TOKEN`, das SimpleCMS in konstanter Zeit prüft.

1. Lege im **Cloudflare DNS** einen proxied (orange Wolke) `A`/`AAAA`/`CNAME`-Record für `example.com` an.
2. Stelle unter **SSL/TLS -> Overview** den Modus **Full (strict)** ein und aktiviere unter **Edge Certificates** **Always Use HTTPS** sowie **Minimum TLS Version: TLS 1.2**.
3. Erstelle unter **SSL/TLS -> Origin Server -> Create Certificate** ein Zertifikat und speichere `./certs/origin.pem` und `./certs/origin.key` (`certs/` ist in `.gitignore`).
4. Berechne `SIMPLECMS_ORIGIN_AUTH_TOKEN` aus `SIMPLECMS_SECRET` (mind. 16 Zeichen):

```bash
docker compose build simplecms
ORIGIN_TOK=$(docker compose run --rm --no-deps -T simplecms origin-auth-token)
```

5. Trage in `.env` ein:

```env
SIMPLECMS_CF_MODE=proxy
SIMPLECMS_CF_ORIGIN_LOCK=true
SIMPLECMS_ORIGIN_AUTH_TOKEN=<ORIGIN_TOK>
SIMPLECMS_SECURE_COOKIES=true
CADDYFILE=./Caddyfile.cloudflare
SIMPLECMS_DOMAIN=example.com
SIMPLECMS_BASE_URL=https://example.com
```

6. Aktualisiere [deploy/cloudflare-ips.caddy](../../deploy/cloudflare-ips.caddy) und starte das Profil `caddy`:

```bash
./scripts/update-cf-ips.sh
docker compose --profile caddy up -d
```

7. Plane `./scripts/update-cf-ips.sh` per Cron ein, um neue Cloudflare-CIDRs unterbrechungsfrei nachzuladen. SimpleCMS aktualisiert die In-Memory-Liste ebenfalls alle 24 Stunden.

## 5. API-Token und Admin-Auto-Setup

Öffne `<SIMPLECMS_ADMIN_PATH>/cloudflare`, um Zugangsdaten zu prüfen, IP-Leak-Warnungen anzusehen, ein schreibgeschütztes **Plan** auszuführen und ausgewählte Änderungen mit Passwortbestätigung (**Apply**) anzuwenden.

Erforderliche Mindestberechtigungen für das Cloudflare-API-Token:

- `Zone -> Zone -> Read`
- `Zone -> DNS -> Edit`
- `Zone -> Zone Settings -> Edit` (SSL/TLS, Always Use HTTPS, Min TLS, optional HSTS)
- `Zone -> SSL and Certificates -> Edit` (Origin-CA-Erstellung)
- `Zone -> Firewall Services -> Edit` (optionale WAF-Regel für den Admin-Bereich)
- `Zone -> Cache Purge -> Purge` (Cache-Purge im SEO-Panel)
- `Account -> Cloudflare Tunnel -> Edit` (automatisierte Tunnel-Erstellung)
- `Account -> Turnstile -> Edit` (automatisierte Turnstile-Widget-Erstellung)

Sicherheitseigenschaften:

- Das Token wird ruhend mit AES-256-GCM (HKDF aus `SIMPLECMS_SECRET`) verschlüsselt; Speichern und **Apply** verlangen das Admin-Passwort.
- **Plan** sendet keine ändernden Anfragen und weist fehlende Rechte sauber aus.
- **Disconnect** löscht lokale verschlüsselte Daten ohne Cloudflare-Ressourcen zu entfernen (Token im Dashboard separat widerrufen).

## 6. Turnstile-Captcha und Notfallwiederherstellung

Turnstile wird in `<ADMIN_PATH>/cloudflare` oder über `SIMPLECMS_TURNSTILE_SITEKEY` und `SIMPLECMS_TURNSTILE_SECRET` (Überschreibung der DB) konfiguriert.

- Schutzmodi: `off`, `login`, `login+cli+setup`.
- Widget-Stile: `managed`, `non-interactive`, `invisible` (Theme folgt `data-theme`).
- Der Login schützt im Modus **fail-closed**. Bei Aussperrung oder Cloudflare-Störung lässt sich Turnstile lokal direkt in SQLite abschalten:

```bash
docker compose exec simplecms /usr/local/bin/simplecms turnstile disable
# Local binary:
./simplecms turnstile disable
```

## 7. WAF-, Rate-Limiting- und Cache-Regeln

1. **WAF Custom Rule:** `URI Path starts with <DEIN_SIMPLECMS_ADMIN_PATH>` -> **Managed Challenge** oder IP-Allowlist **Block**.
2. **Rate Limiting Rule:** begrenze `POST <ADMIN_PATH>/login` und `POST /api/cli` (z. B. 10 Anfragen/Min pro IP).
3. **Cache Rules:** cache `/static/*`, `/media/*` und `/og/*` (Edge TTL 1 Monat); setze **Bypass Cache** für `<ADMIN_PATH>*`, `/api/*` und `/setup*`.
4. **Purge Cache:** mit `Cache Purge`-Token und `cf_zone_id` leert jede Veröffentlichung den Cache automatisch; manuelles Leeren steht unter `<ADMIN_PATH>/seo` bereit.

## 8. Echte IP, Analyse und Prometheus prüfen

Block `1. CLOUDFLARE_STATUS` unter `<ADMIN_PATH>/cloudflare` zeigt:

- `VISIBLE_IP`: Client-IP aus `CF-Connecting-IP` (`X-Forwarded-For` wird in `proxy` und `tunnel` ignoriert).
- `CF_RAY` und `CF_COUNTRY`: Edge-Standort und Ländercode.
- `CF_IP_RANGES`: geladene CIDR-Anzahl und Zeitstempel.

Prometheus `GET /metrics` ist nur aktiv, wenn `SIMPLECMS_METRICS_TOKEN` gesetzt ist, und liefert ohne gültiges `Authorization: Bearer` ein schlichtes `404`.

## 9. Häufige Cloudflare-Fehler

| Symptom / Status | Wahrscheinliche Ursache | Lösung |
| :--- | :--- | :--- |
| **HTTP 521 (Web server is down)** | SimpleCMS/Caddy gestoppt, `:443` blockiert oder `DOCKER-USER` verwirft CF | Prüfe `docker compose ps`, Firewall und [deploy/cloudflare-ips.caddy](../../deploy/cloudflare-ips.caddy). |
| **HTTP 522 (Connection timed out)** | Cloud-Firewall blockiert Cloudflare-Ingress auf `:443` | Erlaube CF-IPv4/IPv6-Bereiche auf TCP `443` oder wechsle zu `--profile tunnel`. |
| **HTTP 525 / 526 (SSL-Fehler)** | `Full (strict)` bei fehlendem oder abgelaufenem `./certs/origin.pem` | Origin-CA-Zertifikat/Key und `Full (strict)` prüfen. |
| **HTTP 1020 / Access Denied** | Cloudflare WAF oder Zero-Trust-Regel blockierte den Zugriff | Prüfe **Security -> Events** im Cloudflare-Dashboard. |
| **Weiterleitungsschleife (`ERR_TOO_MANY_REDIRECTS`)** | SSL auf `Flexible`, während Caddy HTTP auf HTTPS umleitet | Cloudflare SSL/TLS auf `Full (strict)` umstellen. |
| **`VISIBLE_IP` zeigt `172.18.x.x` oder `127.0.0.1`** | Fehlendes/falsches `X-Origin-Auth` oder Docker-Bridge nicht in `SIMPLECMS_TRUSTED_PROXIES` | `SIMPLECMS_ORIGIN_AUTH_TOKEN` und `SIMPLECMS_TRUSTED_PROXIES` abgleichen. |
| **SSE-Log bricht alle ~100 s ab** | Cloudflare-Timeout für inaktive Streams (~100 s) | Normales Verhalten; `EventSource` verbindet automatisch neu. |
