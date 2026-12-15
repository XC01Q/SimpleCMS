[English](../en/EVENTS.md) | [Русский](../ru/EVENTS.md) | [Français](../fr/EVENTS.md) | [Español](../es/EVENTS.md) | [Deutsch](../de/EVENTS.md) | [Українська](../uk/EVENTS.md) | [日本語](../ja/EVENTS.md)

# Referenz für den typisierten EventBus

`internal/eventbus` entkoppelt SimpleCMS-Module über nicht-blockierendes, panik-isoliertes Pub/Sub. Typisierte Domain-Events werden sowohl auf ihrem spezifischen Topic (z. B. `post.published`) als auch auf `"domain"` für SSE-Logs verteilt.

## Katalog typisierter Events

| Konstante | Topic | Payload-Struktur | Sender | Empfänger |
| :--- | :--- | :--- | :--- | :--- |
| `EventPostSubmitted` | `post.submitted` | `PostEventPayload` | `datalogs` (`AdminHandler`) | SSE-Logs (`domain`) |
| `EventPostPublished` | `post.published` | `PostEventPayload` | `datalogs` (`AdminHandler`) | `seo` (IndexNow), `cloudflare` (Cache-Purge) |
| `EventPostUpdated` | `post.updated` | `PostEventPayload` | `datalogs` | `seo` (IndexNow), `cloudflare` (Cache-Purge) |
| `EventPostDeleted` | `post.deleted` | `PostEventPayload` | `datalogs` (`AdminHandler`) | `seo` (IndexNow), `cloudflare` (Cache-Purge) |
| `EventConstructStatusChanged` | `construct.status_changed` | `ConstructEventPayload` | `constructs` | SSE-Logs / Telemetrie |
| `EventCommentCreated` | `comment.created` | `CommentEventPayload` | `comments` | `notifications`, `/comments/sse` |
| `EventReactionAdded` | `reaction.added` | `ReactionEventPayload` | `reactions` | `comments`, `notifications` |
| `EventUserRegistered` | `user.registered` | `UserEventPayload` | Preset `community` (geplant) | Benachrichtigungen / Audit |
| `EventModuleEnabled` | `module.enabled` | `ModuleEventPayload` | `module.Registry` | Admin-SSE-Logs |
| `EventModuleDisabled` | `module.disabled` | `ModuleEventPayload` | `module.Registry` | Admin-SSE-Logs |
| `EventPresetApplied` | `preset.applied` | `PresetEventPayload` | `module.Registry` | Admin-SSE-Logs |
| `EventUserDeleted` | `user.deleted` | `UserEventPayload` | `accounts` | Audit / Bereinigung |
| `EventRoleUpdated` | `role.updated` | `RoleEventPayload` | `rbac` | Admin-SSE-Logs |
| `EventPostApproved` | `post.approved` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventPostRejected` | `post.rejected` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventPostChangesRequested` | `post.changes_requested` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventProjectSubmitted` | `project.submitted` | `ModerationEventPayload` | `moderation` | Queue / notifications |
| `EventProjectApproved` | `project.approved` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventProjectRejected` | `project.rejected` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventProjectChangesRequested` | `project.changes_requested` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventReportCreated` | `report.created` | `ReportEventPayload` | `moderation` / `comments` | `moderation` reports queue |
| `EventNotificationCreated` | `notification.created` | `NotificationEventPayload` | `notifications` | `/me/notifications/sse` |

## Veröffentlichen und Abonnieren

Nutze die generischen Hilfsfunktionen `PublishTyped[T]` und `SubscribeTyped[T]` in Modul-Jobs:

```go
eventbus.PublishTyped(bus, eventbus.EventPostPublished, eventbus.PostEventPayload{
	PostID: post.ID,
	Slug:   post.Slug,
	Title:  post.Title,
	Lang:   post.Lang,
	Status: string(post.Status),
})

stop := eventbus.SubscribeTyped(bus, ctx, eventbus.EventPostPublished, func(evCtx context.Context, p eventbus.PostEventPayload) {
	// React asynchronously without blocking HTTP request handlers
})
defer stop()
```

## Zustellungs- und Sicherheitsgarantien

- **Nicht-blockierend:** Volle Subscriber-Kanäle verwerfen Events ohne HTTP-Latenz.
- **Keine Geheimnisse:** API-Tokens, Passwörter oder echte Besucher-IPs gehören niemals in `Payload`.
- **Sauberes Herunterfahren:** `SubscribeTyped` endet automatisch beim Deaktivieren des Moduls über `context.Context`.
