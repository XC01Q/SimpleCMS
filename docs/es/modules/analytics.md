[English](../../en/modules/analytics.md) | [Русский](../../ru/modules/analytics.md) | [Français](../../fr/modules/analytics.md) | [Español](../../es/modules/analytics.md) | [Deutsch](../../de/modules/analytics.md) | [Українська](../../uk/modules/analytics.md) | [日本語](../../ja/modules/analytics.md)

# `analytics` — Analítica sin cookies

Registra visitas sin cookies con hash SHA-256 diario mediante un canal Go asíncrono y muestra gráficas SVG sin almacenar IP reales.

## 1. Qué hace el módulo

- Registra visitas sin cookies con hash SHA-256 diario mediante un canal Go asíncrono y muestra gráficas SVG sin almacenar IP reales.
- Implementa el contrato `module.Module` en `internal/modules/analytics` sin importar otros módulos.

## 2. Para quién está pensado

- Administradores y autores que configuran la plataforma mediante perfiles o `/_sysadmin/modules`.

## 3. Activación y desactivación

- Se activa o desactiva desde `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` o `SIMPLECMS_MODULES` (`core` permanece siempre activo).

```bash
sqlite3 ./data/simplecms.db "SELECT COUNT(*) FROM pageviews;"
```

## 4. Configuración

| Clave | Valores | Defecto | Descripción |
| :--- | :--- | :--- | :--- |
| `feature_analytics` | `true` / `false` | `true` | Enables async pageview collection & SVG charts |

## 5. Variables de entorno

| Variable | Defecto | Requerida | Descripción |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_METRICS_TOKEN` | `""` | No | Optional Bearer token for `/metrics` |

## 6. Permisos

| Permiso | Roles | Alcance |
| :--- | :--- | :--- |
| `analytics.read` | Admin | View aggregated traffic charts and active readers |

## 7. Rutas

| Método | Ruta | Acceso | Si está desactivado |
| :--- | :--- | :--- | :--- |
| Middleware | All public `GET` routes | Automatic | Skips collection cleanly |

## 8. Privacidad e IP

- Cero cookies en tráfico público.
- No almacena direcciones IP reales.
- Peticiones salientes con timeouts estrictos, sin redirecciones y `User-Agent` neutro.

## 9. Escenarios comunes

1. Selecciona un perfil (`minimal`, `blog`, `community`, `full`) en `/_sysadmin/modules`.
2. Verifica que al desactivar se devuelva `404 Not Found` uniforme.

## 10. Solución de problemas

- **La ruta devuelve `404 Not Found`:** comprueba que `analytics` esté habilitado en `/_sysadmin/modules`.

## 11. Ciclo de vida de los datos al desactivar o eliminar

Desactivar `analytics` detiene sus trabajos y rutas preservando íntegras todas las tablas de SQLite y configuraciones.

## 12. Módulos relacionados

Módulos relacionados:

- [`core`](core.md)
- [`cloudflare`](cloudflare.md)
- [`datalogs`](datalogs.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
