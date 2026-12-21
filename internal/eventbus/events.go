package eventbus

import (
	"context"
	"log/slog"
	"sync"
)

// Typed domain event names emitted across modules via EventBus.
const (
	EventPostSubmitted             = "post.submitted"
	EventPostPublished             = "post.published"
	EventPostUpdated               = "post.updated"
	EventPostDeleted               = "post.deleted"
	EventPostApproved              = "post.approved"
	EventPostRejected              = "post.rejected"
	EventPostChangesRequested      = "post.changes_requested"
	EventProjectSubmitted          = "project.submitted"
	EventProjectApproved           = "project.approved"
	EventProjectRejected           = "project.rejected"
	EventProjectChangesRequested   = "project.changes_requested"
	EventReportCreated             = "report.created"
	EventConstructStatusChanged    = "construct.status_changed"
	EventCommentCreated            = "comment.created"
	EventReactionAdded             = "reaction.added"
	EventUserRegistered            = "user.registered"
	EventUserDeleted               = "user.deleted"
	EventRoleUpdated               = "role.updated"
	EventModuleEnabled             = "module.enabled"
	EventModuleDisabled            = "module.disabled"
	EventPresetApplied             = "preset.applied"
	EventNotificationCreated       = "notification.created"
)

// PostEventPayload carries metadata for datalog publication and lifecycle events.
type PostEventPayload struct {
	PostID   int64  `json:"post_id"`
	AuthorID int64  `json:"author_id,omitempty"`
	Slug     string `json:"slug"`
	Title    string `json:"title"`
	Lang     string `json:"lang"`
	Status   string `json:"status"`
	NoIndex  bool   `json:"no_index"`
}

// ConstructEventPayload carries status transition metadata for constructs.
type ConstructEventPayload struct {
	ConstructID int64  `json:"construct_id"`
	Slug        string `json:"slug"`
	OldStatus   string `json:"old_status"`
	NewStatus   string `json:"new_status"`
	LatencyMS   int    `json:"latency_ms"`
}

// CommentEventPayload carries metadata for newly created comments (community modules).
type CommentEventPayload struct {
	CommentID      int64  `json:"comment_id"`
	PostID         int64  `json:"post_id"`
	TargetType     string `json:"target_type,omitempty"`
	TargetID       int64  `json:"target_id,omitempty"`
	ParentID       int64  `json:"parent_id,omitempty"`
	ParentAuthorID int64  `json:"parent_author_id,omitempty"`
	TargetAuthorID int64  `json:"target_author_id,omitempty"`
	TargetSlug     string `json:"target_slug,omitempty"`
	TargetTitle    string `json:"target_title,omitempty"`
	AuthorID       int64  `json:"author_id"`
	AuthorName     string `json:"author_name,omitempty"`
	Status         string `json:"status"`
	Excerpt        string `json:"excerpt,omitempty"`
}

// ReactionEventPayload carries metadata for added reactions (community modules).
type ReactionEventPayload struct {
	TargetType    string `json:"target_type"`
	TargetID      int64  `json:"target_id"`
	Kind          string `json:"kind"`
	ActorID       int64  `json:"actor_id"`
	ActorName     string `json:"actor_name,omitempty"`
	TargetOwnerID int64  `json:"target_owner_id,omitempty"`
	Delta         int    `json:"delta,omitempty"`
	TargetTitle   string `json:"target_title,omitempty"`
	TargetURL     string `json:"target_url,omitempty"`
}

// NotificationEventPayload broadcasts newly created user notifications for SSE badges (without secrets or PII).
type NotificationEventPayload struct {
	UserID         int64  `json:"user_id"`
	NotificationID int64  `json:"notification_id"`
	Kind           string `json:"kind"`
	UnreadCount    int    `json:"unread_count"`
	Title          string `json:"title"`
	TargetURL      string `json:"target_url,omitempty"`
}

// UserEventPayload carries metadata for user account lifecycle events (without secrets or PII).
type UserEventPayload struct {
	UserID   int64  `json:"user_id"`
	Username string `json:"username"`
	Role     string `json:"role"`
}

// RoleEventPayload carries metadata for RBAC role changes.
type RoleEventPayload struct {
	Role string `json:"role"`
	Op   string `json:"op"`
}

// ModuleEventPayload carries lifecycle metadata for enabled/disabled modules.
type ModuleEventPayload struct {
	ModuleID string `json:"module_id"`
	Version  string `json:"version"`
}

// PresetEventPayload identifies an applied deployment preset and its enabled modules.
type PresetEventPayload struct {
	Preset  string   `json:"preset"`
	Enabled []string `json:"enabled"`
}

// ModerationEventPayload carries moderation review decision metadata for posts and projects.
type ModerationEventPayload struct {
	TargetType   string `json:"target_type"`
	TargetID     int64  `json:"target_id"`
	SubmissionID int64  `json:"submission_id"`
	AuthorID     int64  `json:"author_id"`
	ReviewerID   int64  `json:"reviewer_id"`
	Status       string `json:"status"`
	Comment      string `json:"comment,omitempty"`
	Slug         string `json:"slug,omitempty"`
	Title        string `json:"title,omitempty"`
}

// ReportEventPayload carries user complaint or third-party module report creation events (e.g. comments).
type ReportEventPayload struct {
	ReportID    int64  `json:"report_id"`
	TargetType  string `json:"target_type"`
	TargetID    int64  `json:"target_id"`
	TargetLabel string `json:"target_label,omitempty"`
	ReporterID  int64  `json:"reporter_id"`
	ReasonCode  string `json:"reason_code"`
	Details     string `json:"details,omitempty"`
}

// PublishTyped broadcasts a typed domain event to subscribers on eventType and the "domain" stream.
func PublishTyped[T any](b *Bus, eventType string, payload T) {
	if b == nil || eventType == "" {
		return
	}
	ev := Event{
		Topic:   eventType,
		Type:    eventType,
		Payload: payload,
	}
	b.Publish(ev)
	if eventType != "domain" {
		b.Publish(Event{
			Topic:   "domain",
			Type:    eventType,
			Payload: payload,
		})
	}
}

// SubscribeTyped registers an asynchronous typed handler for eventType and returns a stop function.
func SubscribeTyped[T any](b *Bus, ctx context.Context, eventType string, handler func(context.Context, T)) func() {
	if b == nil || handler == nil || eventType == "" {
		return func() {}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ch, unsub := b.Subscribe(eventType, 64)
	stopCh := make(chan struct{})
	var stopOnce sync.Once
	done := make(chan struct{})
	stop := func() {
		stopOnce.Do(func() {
			close(stopCh)
			unsub()
			<-done
		})
	}

	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				unsub()
				return
			case <-stopCh:
				return
			case ev, ok := <-ch:
				if !ok {
					return
				}
				if ctx.Err() != nil {
					return
				}
				select {
				case <-stopCh:
					return
				default:
				}
				if p, ok := ev.Payload.(T); ok {
					safeInvokeTyped(ctx, eventType, handler, p)
				}
			}
		}
	}()

	return stop
}

func safeInvokeTyped[T any](ctx context.Context, eventType string, fn func(context.Context, T), payload T) {
	defer func() {
		if rec := recover(); rec != nil {
			slog.Error("eventbus typed subscriber panicked", "event", eventType, "panic", rec)
		}
	}()
	fn(ctx, payload)
}
