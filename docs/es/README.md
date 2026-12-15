[English](../en/README.md) | [Русский](../ru/README.md) | [Français](../fr/README.md) | [Español](../es/README.md) | [Deutsch](../de/README.md) | [Українська](../uk/README.md) | [日本語](../ja/README.md)

# Resumen de la documentación de SimpleCMS

**SimpleCMS** es un CMS autoalojado en un único binario de Go (`net/http`, SQLite puro en Go `modernc.org/sqlite` en modo WAL, `html/template`, HTMX y recursos incrustados con `//go:embed`).

> **Nota sobre traducciones:** Esta documentación está disponible en 7 idiomas (`en`, `ru`, `fr`, `es`, `de`, `uk`, `ja`). Hablantes nativos pueden perfeccionar las traducciones; consulta [Cómo contribuir con traducciones](../i18n/README.md) y el [Glosario terminológico](../i18n/GLOSSARY.md).

## Capacidades principales

- **Interfaz Cyber-GNOME:** diseño modular de 4 ventanas (`00 // IDENT_NODE`, `01 // DATALOGS`, `02 // CONSTRUCTS`, `03 // SYS_ADMIN`) con 5 temas (`gnome-dark`, `blueprint-cyan`, `gits-phosphor`, `dedsec-crimson`, `night-city`), motor matemático WebGL2 de carga diferida (`scene`, `rotate`, `static`, `off`) y terminal CLI interactivo (`/api/cli`).
- **Multilingüe (7 idiomas):** interfaz pública, panel de administración, CLI y rutas SEO (`/{lang}/...`) en `en`, `ru`, `fr`, `es`, `de`, `uk` y `ja`, además de traducciones vinculadas (`translation_group`).
- **Seguridad y OPSEC:** contraseñas con Argon2id, cookies `HttpOnly` firmadas con HMAC, tokens CSRF, limitador de peticiones por IP, validación de magic bytes con filtro Floyd-Steinberg Dither opcional, sanitización HTML `bluemonday`, CSP estricta (`script-src 'self'`), ruta de administración personalizable (`SIMPLECMS_ADMIN_PATH`) y Cloudflare Origin Lock (`X-Origin-Auth` + Tunnel + Turnstile).
- **Analítica sin cookies y telemetría:** hash diario SHA-256 de visitantes, inserciones por lotes asíncronas en SQLite, flujo SSE en vivo y métricas Prometheus `/metrics` protegidas por token Bearer.
- **SEO integrado y copias de seguridad:** metaetiquetas `<head>` OpenGraph/Twitter, JSON-LD, generador automático de tarjetas OG 1200x630, `/sitemap.xml` dinámico con `xhtml:link`, `/rss.xml`, `/atom.xml`, `/robots.txt`, IndexNow, redirecciones 301/302/410, monitor 404, copias `.zip` completas (`VACUUM INTO`) y exportación a Markdown `.md`.

## Mapa de documentación

1. [Inicio rápido en 5 minutos](QUICKSTART.md) — demo local en 60 s, Tunnel, Proxy y Caddy directo
2. [Guía de integración con Cloudflare](CLOUDFLARE.md) — Tunnel, Proxy, Origin CA, autoconfiguración API (Plan/Apply), Turnstile, WAF y purga de caché
3. [Ocultar IP de origen y OPSEC](HIDE-ORIGIN-IP.md) — modelo de amenazas, orden inicial, firewall `DOCKER-USER`, verificación de fugas y límites
4. [Guía de SEO y multilingüismo](SEO.md) — datos estructurados, `hreflang`, generador OG, IndexNow, redirecciones y auditoría SEO
5. [Referencia de configuración](CONFIGURATION.md) — todas las variables de entorno (`SIMPLECMS_*`, Compose), subcomandos CLI y objetivos `Makefile`
6. [Solución de problemas](TROUBLESHOOTING.md) — ayuda con CSRF/setup, Docker, errores 521/522/525/526, SSE y comprobaciones locales
7. [Sistema modular y perfiles](MODULES.md) — arquitectura modular, perfiles (`minimal`/`blog`/`community`/`full`) y guía de desarrollo
8. [Referencia de EventBus tipado](EVENTS.md) — catálogo de eventos, estructuras, emisores y suscriptores
9. [Modelo de seguridad](SECURITY.md) — doble aislamiento de sesiones, RBAC `Can(...)`, bóveda y OPSEC SMTP
10. [Cuentas y moderación](ACCOUNTS.md) — roles, cómo ser autor, cola de revisión, reportes y reversiones
11. [Motor de fondos y escenas](BACKGROUNDS.md) — núcleo WebGL2 diferido, 14 escenas, efectos de eventos, exportación PNG y escenas propias

## Estructura del repositorio y pruebas locales

```text
cmd/simplecms/        Single binary entrypoint & subcommands
internal/             Domain, SQLite repo, auth, CMS, Cloudflare, Turnstile, i18n, SEO, handlers
web/                  Embedded templates, locales (web/locales/*.json), CSS, JS
deploy/               Cloudflare CIDR Caddy snippet
scripts/              check-origin.sh, update-cf-ips.sh, check-i18n.sh, check-docs.sh
```

Ejecuta las comprobaciones locales equivalentes a GitHub Actions antes de subir cambios:

```bash
make scripts-check
make ci
```

Consulta también la [Especificación OpenAPI](../../api/openapi.yaml) y la [Licencia MIT](../../LICENSE).
