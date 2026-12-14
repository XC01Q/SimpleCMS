[English](../../en/modules/constructs.md) | [Русский](../../ru/modules/constructs.md) | [Français](../../fr/modules/constructs.md) | [Español](../../es/modules/constructs.md) | [Deutsch](../../de/modules/constructs.md) | [Українська](../../uk/modules/constructs.md) | [日本語](../../ja/modules/constructs.md)

# `constructs` — Vitrina Constructs

Administra tarjetas de proyectos, etiquetas técnicas, enlaces de repositorio, sparklines de latencia y sondas HTTP periódicas.

## 1. Qué hace el módulo

- Administra tarjetas de proyectos, etiquetas técnicas, enlaces de repositorio, sparklines de latencia y sondas HTTP periódicas.
- Implementa el contrato `module.Module` en `internal/modules/constructs` sin importar otros módulos.

## 2. Para quién está pensado

- Administradores y autores que configuran la plataforma mediante perfiles o `/_sysadmin/modules`.

## 3. Activación y desactivación

- Se activa o desactiva desde `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` o `SIMPLECMS_MODULES` (`core` permanece siempre activo).

```bash
curl -fsS http://127.0.0.1:8080/constructs
```

## 4. Configuración

| Clave | Valores | Defecto | Descripción |
| :--- | :--- | :--- | :--- |
| `feature_constructs` | `true` / `false` | `true` | Enables project showcase |
| `feature_healthchecks` | `true` / `false` | `true` | Enables periodic outbound HTTP probes |

## 5. Variables de entorno

| Variable | Defecto | Requerida | Descripción |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_DISABLE_HEALTHCHECKS` | `false` | No | Disables background outbound probes globally |

## 6. Permisos

| Permiso | Roles | Alcance |
| :--- | :--- | :--- |
| `constructs.read` | Admin, Editor | View constructs inventory |
| `constructs.write` | Admin, Editor | Save, probe, or delete constructs |

## 7. Rutas

| Método | Ruta | Acceso | Si está desactivado |
| :--- | :--- | :--- | :--- |
| `GET` | `/constructs` | Public | Plain `404 Not Found` |
| `GET` | `/_sysadmin/constructs` | Admin + Auth | Plain `404 Not Found` |
| `POST` | `/_sysadmin/constructs/save` | Admin + Auth + CSRF | Plain `404 Not Found` |
| `POST` | `/_sysadmin/constructs/{id}/probe` | Admin + Auth + CSRF | Plain `404 Not Found` |

## 8. Privacidad e IP

- Cero cookies en tráfico público.
- No almacena direcciones IP reales.
- Peticiones salientes con timeouts estrictos, sin redirecciones y `User-Agent` neutro.

## 9. Escenarios comunes

1. Selecciona un perfil (`minimal`, `blog`, `community`, `full`) en `/_sysadmin/modules`.
2. Verifica que al desactivar se devuelva `404 Not Found` uniforme.

## 10. Solución de problemas

- **La ruta devuelve `404 Not Found`:** comprueba que `constructs` esté habilitado en `/_sysadmin/modules`.

## 11. Ciclo de vida de los datos al desactivar o eliminar

Desactivar `constructs` detiene sus trabajos y rutas preservando íntegras todas las tablas de SQLite y configuraciones.

## 12. Módulos relacionados

Módulos relacionados:

- [`seo`](seo.md)
- [`i18n`](i18n.md)
- [`core`](core.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
