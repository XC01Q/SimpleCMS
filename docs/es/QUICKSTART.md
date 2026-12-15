[English](../en/QUICKSTART.md) | [Русский](../ru/QUICKSTART.md) | [Français](../fr/QUICKSTART.md) | [Español](../es/QUICKSTART.md) | [Deutsch](../de/QUICKSTART.md) | [Українська](../uk/QUICKSTART.md) | [日本語](../ja/QUICKSTART.md)

# Inicio rápido en 5 minutos

Pon en marcha **SimpleCMS** en menos de 5 minutos. Elige primero el método de despliegue adecuado antes de crear registros DNS o abrir puertos.

> **Advertencia OPSEC (leer antes de desplegar en un VPS público):** Si deseas ocultar la IP real de tu servidor detrás de Cloudflare, **mueve primero los servidores DNS a Cloudflare y configura el firewall**. Nunca crees un registro `A` sin proxy ni emitas certificados Let's Encrypt públicos directamente desde ese servidor. Lee [Ocultar IP de origen y OPSEC](HIDE-ORIGIN-IP.md).

## Elige tu ruta de despliegue

| Ruta | Caso recomendado | Requisitos | Puertos expuestos | Sección |
| :--- | :--- | :--- | :--- | :--- |
| **Probar en local (60 s)** | Pruebas y vista previa | Go 1.26+ o Docker | `127.0.0.1:8080` | [Ruta 1](#ruta-1-probar-en-local-en-60-segundos) |
| **Producción con Cloudflare Tunnel (recomendado)** | VPS público con IP oculta | Docker + token de Cloudflare Tunnel | **0 (ninguno)** | [Ruta 2](#ruta-2-producción-con-cloudflare-tunnel) |
| **Producción con Cloudflare Proxy** | `:443` filtrado por IP de CF | Docker + cert Origin CA + DNS CF | `80`, `443` | [Ruta 3](#ruta-3-producción-con-cloudflare-proxy) |
| **Sin Cloudflare (Caddy directo)** | HTTPS simple con Let's Encrypt | Docker + dominio apuntando al VPS | `80`, `443` | [Ruta 4](#ruta-4-caddy-directo-sin-cloudflare) |

## Ruta 1 Probar en local en 60 segundos

**Requisitos:** Go `1.26+` y `make`, o Docker con Compose v2.

Ejecuta desde el código fuente con `make quickstart`:

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
make quickstart
```

O arranca de inmediato sin compilar localmente usando la imagen precompilada en GHCR:

```bash
curl -fsSLO https://raw.githubusercontent.com/XC01Q/SimpleCMS/main/docker-compose.quickstart.yml
docker compose -f docker-compose.quickstart.yml up -d
```

Salida esperada:

```text
SimpleCMS quickstart listening at http://127.0.0.1:8080 (open /setup)
```

Comprueba el estado:

```bash
curl -fsS http://127.0.0.1:8080/api/health
```

JSON esperado:

```json
{"status":"ok"}
```

Abre `http://127.0.0.1:8080/setup` en tu navegador.

## Ruta 2 Producción con Cloudflare Tunnel

**Requisitos:** VPS Linux limpio con Docker + Compose v2, DNS delegados en Cloudflare, tráfico saliente HTTPS (`443`/UDP `7844`) permitido y puertos entrantes `:80/:443/:8080` cerrados.

1. En **Cloudflare Zero Trust**, crea un Tunnel y dirige un Public Hostname (`example.com`) hacia `HTTP` -> `http://simplecms:8080`.
2. Copia `.env.example`, genera un secreto y guarda tu token de Tunnel:

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
cp .env.example .env
openssl rand -hex 32
```

Define estas variables en `.env`:

```env
SIMPLECMS_BASE_URL=https://example.com
SIMPLECMS_SECURE_COOKIES=true
SIMPLECMS_SECRET=<64-hex-chars-from-openssl>
SIMPLECMS_ADMIN_PATH=/_opsec-gate
SIMPLECMS_CF_MODE=tunnel
SIMPLECMS_CF_ORIGIN_LOCK=true
CLOUDFLARE_TUNNEL_TOKEN=<your-tunnel-token>
```

3. Inicia el perfil `tunnel` (`caddy` permanece apagado y no se expone ningún puerto en el host):

```bash
docker compose --profile tunnel up --build -d
docker compose --profile tunnel ps
```

4. Verifica desde dentro del contenedor y desde una máquina externa:

```bash
docker compose exec simplecms wget -qO- http://127.0.0.1:8080/api/health
./scripts/check-origin.sh --ip=203.0.113.10 --domain=example.com
```

Abre `https://example.com/setup`.

## Ruta 3 Producción con Cloudflare Proxy

**Requisitos:** VPS con Docker + Compose v2, firewall Cloud / `DOCKER-USER` limitando `80/443` solo a rangos IP de Cloudflare, certificado Origin CA en `./certs/origin.pem` y `./certs/origin.key`, y SSL/TLS en `Full (strict)`.

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
cp .env.example .env
openssl rand -hex 32
```

Después de fijar `SIMPLECMS_SECRET` en `.env`, calcula `SIMPLECMS_ORIGIN_AUTH_TOKEN`, actualiza los CIDR de Cloudflare e inicia Caddy y SimpleCMS:

```bash
docker compose build simplecms
docker compose run --rm --no-deps -T simplecms origin-auth-token
./scripts/update-cf-ips.sh
```

Configura `.env` (`SIMPLECMS_CF_MODE=proxy`, `SIMPLECMS_CF_ORIGIN_LOCK=true`, `SIMPLECMS_ORIGIN_AUTH_TOKEN=<token>`, `CADDYFILE=./Caddyfile.cloudflare`, `SIMPLECMS_DOMAIN=example.com`, `SIMPLECMS_BASE_URL=https://example.com`, `SIMPLECMS_SECURE_COOKIES=true`) y ejecuta:

```bash
docker compose --profile caddy up -d
./scripts/check-origin.sh --ip=203.0.113.10 --domain=example.com
```

Consulta la [Guía de integración con Cloudflare](CLOUDFLARE.md) para la autoconfiguración por API y Turnstile.

## Ruta 4 Caddy directo sin Cloudflare

**Requisitos:** VPS con puertos `80` y `443` abiertos, registros DNS `A`/`AAAA` apuntando a la IP del servidor.

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
./install.sh
```

El instalador interactivo pedirá dominio, modo (`caddy` para Let's Encrypt automático), ruta de administración y arrancará `docker compose --profile caddy up --build -d`.

## Elegir un perfil de módulos

SimpleCMS incluye 4 perfiles seleccionables en `/setup`, `./install.sh --preset=...` o `SIMPLECMS_PRESET` (y editables luego en `<ADMIN_PATH>/modules`):

| Perfil | Módulos activos | Fondo por defecto | Ideal para |
| :--- | :--- | :--- | :--- |
| `minimal` | `core`, `datalogs`, `seo` | `static` (solo CSS) | Blog personal ultraligero |
| `blog` (predeterminado) | `minimal` + `constructs`, `analytics`, `i18n`, `background` | `static` | Publicación + portfolio y analítica sin registros |
| `community` | `blog` + `rbac`, `accounts`, `moderation`, `comments`, `reactions`, `notifications` | `static` | Comunidad multiautor con comentarios y roles |
| `full` | `community` + `cloudflare` | `scene` (WebGL2) | Producción completa con Cloudflare y WebGL2 |

## Asistente inicial y primer Datalog

1. Accede a `/setup` (todas las peticiones redirigen allí mientras `settings.is_installed != "true"`).
2. Completa **Nodo** (título, dominio, subtítulo, idioma), **Perfil** (nombre, stack, biografía, avatar con filtro Floyd-Steinberg opcional y banner), **Administrador** (usuario y contraseña segura Argon2id), **Tema** (`gnome-dark` por defecto u otros 4), **Perfil** (`minimal`, `blog`, `community`, `full`, o `./install.sh --preset=...`) y **Módulos** (`DATALOGS`, `CONSTRUCTS`, `CLI`, `TELEMETRY`, `ANALYTICS`).
3. Al enviar el formulario, `/setup` queda bloqueado permanentemente devolviendo `404`.
4. Inicia sesión en tu ruta de administración (`/_sysadmin` por defecto o `SIMPLECMS_ADMIN_PATH`).
5. Crea una entrada en **Datalogs**, cámbiala a `published` y abre `/` o `/{lang}/datalogs/<slug>` para verificar el artículo, JSON-LD, RSS y Sitemap.

## Si algo sale mal

1. **Invalid CSRF token en `/setup`:** accediste por `http://` mientras `SIMPLECMS_SECURE_COOKIES=true`. Cambia a `false` en HTTP local o usa HTTPS.
2. **Puertos abiertos en Docker pese a UFW:** UFW no filtra los puertos publicados por Docker; usa `--profile tunnel` o configura `DOCKER-USER`.
3. **HTTP 521 / 522 / 525 / 526 en Cloudflare:** modo SSL erróneo (`Flexible` causa bucles de redirección) o firewall bloqueando las IP de Cloudflare en `:443`.
4. **Aviso de `SIMPLECMS_SECRET` en Cloudflare:** define una cadena aleatoria de al menos 16 caracteres en `.env` para cifrar tokens API con AES-256-GCM.
5. **Bloqueado por Turnstile:** ejecuta `./simplecms turnstile disable` (o vía `docker compose exec`) para desactivar el captcha en SQLite.
6. **Conflicto de puerto en `make quickstart`:** otro proceso escucha en `127.0.0.1:8080`; pasa `SIMPLECMS_ADDR=127.0.0.1:8090` o detén el proceso.

Más soluciones: [Solución de problemas](TROUBLESHOOTING.md).

## Próximos pasos

- Ajusta metadatos, IndexNow, redirecciones y auditoría en la [Guía de SEO y multilingüismo](SEO.md).
- Explora los 5 temas Cyber-GNOME, el motor WebGL2 de 14 escenas (`scene` / `rotate` / `static` / `off`) y la CLI en la [Guía de fondos](BACKGROUNDS.md).
- Administra roles, registros, moderación y notificaciones en [Cuentas y moderación](ACCOUNTS.md).
- Configura copias `.zip` (`VACUUM INTO`), exportaciones `.md` y actualizaciones desde [Resumen](README.md) y `<ADMIN_PATH>/settings`.
- Valida cambios localmente antes de contribuir con `make scripts-check` y `make ci`.

## Activar el registro y RBAC

Elige el perfil `community` o `full` en `/setup` o `<ADMIN_PATH>/modules`, activa `invite` u `open` en `<ADMIN_PATH>/users`, genera una invitación de un solo uso y prueba `/register`.

```bash
# Example invite-enabled boot via environment variables
SIMPLECMS_PRESET=community ./simplecms
```
