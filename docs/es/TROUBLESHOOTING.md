[English](../en/TROUBLESHOOTING.md) | [Русский](../ru/TROUBLESHOOTING.md) | [Français](../fr/TROUBLESHOOTING.md) | [Español](../es/TROUBLESHOOTING.md) | [Deutsch](../de/TROUBLESHOOTING.md) | [Українська](../uk/TROUBLESHOOTING.md) | [日本語](../ja/TROUBLESHOOTING.md)

# Guía de solución de problemas

Diagnostica y resuelve rápidamente incidencias frecuentes de instalación, Docker, Cloudflare, interfaz, SEO y CI local.

## 1. Asistente inicial y autenticación

- **Invalid CSRF token (`403`) en `/setup` o login:** abriste la aplicación por `http://` con `SIMPLECMS_SECURE_COOKIES=true`. Los navegadores descartan cookies `Secure` sin HTTPS. Cambia a `SIMPLECMS_SECURE_COOKIES=false` para pruebas locales HTTP o habilita HTTPS con Caddy/Cloudflare.
- **`/setup` devuelve `404`:** la instalación ya terminó (`settings.is_installed = "true"`). Edita la configuración en `<ADMIN_PATH>/settings`.
- **Bloqueado por Cloudflare Turnstile:** si Cloudflare falla o las claves son erróneas, desactiva Turnstile directamente en SQLite:

```bash
docker compose exec simplecms /usr/local/bin/simplecms turnstile disable
# Or with local binary:
./simplecms turnstile disable
```

## 2. Docker y Origin Lock

- **Las reglas UFW no afectan a `:80` / `:443` / `:8080`:** Docker inserta reglas `NAT`/`FORWARD` antes de la cadena `INPUT` de UFW. Usa `--profile tunnel` (cero puertos publicados) o combina firewall Cloud + `DOCKER-USER` (ver [Ocultar IP de origen](HIDE-ORIGIN-IP.md)).
- **Aviso de `SIMPLECMS_SECRET` ausente en admin Cloudflare:** define un secreto aleatorio de 16+ caracteres en `.env` para cifrar tokens API con AES-256-GCM y mantener `X-Origin-Auth`.
- **Permiso denegado al escribir SQLite o multimedia en Docker:** el contenedor corre en modo solo lectura con usuario no root y volumen `/data` (`simplecms_data`). Verifica permisos del UID si montas carpetas manuales.

## 3. Errores HTTP 5xx y Proxy de Cloudflare

- **Bucle de redirecciones (`ERR_TOO_MANY_REDIRECTS`):** el modo SSL/TLS está en `Flexible` mientras Caddy redirige HTTP->HTTPS. Cambia SSL/TLS a `Full (strict)`.
- **HTTP `521` o `522`:** el firewall o `DOCKER-USER` bloquea rangos de Cloudflare en `:443`, o `deploy/cloudflare-ips.caddy` quedó desactualizado. Ejecuta `./scripts/update-cf-ips.sh` y revisa `docker compose ps`.
- **HTTP `525` o `526`:** falta o es inválido el par Origin CA en `./certs/origin.pem` y `./certs/origin.key` bajo `Full (strict)`.
- **`VISIBLE_IP` muestra `127.0.0.1` o `172.18.x.x`:** comprueba que `Caddyfile.cloudflare` envíe `header_up X-Origin-Auth` igual a `SIMPLECMS_ORIGIN_AUTH_TOKEN` y que la subred Docker esté en `SIMPLECMS_TRUSTED_PROXIES`.

## 4. Interfaz, fondo generativo y SSE

- **El fondo generativo cambia a `static`:** comportamiento automático ante `prefers-reduced-motion: reduce`, `navigator.connection.saveData`, `hardwareConcurrency <= 2`, fallo de Canvas 2D o tiempo de cuadro > `24 ms`. Ajustable desde el HUD (`[BG: GEN|STATIC|OFF]`) o CLI (`bg generative`).
- **El flujo SSE de administración cae cada ~100 s tras Cloudflare:** el proxy de Cloudflare cierra flujos HTTP inactivos tras ~100 segundos; `EventSource` reconecta automáticamente.

- **Comentarios pendientes o formulario de invitado ausente:** con `comments_premod_first_n > 0` o `comments_guest_enabled=true`, apruébalos en `<ADMIN_PATH>/comments`; los invitados requieren claves Turnstile.
- **No se envían correos de notificación:** se bloquean servidores SMTP locales/privados para proteger la IP de origen — configura un relé SMTP público (`SIMPLECMS_SMTP_HOST`) y `SIMPLECMS_SECRET`.

## 5. SEO, redirecciones y CI local

- **Al cambiar la URL de un artículo apareció una redirección:** SimpleCMS crea una `301` automática cuando cambia el `slug` publicado para conservar el posicionamiento; gestiónala en `<ADMIN_PATH>/seo` -> Redirecciones.
- **Falla `./scripts/check-docs.sh` o `./scripts/check-i18n.sh`:** guarda siempre los scripts `.sh` con saltos de línea LF (`\n`) y valida localmente antes de hacer commit:

```bash
make scripts-check
make ci
```
