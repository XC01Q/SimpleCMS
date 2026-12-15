[English](../en/QUICKSTART.md) | [Русский](../ru/QUICKSTART.md) | [Français](../fr/QUICKSTART.md) | [Español](../es/QUICKSTART.md) | [Deutsch](../de/QUICKSTART.md) | [Українська](../uk/QUICKSTART.md) | [日本語](../ja/QUICKSTART.md)

# 5-Minuten-Schnellstart

Starte **SimpleCMS** sauber in unter 5 Minuten. Wähle zuerst das passende Bereitstellungsmodell, bevor du DNS-Einträge anlegst oder Ports öffnest.

> **OPSEC-Warnung (vor dem Deployment auf einem öffentlichen VPS lesen):** Wenn deine echte Server-IP hinter Cloudflare verborgen bleiben soll, **übertrage zuerst die Nameserver zu Cloudflare und richte die Firewall ein**. Lege niemals unproxierte `A`-Records oder direkte Let's-Encrypt-Zertifikate auf diesem Server an. Lies zuerst [Origin-IP verbergen und OPSEC](HIDE-ORIGIN-IP.md).

## Bereitstellungspfad wählen

| Pfad | Empfohlen für | Voraussetzungen | Offene Host-Ports | Abschnitt |
| :--- | :--- | :--- | :--- | :--- |
| **Lokal testen (60 s)** | Lokale Tests und UI-Vorschau | Go 1.26+ oder Docker | `127.0.0.1:8080` | [Pfad 1](#pfad-1-lokal-in-60-sekunden-testen) |
| **Produktion über Cloudflare Tunnel (empfohlen)** | Öffentlicher VPS mit versteckter IP | Docker + Cloudflare Tunnel-Token | **0 (keine)** | [Pfad 2](#pfad-2-produktion-über-cloudflare-tunnel) |
| **Produktion über Cloudflare Proxy** | Direktes `:443` mit CF-IP-Allowlist | Docker + Origin-CA-Zertifikat + CF DNS | `80`, `443` | [Pfad 3](#pfad-3-produktion-über-cloudflare-proxy) |
| **Ohne Cloudflare (direkter Caddy)** | Einfaches HTTPS über Let's Encrypt | Docker + Domain auf VPS-IP | `80`, `443` | [Pfad 4](#pfad-4-direkter-caddy-ohne-cloudflare) |

## Pfad 1 Lokal in 60 Sekunden testen

**Voraussetzungen:** Go `1.26+` und `make` oder Docker mit Compose v2.

Direkt aus den Quellen mit `make quickstart` starten:

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
make quickstart
```

Oder sofort ohne lokale Kompilierung über das fertige GHCR-Image starten:

```bash
curl -fsSLO https://raw.githubusercontent.com/XC01Q/SimpleCMS/main/docker-compose.quickstart.yml
docker compose -f docker-compose.quickstart.yml up -d
```

Erwartete Ausgabe:

```text
SimpleCMS quickstart listening at http://127.0.0.1:8080 (open /setup)
```

Status prüfen:

```bash
curl -fsS http://127.0.0.1:8080/api/health
```

Erwartetes JSON:

```json
{"status":"ok"}
```

Öffne `http://127.0.0.1:8080/setup` im Browser.

## Pfad 2 Produktion über Cloudflare Tunnel

**Voraussetzungen:** frischer Linux-VPS mit Docker + Compose v2, Nameserver bei Cloudflare, ausgehendes HTTPS (`443`/UDP `7844`) erlaubt und eingehendes `:80/:443/:8080` geschlossen.

1. Erstelle in **Cloudflare Zero Trust** einen Tunnel und leite einen Public Hostname (`example.com`) auf `HTTP` -> `http://simplecms:8080`.
2. Kopiere `.env.example`, erzeuge ein Secret und trage dein Tunnel-Token ein:

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
cp .env.example .env
openssl rand -hex 32
```

Setze diese Werte in `.env`:

```env
SIMPLECMS_BASE_URL=https://example.com
SIMPLECMS_SECURE_COOKIES=true
SIMPLECMS_SECRET=<64-hex-chars-from-openssl>
SIMPLECMS_ADMIN_PATH=/_opsec-gate
SIMPLECMS_CF_MODE=tunnel
SIMPLECMS_CF_ORIGIN_LOCK=true
CLOUDFLARE_TUNNEL_TOKEN=<your-tunnel-token>
```

3. Starte das Profil `tunnel` (`caddy` bleibt aus, keine Ports auf dem Host):

```bash
docker compose --profile tunnel up --build -d
docker compose --profile tunnel ps
```

4. Prüfe im Container und von einem separaten externen Rechner:

```bash
docker compose exec simplecms wget -qO- http://127.0.0.1:8080/api/health
./scripts/check-origin.sh --ip=203.0.113.10 --domain=example.com
```

Öffne `https://example.com/setup`.

## Pfad 3 Produktion über Cloudflare Proxy

**Voraussetzungen:** VPS mit Docker + Compose v2, `DOCKER-USER` / Cloud-Firewall mit Freigabe von `80/443` ausschließlich für Cloudflare-IP-Bereiche, Origin-CA-Zertifikat in `./certs/origin.pem` und `./certs/origin.key` sowie SSL/TLS auf `Full (strict)`.

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
cp .env.example .env
openssl rand -hex 32
```

Nachdem `SIMPLECMS_SECRET` in `.env` gesetzt wurde, berechne `SIMPLECMS_ORIGIN_AUTH_TOKEN`, aktualisiere Cloudflare-CIDRs und starte Caddy + SimpleCMS:

```bash
docker compose build simplecms
docker compose run --rm --no-deps -T simplecms origin-auth-token
./scripts/update-cf-ips.sh
```

Aktualisiere `.env` (`SIMPLECMS_CF_MODE=proxy`, `SIMPLECMS_CF_ORIGIN_LOCK=true`, `SIMPLECMS_ORIGIN_AUTH_TOKEN=<token>`, `CADDYFILE=./Caddyfile.cloudflare`, `SIMPLECMS_DOMAIN=example.com`, `SIMPLECMS_BASE_URL=https://example.com`, `SIMPLECMS_SECURE_COOKIES=true`) und starte:

```bash
docker compose --profile caddy up -d
./scripts/check-origin.sh --ip=203.0.113.10 --domain=example.com
```

Siehe das [Cloudflare-Integrationshandbuch](CLOUDFLARE.md) für API-Auto-Setup und Turnstile.

## Pfad 4 Direkter Caddy ohne Cloudflare

**Voraussetzungen:** VPS mit offenen Ports `80` und `443`, DNS `A`/`AAAA` auf die VPS-IP.

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
./install.sh
```

Das Setup-Skript fragt Domain, Modus (`caddy` für automatisches Let's Encrypt) und Admin-Pfad ab und startet `docker compose --profile caddy up --build -d`.

## Modul-Preset auswählen

SimpleCMS bündelt Funktionen in 4 Presets für `/setup`, `./install.sh --preset=...` oder `SIMPLECMS_PRESET` (jederzeit anpassbar unter `<ADMIN_PATH>/modules`):

| Preset | Aktivierte Module | Standard-Hintergrund | Geeignet für |
| :--- | :--- | :--- | :--- |
| `minimal` | `core`, `datalogs`, `seo` | `static` (nur CSS) | Schlankes persönliches Blog |
| `blog` (Standard) | `minimal` + `constructs`, `analytics`, `i18n`, `background` | `static` | Portfolio & Analytik ohne Benutzerkonten |
| `community` | `blog` + `rbac`, `accounts`, `moderation`, `comments`, `reactions`, `notifications` | `static` | Redaktions-Community mit Kommentaren & Rollen |
| `full` | `community` + `cloudflare` | `scene` (WebGL2) | Volles Setup mit Cloudflare und WebGL2-Engine |

## Setup-Assistent und erster Datalog-Beitrag

1. Rufe `/setup` auf (solange `settings.is_installed != "true"`, leiten alle Anfragen dorthin um).
2. Fülle **Node** (Titel, Domain, Untertitel, Sprache), **Profil** (Name, Stack, Bio, Avatar optional mit Floyd-Steinberg-Rasterung + Banner), **Admin** (Benutzername und starkes Passwort für Argon2id), **Theme** (`gnome-dark` oder 4 weitere), **Preset** (`minimal`, `blog`, `community`, `full` oder `./install.sh --preset=...`) und **Module** (`DATALOGS`, `CONSTRUCTS`, `CLI`, `TELEMETRY`, `ANALYTICS`) aus.
3. Nach dem Absenden liefert `/setup` dauerhaft `404`.
4. Melde dich unter deinem Admin-Pfad an (Standard `/_sysadmin` oder `SIMPLECMS_ADMIN_PATH`).
5. Erstelle unter **Datalogs** einen Beitrag, setze den Status auf `published` und öffne `/` oder `/{lang}/datalogs/<slug>`, um Artikel, JSON-LD, RSS und Sitemap zu prüfen.

## Wenn etwas schiefgeht

1. **Invalid CSRF token auf `/setup`:** Zugriff über `http://` bei aktivem `SIMPLECMS_SECURE_COOKIES=true`. Setze `false` für lokales HTTP oder nutze HTTPS.
2. **Ports trotz UFW offen:** UFW blockiert keine von Docker veröffentlichten Ports; nutze `--profile tunnel` oder konfiguriere `DOCKER-USER`.
3. **HTTP 521 / 522 / 525 / 526 bei Cloudflare:** falscher SSL-Modus (`Flexible` erzeugt Weiterleitungsschleifen) oder Firewall blockiert Cloudflare-IPs auf `:443`.
4. **Warnung zu `SIMPLECMS_SECRET` in Cloudflare:** lege einen Zufallsstring mit mindestens 16 Zeichen in `.env` fest, damit API-Tokens mit AES-256-GCM verschlüsselt werden.
5. **Durch Turnstile ausgesperrt:** führe `./simplecms turnstile disable` (oder über `docker compose exec`) aus, um Turnstile sofort in SQLite auf `off` zu setzen.
6. **Portkonflikt bei `make quickstart`:** ein anderer Dienst belegt `127.0.0.1:8080`; übergib `SIMPLECMS_ADDR=127.0.0.1:8090` oder stoppe den Dienst.

Weitere Lösungen: [Fehlerbehebung](TROUBLESHOOTING.md).

## Nächste Schritte

- Metadaten, IndexNow, Weiterleitungen und Audit konfigurierst du im [SEO- und Mehrsprachigkeits-Guide](SEO.md).
- Die 5 Cyber-GNOME-Themes, die 14-Szenen-WebGL2-Engine (`scene` / `rotate` / `static` / `off`) und Event-Effekte beschreibt der [Hintergrund-Guide](BACKGROUNDS.md).
- Rollen, Registrierung, Moderation und Benachrichtigungen verwaltest du unter [Konten und Moderation](ACCOUNTS.md).
- Vollständige `.zip`-Backups (`VACUUM INTO`), `.md`-Exporte und Updates findest du in der [Übersicht](README.md) und `<ADMIN_PATH>/settings`.
- Prüfe Änderungen vor Beiträgen lokal mit `make scripts-check` und `make ci`.

## Registrierung und RBAC aktivieren

Wähle das Preset `community` oder `full` in `/setup` oder `<ADMIN_PATH>/modules`, stelle unter `<ADMIN_PATH>/users` auf `invite` oder `open`, erzeuge einen Code und teste `/register`.

```bash
# Example invite-enabled boot via environment variables
SIMPLECMS_PRESET=community ./simplecms
```
