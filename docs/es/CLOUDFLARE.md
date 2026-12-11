[English](../en/CLOUDFLARE.md) | [Русский](../ru/CLOUDFLARE.md) | [Français](../fr/CLOUDFLARE.md) | [Español](../es/CLOUDFLARE.md) | [Deutsch](../de/CLOUDFLARE.md) | [Українська](../uk/CLOUDFLARE.md) | [日本語](../ja/CLOUDFLARE.md)

# Guía de integración con Cloudflare

Instrucciones paso a paso para conectar **SimpleCMS** con Cloudflare: elección de modo, preparación del dominio, Tunnel vs Proxy, Origin Lock (`X-Origin-Auth`), autoconfiguración API, Turnstile, WAF, purga de caché, IP real y diagnóstico.

## 1. Comparación de modos

| Criterio | `tunnel` (Cloudflare Tunnel) | `proxy` (Caddy + Origin Lock) | `off` (Caddy directo) |
| :--- | :--- | :--- | :--- |
| **Puertos entrantes en el servidor** | **0 (todos cerrados)** | `80`, `443` | `80`, `443` |
| **Protección de la IP de origen** | Máxima (solo conexión saliente) | Alta (firewall limitado a CIDR de CF) | Ninguna (IP expuesta en DNS) |
| **TLS en el origen** | No necesario | Certificado Origin CA de Cloudflare (`/certs`) | Let's Encrypt con Caddy |
| **Complejidad operativa** | Baja (un solo token de túnel) | Media (Origin CA + `update-cf-ips.sh`) | Mínima |
| **Límites del proxy gratuito de CF** | Corte SSE inactivo ~100 s; subida ~100 MB | Igual (~100 s SSE, ~100 MB subida) | Sin límites de proxy |

> **Nota sobre SSE y cargas:** la interfaz de SimpleCMS reconecta automáticamente `EventSource` si Cloudflare cierra flujos inactivos tras ~100 segundos. Las subidas multimedia en administración están muy por debajo del límite de 100 MB.

## 2. Preparación del dominio y orden irreversible

> **Crítico:** transfiere los servidores DNS de tu dominio a Cloudflare **antes** de crear registros `A`/`AAAA` con la IP de tu nuevo VPS. El historial DNS y los registros de Certificate Transparency son permanentes. Ver [Ocultar IP de origen y OPSEC](HIDE-ORIGIN-IP.md).

Nunca hagas esto antes de activar el proxy o Tunnel de Cloudflare:

1. No apuntes registros sin proxy (nube gris) hacia la IP real del VPS.
2. No emitas certificados públicos Let's Encrypt HTTP-01 directamente desde esa IP.
3. No publiques registros `MX`, `SPF` ni `mail.` apuntando a la IP del servidor web.

## 3. Opción 1 Cloudflare Tunnel

El modo Tunnel no abre ningún puerto web entrante en el host (`docker-compose.yml` aísla `cloudflared` en `--profile tunnel` y mantiene `caddy` detenido).

1. En **Cloudflare Zero Trust -> Networks -> Tunnels -> Create a tunnel**, selecciona **Cloudflared**, nombra el nodo y copia el token.
2. En **Public Hostname**, configura el dominio `example.com`, tipo `HTTP` y URL `simplecms:8080`.
3. Añade estas variables a `.env`:

```env
SIMPLECMS_BASE_URL=https://example.com
SIMPLECMS_SECURE_COOKIES=true
SIMPLECMS_CF_MODE=tunnel
SIMPLECMS_CF_ORIGIN_LOCK=true
CLOUDFLARE_TUNNEL_TOKEN=<your-tunnel-token>
```

4. Inicia el perfil `tunnel` y confirma cero puertos publicados:

```bash
docker compose --profile tunnel up --build -d
docker compose --profile tunnel ps
```

5. Si pierdes o rotas el token del túnel, genéralo de nuevo en Zero Trust, actualiza `.env` y recrea `cloudflared`:

