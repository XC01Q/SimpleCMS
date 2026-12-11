[English](../en/HIDE-ORIGIN-IP.md) | [Русский](../ru/HIDE-ORIGIN-IP.md) | [Français](../fr/HIDE-ORIGIN-IP.md) | [Español](../es/HIDE-ORIGIN-IP.md) | [Deutsch](../de/HIDE-ORIGIN-IP.md) | [Українська](../uk/HIDE-ORIGIN-IP.md) | [日本語](../ja/HIDE-ORIGIN-IP.md)

# Ocultar IP de origen y guía OPSEC

Guía práctica para ocultar la IP real de tu servidor de origen detrás de Cloudflare y reducir huellas HTTP, DNS, TLS y de repositorio.

## 1. Modelo de amenazas y filtración de IP

Incluso detrás de Cloudflare, escáneres automáticos pueden descubrir la IP de un VPS por seis vías habituales:

1. **Escaneo masivo IPv4 (Shodan, Censys, ZMap):** bots sondean `:80`, `:443` y `:8080` comparando títulos, favicons, certificados TLS o `/api/health`.
2. **Registros Certificate Transparency (crt.sh):** emitir un solo certificado Let's Encrypt directo desde el VPS vincula dominio e IP para siempre.
3. **Historial DNS (SecurityTrails, ViewDNS):** crear un registro `A`/`AAAA` sin proxy antes de Cloudflare deja la IP archivada públicamente de por vida.
4. **Correo y subdominios:** registros `MX`, `SPF` (`ip4:...`) o subdominios sin proxy (`mail.`, `direct.`, `dev.`) exponen el servidor directamente.
5. **Huellas en respuestas HTTP:** encabezados `Server`, `X-Powered-By`, `<meta name="generator">`, rutas predecibles `/_sysadmin`, errores `401`/`403` reconocibles o endpoints de salud verbosos.
6. **Peticiones salientes del servidor:** healthchecks externos, pings a IndexNow o llamadas API salen con la IP del VPS salvo que se desactiven.

## 2. Orden de primer arranque y lista de verificación

Cuando una IP queda grabada en historial DNS, logs CT o cabeceras de correo, la única solución limpia es migrar a un VPS/IP nuevo. Sigue este orden exacto:

- [ ] **1.** Contrata un VPS nuevo con una IP limpia nunca asociada a tu dominio.
- [ ] **2.** Transfiere los DNS a Cloudflare **sin** crear registros sin proxy.
- [ ] **3.** Configura el firewall del proveedor y la cadena `DOCKER-USER`:
  - **Modo Tunnel:** bloquea por completo `80`, `443`, `8080` entrantes (solo SSH por clave o VPN/Tailscale).
  - **Modo Proxy:** bloquea `8080` y restringe `80`/`443` únicamente a `ips-v4` e `ips-v6` de Cloudflare.
- [ ] **4.** Define un `SIMPLECMS_SECRET` robusto, cambia `SIMPLECMS_ADMIN_PATH` (ej. `/_k9m2p7-console`) y configura `tunnel` o `proxy` (`Caddyfile.cloudflare` + `X-Origin-Auth` + Origin CA).
- [ ] **5.** Arranca SimpleCMS y completa `/setup` al instante (luego devolverá `404` permanentemente).
- [ ] **6.** Comprueba desde una máquina externa con `scripts/check-origin.sh`.

```bash
./scripts/check-origin.sh --ip=203.0.113.10 --domain=example.com
```

## 3. Firewall del proveedor, DOCKER-USER y aviso sobre UFW

> **Aviso sobre UFW:** Docker escribe reglas `NAT` y `FORWARD` (`DOCKER`, `PREROUTING`) directamente en `iptables`/`nftables`, **saltándose la cadena `INPUT` gestionada por UFW**. Cualquier puerto publicado en Compose sigue expuesto a internet incluso con `ufw deny 443`.

Aplica siempre dos capas:

1. **Firewall Cloud del proveedor:** descarta paquetes antes de llegar a la interfaz de red de la VM (solo SSH en modo `tunnel`; IPv4/IPv6 de Cloudflare + SSH en `proxy`).
2. **Cadena `DOCKER-USER` de iptables (para modo `proxy`):**

```bash
iptables -F DOCKER-USER
iptables -A DOCKER-USER -m conntrack --ctstate ESTABLISHED,RELATED -j RETURN
iptables -A DOCKER-USER -i lo -j RETURN
for cidr in $(curl -fsSL https://www.cloudflare.com/ips-v4); do
  iptables -A DOCKER-USER -p tcp --dport 443 -s "$cidr" -j RETURN
done
iptables -A DOCKER-USER -i eth0 -j DROP
```

Sustituye `eth0` por tu interfaz externa (como `ens3`) y replica en `ip6tables` para IPv6. Verifica puertos abiertos y contenedores:

