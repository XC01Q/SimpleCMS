[English](../en/ACCOUNTS.md) | [Русский](../ru/ACCOUNTS.md) | [Français](../fr/ACCOUNTS.md) | [Español](../es/ACCOUNTS.md) | [Deutsch](../de/ACCOUNTS.md) | [Українська](../uk/ACCOUNTS.md) | [日本語](../ja/ACCOUNTS.md)

# Cuentas, autores y flujo de moderación

Guía sobre los roles (`reader`, `author`, `maintainer`, `moderator`, `admin`), cómo convertirse en autor y cómo revisar envíos.

## 1. Roles y límites de permisos

- **`reader`:** Gestiona `/me` y reporta contenido (`POST /reports`), sin acceso a `<ADMIN_PATH>`.
- **`author`:** Posee `post.submit` y `project.submit`. Redacta borradores en `/me` y los envía a revisión.
- **`maintainer`:** Autor de confianza con `*.publish_direct`.
- **`moderator`:** Posee `moderation.review` solo en `/_sysadmin/moderation` (`403` en roles, ajustes, módulos y usuarios).

## 2. Cómo convertirse en autor

1. Solicita una invitación para el rol `author` o regístrate cuando `registration_mode = open`.
2. Completa `/register`, guarda tus 8 códigos de recuperación únicos y accede a `/me`.
3. Abre `/me/posts/new` (o `/me/projects/new` si `constructs` está activo).
4. Usa la vista previa Markdown, rellena SEO básico y pulsa **Enviar a revisión**.
5. Consulta el estado y comentarios en `/me`. Editar un artículo ya publicado genera una revisión en cola sin afectar la versión pública.

```bash
# Assign author role via SQLite/UI or invite flow, then verify permissions
go test ./internal/rbac/...
```

## 3. Cómo revisar envíos

1. Inicia sesión en `<ADMIN_PATH>/login` como `moderator` o `admin`.
2. Filtra la cola o navega con atajos (`j`/`k`, `a`, `c`, `r`, `?`).
3. Revisa las alertas automáticas (XSS, enlaces, palabras prohibidas, imágenes, duplicados) y el diff de líneas.
4. Aprueba, solicita cambios (comentario obligatorio) o rechaza (motivo obligatorio).
5. Resuelve reportes desde la pestaña correspondiente con reversión completa desde `audit_log`.

## 4. Documentación relacionada

- [Módulo `moderation`](modules/moderation.md) | [Módulo `accounts`](modules/accounts.md) | [Módulo `rbac`](modules/rbac.md) | [Módulo `comments`](modules/comments.md) | [Módulo `reactions`](modules/reactions.md) | [Módulo `notifications`](modules/notifications.md)
- [Seguridad y privacidad](SECURITY.md) | [Configuración](CONFIGURATION.md)
