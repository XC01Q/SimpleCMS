package notifications

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/simplecms/simplecms/internal/accounts"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/i18n"
	"github.com/simplecms/simplecms/internal/mail"
	"github.com/simplecms/simplecms/internal/security"
)

// Settings keys owned by notifications module.
const (
	SettingMaxPerUser   = "notifications_max_per_user"
	SettingEmailEnabled = "notifications_email_enabled"
)

// Service delivers in-app (SSE + aggregated DB rows) and optional external-SMTP notifications.
type Service struct {
	repo        domain.NotificationsRepository
	accounts    domain.AccountsRepository
	posts       domain.PostRepository
	settings    domain.SettingsRepository
	vault       *security.Vault
	bus         *eventbus.Bus
	subscribers func(ctx context.Context, targetType string, targetID int64) ([]int64, error)
	baseURL     string
	adminPath   string
	enabled     func() bool
}

// NewService constructs the notifications Service.
func NewService(
	repo domain.NotificationsRepository,
	accountsRepo domain.AccountsRepository,
	posts domain.PostRepository,
	settings domain.SettingsRepository,
	vault *security.Vault,
	bus *eventbus.Bus,
	subscribersFn func(ctx context.Context, targetType string, targetID int64) ([]int64, error),
	baseURL string,
	adminPath string,
	enabledFn func() bool,
) *Service {
	return &Service{
		repo:        repo,
		accounts:    accountsRepo,
		posts:       posts,
		settings:    settings,
		vault:       vault,
		bus:         bus,
		subscribers: subscribersFn,
		baseURL:     baseURL,
		adminPath:   adminPath,
		enabled:     enabledFn,
	}
}

// SetSubscribersResolver sets an optional subscription lookup callback (e.g. wired from reactions service).
func (s *Service) SetSubscribersResolver(fn func(ctx context.Context, targetType string, targetID int64) ([]int64, error)) {
	s.subscribers = fn
}

func (s *Service) isEnabled() bool {
	return s != nil && (s.enabled == nil || s.enabled())
}

func (s *Service) maxPerUser(ctx context.Context) int {
	if s.settings != nil {
		if raw, err := s.settings.Get(ctx, SettingMaxPerUser); err == nil {
			if n, pErr := strconv.Atoi(strings.TrimSpace(raw)); pErr == nil && n >= 10 && n <= 2000 {
				return n
			}
		}
	}
	return 200
}

// CountUnread returns unread in-app notification count for userID (0 when disabled).
func (s *Service) CountUnread(ctx context.Context, userID int64) int {
	if !s.isEnabled() || s.repo == nil || userID <= 0 {
		return 0
	}
	cnt, _ := s.repo.CountUnread(ctx, userID)
	return cnt
}

// ListForUser lists notifications for userID.
func (s *Service) ListForUser(ctx context.Context, userID int64, limit int) ([]domain.Notification, error) {
	if !s.isEnabled() || s.repo == nil {
		return nil, domain.ErrNotFound
	}
	return s.repo.ListByUser(ctx, userID, limit)
}

// MarkRead marks one notification belonging to userID as read.
func (s *Service) MarkRead(ctx context.Context, userID, id int64) error {
	if !s.isEnabled() || s.repo == nil {
		return domain.ErrNotFound
	}
	return s.repo.MarkRead(ctx, userID, id)
}

// MarkAllRead marks all notifications belonging to userID as read.
func (s *Service) MarkAllRead(ctx context.Context, userID int64) error {
	if !s.isEnabled() || s.repo == nil {
		return domain.ErrNotFound
	}
	return s.repo.MarkAllRead(ctx, userID)
}

// GetPrefs loads per-user notification channel & category preferences.
func (s *Service) GetPrefs(ctx context.Context, userID int64) (domain.NotificationPrefs, error) {
	if !s.isEnabled() || s.repo == nil {
		return domain.NotificationPrefs{}, domain.ErrNotFound
	}
	return s.repo.GetPrefs(ctx, userID)
}

// SavePrefs updates per-user notification preferences.
func (s *Service) SavePrefs(ctx context.Context, p domain.NotificationPrefs) error {
	if !s.isEnabled() || s.repo == nil {
		return domain.ErrNotFound
	}
	return s.repo.SavePrefs(ctx, p)
}

// IsExternalSMTPReady checks whether external SMTP relay settings exist and pass validation (without exposing secrets).
func (s *Service) IsExternalSMTPReady(ctx context.Context) bool {
	cfg, err := s.loadSMTPConfig(ctx)
	if err != nil {
		return false
	}
	return mail.ValidateRelayConfig(cfg) == nil
}