```bash
ss -tulpn | grep -E ':(80|443|8080)\b'
docker compose --profile tunnel ps
```

## 4. Recuperación tras una filtración de IP

Si la IP actual ya figura en archivos DNS, crt.sh o Shodan:

1. Crea un nuevo VPS con una IPv4/IPv6 limpia.
2. Descarga un respaldo `.zip` completo desde `<ADMIN_PATH>/settings` (o migra el volumen Docker `simplecms_data`).
3. Configura firewall, Tunnel/Origin Lock y certificado Origin CA en el nuevo VPS **antes** de cambiar DNS o el túnel.
4. Elimina el antiguo VPS o cambia su dirección IP.

## 5. Vectores de fuga y mitigaciones

| Vector de fuga | Mecanismo | Mitigación en SimpleCMS / Infra |
| :--- | :--- | :--- |
| **Escaneo directo HTTP/HTTPS por IP** | Sondeo `:80`, `:443`, `:8080` | `OriginLockMiddleware` aplica `Hijack+Close`, Caddy exige `@cf_only` + `abort`, firewall / `tunnel`. |
| **Cabecera `CF-Ray` falsificada** | Cliente externo envía `CF-Ray` | Caddy borra `X-Origin-Auth` entrante e inyecta el token HKDF verificado con `subtle.ConstantTimeCompare`. |
| **Correo `MX` / `SPF`** | SMTP en el mismo VPS o `ip4:` en SPF | Nunca ejecutes SMTP en el servidor web; usa un proveedor externo sin IP de origen en DNS. |
| **Subdominios sin proxy** | Registros directos `mail.`, `ftp.`, `dev.` | Elimina registros expuestos o pásalos tras Cloudflare Proxy/Tunnel. |
| **Peticiones salientes (Ping / SSRF)** | Healthchecks, IndexNow, API CF | User-Agent neutral `Mozilla/5.0`, redirecciones desactivadas, `SIMPLECMS_DISABLE_HEALTHCHECKS=true`. |
| **SSH y paneles de hosting** | Puertos abiertos `22`, `8000`, `9090` | Mueve SSH detrás de VPN/Tailscale o puerto no estándar; desactiva paneles innecesarios. |

## 6. Reducción de huellas del sitio

SimpleCMS minimiza automáticamente las marcas técnicas y deja el resto bajo tu control:

- **Integrado en SimpleCMS:** elimina `Server` y `X-Powered-By`; desactiva `<meta name="generator">` por defecto; limita `/api/health` a loopback (`{"status":"ok"}`); responde `404` uniforme en `/metrics` sin Bearer válido, `/setup` tras instalar y el antiguo `/_sysadmin` al personalizar `SIMPLECMS_ADMIN_PATH`; ejecuta verificación Argon2id ficticia en logins inexistentes.
- **Tu parte:** cambia favicon y estilos por defecto, usa un `SIMPLECMS_ADMIN_PATH` aleatorio y evita clonar contenido idéntico.

## 7. Anonimato en Git y CI

Si mantienes un fork o repositorio de despliegue:

```bash
git config user.name "YourHandle"
git config user.email "ID+YourHandle@users.noreply.github.com"
gitleaks detect --source . --verbose --redact --config .gitleaks.toml
```

Mantén `.env`, `*.db`, `certs/`, `*.pem` y `*.key` fuera de Git con [`.gitignore`](../../.gitignore). CI ejecuta automáticamente [`.gitleaks.toml`](../../.gitleaks.toml).

## 8. Auditorías periódicas con check-origin.sh

Ejecuta [`scripts/check-origin.sh`](../../scripts/check-origin.sh) **desde otra máquina** (otro VPS o cliente VPN) tras cada cambio de firewall, Compose o Caddy:

```bash
./scripts/check-origin.sh --ip=203.0.113.10 --domain=example.com
```

Un código `0` (`[OK]` en todas las pruebas) confirma que puertos directos, encabezados `CF-*` falsificados y DNS no exponen el origen. Cualquier `[LEAK]` (código `1`) requiere revisión inmediata de firewall y Origin Lock.

## 9. Límites operativos reales

Ocultar la IP protege contra escáneres públicos y atribución de terceros, no frente a observadores de infraestructura:

1. **Proveedor de alojamiento y centro de datos:** siempre conocen titularidad, IP asignada y volumen de tráfico cifrado.
2. **Red de Cloudflare:** conoce tu IP de origen (destino DNS o conexión `cloudflared`) y termina el TLS en sus nodos edge.
3. **Correlación temporal y de volumen:** observadores de red troncal pueden correlacionar marcas de tiempo y tamaños de archivos o streams SSE.
4. **Requerimientos legales:** solicitudes oficiales dirigidas al proveedor o Cloudflare se tramitan según sus políticas legales.