```bash
docker compose --profile tunnel up -d --force-recreate cloudflared
```

## 4. Opción 2 Cloudflare Proxy con Origin Lock

El modo Proxy acepta tráfico por `80`/`443` únicamente desde rangos de Cloudflare mediante `Caddyfile.cloudflare`, elimina encabezados `X-Origin-Auth` no fiables e inyecta `SIMPLECMS_ORIGIN_AUTH_TOKEN` (HKDF) verificado en tiempo constante por SimpleCMS.

1. En **Cloudflare DNS**, crea un registro `A`/`AAAA`/`CNAME` con proxy (nube naranja) para `example.com`.
2. En **SSL/TLS -> Overview**, activa **Full (strict)** y en **Edge Certificates** habilita **Always Use HTTPS** y **Minimum TLS Version: TLS 1.2**.
3. En **SSL/TLS -> Origin Server -> Create Certificate**, guarda `./certs/origin.pem` y `./certs/origin.key` (`certs/` está en `.gitignore`).
4. Calcula `SIMPLECMS_ORIGIN_AUTH_TOKEN` desde `SIMPLECMS_SECRET` (mínimo 16 caracteres):

```bash
docker compose build simplecms
ORIGIN_TOK=$(docker compose run --rm --no-deps -T simplecms origin-auth-token)
```

5. Configura `.env`:

```env
SIMPLECMS_CF_MODE=proxy
SIMPLECMS_CF_ORIGIN_LOCK=true
SIMPLECMS_ORIGIN_AUTH_TOKEN=<ORIGIN_TOK>
SIMPLECMS_SECURE_COOKIES=true
CADDYFILE=./Caddyfile.cloudflare
SIMPLECMS_DOMAIN=example.com
SIMPLECMS_BASE_URL=https://example.com
```

6. Actualiza [deploy/cloudflare-ips.caddy](../../deploy/cloudflare-ips.caddy) e inicia el perfil `caddy`:

```bash
./scripts/update-cf-ips.sh
docker compose --profile caddy up -d
```

7. Programa `./scripts/update-cf-ips.sh` en cron para recargar rangos nuevos sin interrupción. SimpleCMS también actualiza su lista en memoria cada 24 horas.

## 5. Token API y autoconfiguración desde el panel

Abre `<SIMPLECMS_ADMIN_PATH>/cloudflare` para verificar el token, revisar alertas de fugas IP, ejecutar un **Plan** de solo lectura y aplicar cambios seleccionados con confirmación de contraseña (**Apply**).

Permisos mínimos requeridos para el token API de Cloudflare:

- `Zone -> Zone -> Read`
- `Zone -> DNS -> Edit`
- `Zone -> Zone Settings -> Edit` (SSL/TLS, Always Use HTTPS, Min TLS, HSTS opcional)
- `Zone -> SSL and Certificates -> Edit` (emisión de certificado Origin CA)
- `Zone -> Firewall Services -> Edit` (regla WAF opcional para administración)
- `Zone -> Cache Purge -> Purge` (purga desde la pestaña SEO)
- `Account -> Cloudflare Tunnel -> Edit` (creación automatizada de Tunnel)
- `Account -> Turnstile -> Edit` (creación automatizada de widget Turnstile)

Garantías de seguridad:

- El token se cifra en reposo con AES-256-GCM derivado mediante HKDF de `SIMPLECMS_SECRET`; guardar o ejecutar **Apply** exige confirmar la contraseña de administrador.
- **Plan** no realiza mutaciones y detalla permisos faltantes con claridad.
- **Disconnect** borra las credenciales cifradas locales sin eliminar recursos en Cloudflare (revoca el token aparte en Cloudflare Dashboard).

## 6. Turnstile y recuperación de emergencia

Los ajustes de Turnstile viven en `<ADMIN_PATH>/cloudflare` o en `SIMPLECMS_TURNSTILE_SITEKEY` y `SIMPLECMS_TURNSTILE_SECRET` (tienen prioridad sobre la BD).