func (s *Service) loadSMTPConfig(ctx context.Context) (mail.Config, error) {
	if s.settings == nil {
		return mail.Config{}, mail.ErrSMTPNotConfigured
	}
	all, _ := s.settings.GetAll(ctx)
	if !strings.EqualFold(strings.TrimSpace(all[SettingEmailEnabled]), "true") &&
		!strings.EqualFold(strings.TrimSpace(all[accounts.SettingSMTPEnabled]), "true") {
		return mail.Config{}, mail.ErrSMTPNotConfigured
	}
	port := 587
	if v, err := strconv.Atoi(strings.TrimSpace(all[accounts.SettingSMTPPort])); err == nil && v > 0 && v <= 65535 {
		port = v
	}
	var pass string
	if enc := strings.TrimSpace(all[accounts.SettingSMTPPassEnc]); enc != "" && s.vault != nil && s.vault.Enabled() {
		dec, err := s.vault.Decrypt(enc)
		if err == nil {
			pass = dec
		}
	}
	return mail.Config{
		Enabled:  strings.EqualFold(strings.TrimSpace(all[accounts.SettingSMTPEnabled]), "true"),
		Host:     strings.TrimSpace(all[accounts.SettingSMTPHost]),
		Port:     port,
		Username: strings.TrimSpace(all[accounts.SettingSMTPUser]),
		Password: pass,
		From:     strings.TrimSpace(all[accounts.SettingSMTPFrom]),
	}, nil
}

func (s *Service) dispatchToUser(ctx context.Context, n domain.Notification) {
	if !s.isEnabled() || s.repo == nil || n.UserID <= 0 {
		return
	}
	prefs, err := s.repo.GetPrefs(ctx, n.UserID)
	if err != nil {
		return
	}
	if !categoryAllowed(prefs, n.Kind) {
		return
	}

	if prefs.InAppEnabled {
		agg, createErr := s.repo.CreateOrAggregate(ctx, &n, s.maxPerUser(ctx))
		if createErr == nil && s.bus != nil {
			unread, _ := s.repo.CountUnread(ctx, n.UserID)
			evPayload := eventbus.NotificationEventPayload{
				UserID:         n.UserID,
				NotificationID: n.ID,
				Kind:           n.Kind,
				UnreadCount:    unread,
				Title:          n.Title,
				TargetURL:      n.TargetURL,
			}
			s.bus.Publish(eventbus.Event{
				Topic:     fmt.Sprintf("notif:user:%d", n.UserID),
				Type:      eventbus.EventNotificationCreated,
				Timestamp: n.UpdatedAt,
				Payload: map[string]any{
					"id":           n.ID,
					"kind":         n.Kind,
					"title":        n.Title,
					"target_url":   n.TargetURL,
					"unread_count": unread,
					"aggregated":   agg,
				},
			})
			eventbus.PublishTyped(s.bus, eventbus.EventNotificationCreated, evPayload)
		}
	}

	if prefs.EmailEnabled {
		s.trySendEmail(ctx, n)
	}
}

func categoryAllowed(p domain.NotificationPrefs, kind string) bool {
	switch kind {
	case domain.NotifKindReply:
		return p.NotifyReplies
	case domain.NotifKindModeration:
		return p.NotifyModeration
	case domain.NotifKindNewPost:
		return p.NotifyNewPosts
	case domain.NotifKindReaction:
		return p.NotifyReactions
	default:
		return true
	}
}

func (s *Service) trySendEmail(ctx context.Context, n domain.Notification) {
	if s.accounts == nil || s.vault == nil || !s.vault.Enabled() {
		return
	}
	cfg, err := s.loadSMTPConfig(ctx)
	if err != nil || mail.ValidateRelayConfig(cfg) != nil {
		return
	}
	u, err := s.accounts.GetUserByID(ctx, n.UserID)
	if err != nil || u.EmailEnc == "" || u.Status != domain.UserStatusActive {
		return
	}
	emailAddr, err := s.vault.Decrypt(u.EmailEnc)
	if err != nil || !strings.Contains(emailAddr, "@") {
		return
	}
	siteName := "SimpleCMS"
	baseURL := s.baseURL
	if s.settings != nil {
		if all, err := s.settings.GetAll(ctx); err == nil {
			if sn := strings.TrimSpace(all["site_name"]); sn != "" {
				siteName = sn
			}
			if dom := strings.TrimSpace(all["site_domain"]); dom != "" {
				baseURL = dom
			}
		}
	}
	subj, body := BuildLocalizedEmail(u.Lang, siteName, baseURL, s.adminPath, n)
	_ = mail.NewSender(cfg).Send(ctx, emailAddr, subj, body)
}

