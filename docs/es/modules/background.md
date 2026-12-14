[English](../../en/modules/background.md) | [Русский](../../ru/modules/background.md) | [Français](../../fr/modules/background.md) | [Español](../../es/modules/background.md) | [Deutsch](../../de/modules/background.md) | [Українська](../../uk/modules/background.md) | [日本語](../../ja/modules/background.md)

# `background` — Fondo generativo

Sirve el campo neuronal procedimental en Canvas 2D (`web/static/js/background.js`) con límite adaptativo de FPS, soporte `prefers-reduced-motion` y respaldo estático.

## 1. Qué hace el módulo

- Sirve el campo neuronal procedimental en Canvas 2D (`web/static/js/background.js`) con límite adaptativo de FPS, soporte `prefers-reduced-motion` y respaldo estático.
- Implementa el contrato `module.Module` en `internal/modules/background` sin importar otros módulos.

## 2. Para quién está pensado

- Administradores y autores que configuran la plataforma mediante perfiles o `/_sysadmin/modules`.

## 3. Activación y desactivación

- Se activa o desactiva desde `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` o `SIMPLECMS_MODULES` (`core` permanece siempre activo).

```bash
curl -I http://127.0.0.1:8080/static/js/background.js
```

## 4. Configuración

| Clave | Valores | Defecto | Descripción |
| :--- | :--- | :--- | :--- |
| `default_background` | `generative`, `static`, `off` | `static` (`generative` in `full`) | Background rendering mode |

## 5. Variables de entorno

| Variable | Defecto | Requerida | Descripción |
| :--- | :--- | :--- | :--- |
| — | — | — | None |

## 6. Permisos

| Permiso | Roles | Alcance |
| :--- | :--- | :--- |
| `background.manage` | Admin | Configure default background rendering mode |

## 7. Rutas

| Método | Ruta | Acceso | Si está desactivado |
| :--- | :--- | :--- | :--- |
| `GET` | `/static/js/background.js` | Public static asset | Plain `404 Not Found` |

## 8. Privacidad e IP

- Cero cookies en tráfico público.
- No almacena direcciones IP reales.
- Peticiones salientes con timeouts estrictos, sin redirecciones y `User-Agent` neutro.

## 9. Escenarios comunes

1. Selecciona un perfil (`minimal`, `blog`, `community`, `full`) en `/_sysadmin/modules`.
2. Verifica que al desactivar se devuelva `404 Not Found` uniforme.

## 10. Solución de problemas

- **La ruta devuelve `404 Not Found`:** comprueba que `background` esté habilitado en `/_sysadmin/modules`.

## 11. Ciclo de vida de los datos al desactivar o eliminar

Desactivar `background` detiene sus trabajos y rutas preservando íntegras todas las tablas de SQLite y configuraciones.

## 12. Módulos relacionados

Módulos relacionados:

- [`core`](core.md)
- [`datalogs`](datalogs.md)
- [`constructs`](constructs.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