- Modos: `off`, `login`, `login+cli+setup`.
- Widgets: `managed`, `non-interactive`, `invisible` (tema ligado a `data-theme`).
- El acceso aplica comportamiento **fail-closed**. Ante un bloqueo propio o fallo de Cloudflare, desactiva Turnstile directamente en SQLite:

```bash
docker compose exec simplecms /usr/local/bin/simplecms turnstile disable
# Local binary:
./simplecms turnstile disable
```

## 7. Reglas WAF, Rate Limiting y caché

1. **Regla WAF personalizada:** `URI Path starts with <TU_SIMPLECMS_ADMIN_PATH>` -> **Managed Challenge** o **Block** por lista de IP.
2. **Rate Limiting Rule:** limita `POST <ADMIN_PATH>/login` y `POST /api/cli` (por ej. 10 req/min por IP).
3. **Cache Rules:** cachea `/static/*`, `/media/*` y `/og/*` (Edge TTL 1 mes); define **Bypass Cache** en `<ADMIN_PATH>*`, `/api/*` y `/setup*`.
4. **Purge Cache:** con un token válido y `cf_zone_id`, las publicaciones purgan caché automáticamente y existe purga manual en `<ADMIN_PATH>/seo`.

## 8. Comprobación de IP real, analítica y Prometheus

El bloque `1. CLOUDFLARE_STATUS` en `<ADMIN_PATH>/cloudflare` muestra:

- `VISIBLE_IP`: IP del cliente tomada de `CF-Connecting-IP` (`X-Forwarded-For` se ignora en modos `proxy` y `tunnel`).
- `CF_RAY` y `CF_COUNTRY`: nodo edge y país.
- `CF_IP_RANGES`: cantidad de rangos CIDR y última actualización.

Prometheus `GET /metrics` solo se activa si `SIMPLECMS_METRICS_TOKEN` está definido y responde `404` sin un encabezado `Authorization: Bearer` válido.

## 9. Errores comunes en Cloudflare

| Síntoma / Estado | Causa probable | Solución |
| :--- | :--- | :--- |
| **HTTP 521 (Web server is down)** | SimpleCMS/Caddy detenido, `:443` bloqueado o `DOCKER-USER` filtra CF | Revisa `docker compose ps`, firewall y [deploy/cloudflare-ips.caddy](../../deploy/cloudflare-ips.caddy). |
| **HTTP 522 (Connection timed out)** | Firewall Cloud bloquea entrada de Cloudflare al puerto `:443` | Permite los CIDR de CF en TCP `443` o cambia a `--profile tunnel`. |
| **HTTP 525 / 526 (Error SSL)** | `Full (strict)` con `./certs/origin.pem` ausente o caducado | Verifica certificado/clave Origin CA válidos y modo `Full (strict)`. |
| **HTTP 1020 / Access Denied** | Regla WAF o Zero Trust de Cloudflare bloqueó la petición | Revisa **Security -> Events** en Cloudflare Dashboard. |
| **Bucle de redirecciones (`ERR_TOO_MANY_REDIRECTS`)** | SSL en modo `Flexible` mientras Caddy redirige HTTP a HTTPS | Cambia SSL/TLS en Cloudflare a `Full (strict)`. |
| **`VISIBLE_IP` muestra `172.18.x.x` o `127.0.0.1`** | Falta o no coincide `X-Origin-Auth` o subred Docker fuera de `SIMPLECMS_TRUSTED_PROXIES` | Alinea `SIMPLECMS_ORIGIN_AUTH_TOKEN` y `SIMPLECMS_TRUSTED_PROXIES`. |
| **El flujo SSE cae cada ~100 s** | Límite de inactividad de proxy Cloudflare (~100 s) | Comportamiento normal; `EventSource` se reconecta automáticamente. |