// HandleCommentCreated creates reply notifications for parent commenters, entry authors, and post subscribers.
func (s *Service) HandleCommentCreated(ctx context.Context, ev eventbus.CommentEventPayload) {
	if !s.isEnabled() || ev.Status != domain.CommentStatusPublished {
		return
	}
	targetURL := "/"
	if ev.TargetType == domain.ModTargetPost && ev.TargetSlug != "" {
		targetURL = "/datalogs/" + ev.TargetSlug
	} else if ev.TargetType == domain.ModTargetProject {
		targetURL = "/constructs"
	}
	actorName := strings.TrimSpace(ev.AuthorName)
	if actorName == "" {
		actorName = "guest"
	}

	notified := make(map[int64]bool)
	if ev.ParentAuthorID > 0 && ev.ParentAuthorID != ev.AuthorID {
		notified[ev.ParentAuthorID] = true
		s.dispatchToUser(ctx, domain.Notification{
			UserID:    ev.ParentAuthorID,
			Kind:      domain.NotifKindReply,
			ActorID:   ev.AuthorID,
			ActorName: actorName,
			Title:     fmt.Sprintf("@%s replied to your comment on %s", actorName, ev.TargetTitle),
			Body:      ev.Excerpt,
			TargetURL: targetURL,
		})
	}
	if ev.TargetAuthorID > 0 && ev.TargetAuthorID != ev.AuthorID && !notified[ev.TargetAuthorID] {
		notified[ev.TargetAuthorID] = true
		s.dispatchToUser(ctx, domain.Notification{
			UserID:    ev.TargetAuthorID,
			Kind:      domain.NotifKindReply,
			ActorID:   ev.AuthorID,
			ActorName: actorName,
			Title:     fmt.Sprintf("@%s commented on %s", actorName, ev.TargetTitle),
			Body:      ev.Excerpt,
			TargetURL: targetURL,
		})
	}
	if s.subscribers != nil && ev.TargetType == domain.ModTargetPost && ev.TargetID > 0 {
		subs, _ := s.subscribers(ctx, domain.ModTargetPost, ev.TargetID)
		for _, uid := range subs {
			if uid <= 0 || uid == ev.AuthorID || notified[uid] {
				continue
			}
			notified[uid] = true
			s.dispatchToUser(ctx, domain.Notification{
				UserID:    uid,
				Kind:      domain.NotifKindReply,
				ActorID:   ev.AuthorID,
				ActorName: actorName,
				Title:     fmt.Sprintf("@%s posted a comment on %s", actorName, ev.TargetTitle),
				Body:      ev.Excerpt,
				TargetURL: targetURL,
			})
		}
	}
}

// HandleModerationDecision notifies an author when their submission is approved, rejected, or changes requested.
func (s *Service) HandleModerationDecision(ctx context.Context, ev eventbus.ModerationEventPayload) {
	if !s.isEnabled() || ev.AuthorID <= 0 || ev.AuthorID == ev.ReviewerID {
		return
	}
	targetURL := "/me"
	if ev.Status == domain.ModStatusApproved && ev.TargetType == domain.ModTargetPost && ev.Slug != "" {
		targetURL = "/datalogs/" + ev.Slug
	}
	s.dispatchToUser(ctx, domain.Notification{
		UserID:    ev.AuthorID,
		Kind:      domain.NotifKindModeration,
		ActorID:   ev.ReviewerID,
		ActorName: "moderator",
		Title:     fmt.Sprintf("%s #%d [%s]: %s", ev.TargetType, ev.TargetID, ev.Status, ev.Title),
		Body:      ev.Comment,
		TargetURL: targetURL,
	})
}

// HandlePostPublished notifies subscribers following an author when a new post is published.
func (s *Service) HandlePostPublished(ctx context.Context, ev eventbus.PostEventPayload) {
	if !s.isEnabled() || s.subscribers == nil || ev.AuthorID <= 0 || ev.Status != string(domain.PostStatusPublished) {
		return
	}
	subs, err := s.subscribers(ctx, "author", ev.AuthorID)
	if err != nil {
		return
	}
	for _, uid := range subs {
		if uid <= 0 || uid == ev.AuthorID {
			continue
		}
		s.dispatchToUser(ctx, domain.Notification{
			UserID:    uid,
			Kind:      domain.NotifKindNewPost,
			ActorID:   ev.AuthorID,
			Title:     ev.Title,
			TargetURL: "/datalogs/" + ev.Slug,
		})
	}
}

// HandleReactionAdded creates or aggregates ("and N more") unread reaction notifications for content owners.
func (s *Service) HandleReactionAdded(ctx context.Context, ev eventbus.ReactionEventPayload) {
	if !s.isEnabled() || ev.Delta <= 0 || ev.TargetOwnerID <= 0 || ev.TargetOwnerID == ev.ActorID {
		return
	}
	actorName := strings.TrimSpace(ev.ActorName)
	if actorName == "" {
		actorName = "user"
	}
	s.dispatchToUser(ctx, domain.Notification{
		UserID:    ev.TargetOwnerID,
		Kind:      domain.NotifKindReaction,
		GroupKey:  fmt.Sprintf("rx:%s:%d:%s", ev.TargetType, ev.TargetID, ev.Kind),
		ActorID:   ev.ActorID,
		ActorName: actorName,
		Title:     fmt.Sprintf("[%s] %s", ev.Kind, ev.TargetTitle),
		TargetURL: ev.TargetURL,
	})
}

// FormatActorText formats a notification actor string including aggregated "+ N" counts in user's language.
func FormatActorText(lang string, n domain.Notification) string {
	if n.ActorName == "" {
		return n.Title
	}
	if n.ExtraCount <= 0 {
		return "@" + n.ActorName
	}
	more := i18n.Tn(lang, "notif.and_more", n.ExtraCount)
	if strings.Contains(more, "notif.and_more") {
		more = fmt.Sprintf("and %d more", n.ExtraCount)
	}
	return "@" + n.ActorName + " " + more
}
