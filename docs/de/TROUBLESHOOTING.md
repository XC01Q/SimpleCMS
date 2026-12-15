[English](../en/TROUBLESHOOTING.md) | [Русский](../ru/TROUBLESHOOTING.md) | [Français](../fr/TROUBLESHOOTING.md) | [Español](../es/TROUBLESHOOTING.md) | [Deutsch](../de/TROUBLESHOOTING.md) | [Українська](../uk/TROUBLESHOOTING.md) | [日本語](../ja/TROUBLESHOOTING.md)

# Fehlerbehebung

Häufige Probleme bei Setup, Docker, Cloudflare, Oberfläche, SEO und lokalen CI-Checks schnell diagnostizieren und beheben.

## 1. Setup-Assistent und Authentifizierung

- **Invalid CSRF token (`403`) auf `/setup` oder beim Login:** Zugriff über unverschlüsseltes `http://` bei aktivem `SIMPLECMS_SECURE_COOKIES=true`. Browser verwerfen `Secure`-Cookies über HTTP. Setze `SIMPLECMS_SECURE_COOKIES=false` für lokale HTTP-Tests oder aktiviere HTTPS über Caddy/Cloudflare.
- **`/setup` liefert `404`:** Das Setup ist bereits abgeschlossen (`settings.is_installed = "true"`). Änderungen erfolgen unter `<ADMIN_PATH>/settings`.
- **Durch Cloudflare Turnstile ausgesperrt:** Bei Cloudflare-Ausfall oder falschen Keys Turnstile direkt in SQLite abschalten:

```bash
docker compose exec simplecms /usr/local/bin/simplecms turnstile disable
# Or with local binary:
./simplecms turnstile disable
```

## 2. Docker und Origin Lock

- **UFW-Regeln greifen nicht auf `:80` / `:443` / `:8080`:** Docker fügt `NAT`/`FORWARD`-Regeln vor UFWs `INPUT`-Kette ein. Nutze `--profile tunnel` (null veröffentlichte Ports) oder Cloud-Firewall + `DOCKER-USER` (siehe [Origin-IP verbergen](HIDE-ORIGIN-IP.md)).
- **Warnung `SIMPLECMS_SECRET` fehlt im Cloudflare-Admin:** Definiere einen Zufallsstring mit mind. 16 Zeichen in `.env` für AES-256-GCM und stabiles `X-Origin-Auth`.
- **Schreibrechte für SQLite/Medien in Docker verweigert:** Der Container läuft read-only mit Non-Root-User und Volume `/data` (`simplecms_data`). Prüfe UID-Rechte bei eigenen Bind-Mounts.

## 3. Cloudflare HTTP 5xx und Proxy

- **Weiterleitungsschleife (`ERR_TOO_MANY_REDIRECTS`):** Cloudflare SSL/TLS steht auf `Flexible`, während Caddy HTTP->HTTPS weiterleitet. Stelle SSL/TLS auf `Full (strict)`.
- **HTTP `521` oder `522`:** Firewall oder `DOCKER-USER` blockiert Cloudflare-IPs auf `:443`, oder `deploy/cloudflare-ips.caddy` ist veraltet. Führe `./scripts/update-cf-ips.sh` aus und prüfe `docker compose ps`.
- **HTTP `525` oder `526`:** Origin-CA-Zertifikat/-Key unter `./certs/origin.pem` und `./certs/origin.key` fehlt oder ist ungültig bei `Full (strict)`.
- **`VISIBLE_IP` zeigt `127.0.0.1` oder `172.18.x.x`:** Prüfe, ob `Caddyfile.cloudflare` `header_up X-Origin-Auth` passend zu `SIMPLECMS_ORIGIN_AUTH_TOKEN` sendet und das Docker-Subnetz in `SIMPLECMS_TRUSTED_PROXIES` liegt.

## 4. UI, generativer Hintergrund und SSE

- **Generativer Hintergrund schaltet auf `static` zurück:** Gewollter Schutz bei `prefers-reduced-motion: reduce`, `navigator.connection.saveData`, `hardwareConcurrency <= 2`, Canvas-2D-Fehler oder Framezeit > `24 ms`. Im HUD (`[BG: GEN|STATIC|OFF]`) oder per CLI (`bg generative`) umschaltbar.
- **Admin-SSE-Stream trennt sich alle ~100 s hinter Cloudflare:** Der Proxy beendet inaktive HTTP-Streams nach ~100 Sekunden; `EventSource` verbindet sich automatisch neu.

- **Kommentare in Warteschlange oder Gastformular fehlt:** Bei `comments_premod_first_n > 0` bzw. `comments_guest_enabled=true` erfolgt die Freigabe unter `<ADMIN_PATH>/comments`; Gastkommentare erfordern gültige Turnstile-Schlüssel.
- **Benachrichtigungs-E-Mails werden nicht gesendet:** Lokale/private SMTP-Hosts werden zum Schutz der Origin-IP blockiert — nutzen Sie ein öffentliches externes Relay (`SIMPLECMS_SMTP_HOST`) und `SIMPLECMS_SECRET`.

## 5. SEO, Weiterleitungen und lokale CI-Prüfungen

- **Nach Änderung einer Beitrags-URL entstand eine Weiterleitung:** SimpleCMS legt bei Änderung eines veröffentlichten `slug` automatisch eine `301`-Weiterleitung an; Verwaltung unter `<ADMIN_PATH>/seo` -> Weiterleitungen.
- **`./scripts/check-docs.sh` oder `./scripts/check-i18n.sh` schlägt fehl:** Speichere `.sh`-Skripte stets mit LF (`\n`) und prüfe lokal vor jedem Commit:

```bash
make scripts-check
make ci
```
