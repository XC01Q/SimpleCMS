package reactions

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
)

// Settings keys owned by the reactions module.
const (
	SettingAllowedKinds  = "reactions_allowed_kinds"
	SettingEnableDislike = "reactions_enable_dislike"
)

var emojiLabels = map[string]string{
	domain.ReactionLike:    "👍",
	domain.ReactionDislike: "👎",
	domain.ReactionHeart:   "❤️",
	domain.ReactionFire:    "🔥",
	domain.ReactionRocket:  "🚀",
	domain.ReactionEyes:    "👀",
}

// EmojiFor returns the display symbol for a reaction kind.
func EmojiFor(kind string) string {
	if sym, ok := emojiLabels[kind]; ok {
		return sym
	}
	return "★"
}

// Config configures active reaction types.
type Config struct {
	AllowedKinds  []string
	EnableDislike bool
}

// LoadConfig parses reaction settings into a Config.
func LoadConfig(settings map[string]string) Config {
	cfg := Config{
		AllowedKinds: append([]string(nil), domain.DefaultReactionsSet...),
	}
	if settings == nil {
		return cfg
	}
	if strings.EqualFold(strings.TrimSpace(settings[SettingEnableDislike]), "true") {
		cfg.EnableDislike = true
	}
	if raw := strings.TrimSpace(settings[SettingAllowedKinds]); raw != "" {
		var list []string
		seen := make(map[string]bool)
		for _, part := range strings.Split(raw, ",") {
			k := strings.ToLower(strings.TrimSpace(part))
			if _, known := emojiLabels[k]; known && k != domain.ReactionDislike && !seen[k] {
				seen[k] = true
				list = append(list, k)
			}
		}
		if len(list) > 0 {
			cfg.AllowedKinds = list
		}
	}
	if cfg.EnableDislike {
		hasDislike := false
		for _, k := range cfg.AllowedKinds {
			if k == domain.ReactionDislike {
				hasDislike = true
				break
			}
		}
		if !hasDislike {
			cfg.AllowedKinds = append(cfg.AllowedKinds, domain.ReactionDislike)
		}
	}
	return cfg
}

// Service manages atomic reactions, bookmarks, author/post subscriptions, and top engagement exports.
type Service struct {
	repo       domain.ReactionsRepository
	posts      domain.PostRepository
	constructs domain.ConstructRepository
	comments   domain.CommentsRepository
	accounts   domain.AccountsRepository
	settings   domain.SettingsRepository
	bus        *eventbus.Bus
	enabled    func() bool
}

// NewService constructs the reactions Service.
func NewService(
	repo domain.ReactionsRepository,
	posts domain.PostRepository,
	constructs domain.ConstructRepository,
	comments domain.CommentsRepository,
	accounts domain.AccountsRepository,
	settings domain.SettingsRepository,
	bus *eventbus.Bus,
	enabledFn func() bool,
) *Service {
	return &Service{
		repo:       repo,
		posts:      posts,
		constructs: constructs,
		comments:   comments,
		accounts:   accounts,
		settings:   settings,
		bus:        bus,
		enabled:    enabledFn,
	}
}

func (s *Service) isEnabled() bool {
	return s != nil && (s.enabled == nil || s.enabled())
}

// LoadConfig loads reaction configuration from settings.
func (s *Service) LoadConfig(ctx context.Context) Config {
	if s.settings == nil {
		return LoadConfig(nil)
	}
	all, _ := s.settings.GetAll(ctx)
	return LoadConfig(all)
}

// ToggleReaction atomically toggles or switches user's reaction on targetType/targetID and publishes EventReactionAdded.
func (s *Service) ToggleReaction(ctx context.Context, user *domain.User, targetType string, targetID int64, kind string) (domain.ReactionSummary, error) {
	if !s.isEnabled() || s.repo == nil {
		return domain.ReactionSummary{}, domain.ErrNotFound
	}
	if user == nil || (user.Status != "" && user.Status != domain.UserStatusActive) {
		return domain.ReactionSummary{}, domain.ErrUnauthorized
	}
	kind = strings.ToLower(strings.TrimSpace(kind))
	cfg := s.LoadConfig(ctx)
	allowed := false
	for _, k := range cfg.AllowedKinds {
		if k == kind {
			allowed = true
			break
		}
	}
	if !allowed {
		return domain.ReactionSummary{}, fmt.Errorf("%w: unsupported reaction kind %q", domain.ErrValidation, kind)
	}

	ownerID, title, targetURL, err := s.resolveReactionTarget(ctx, targetType, targetID)
	if err != nil {
		return domain.ReactionSummary{}, err
	}

	sum, prevKind, active, err := s.repo.ToggleReaction(ctx, targetType, targetID, user.ID, kind)
	if err != nil {
		return domain.ReactionSummary{}, err
	}

	if s.bus != nil {
		if prevKind != "" && prevKind != kind {
			eventbus.PublishTyped(s.bus, eventbus.EventReactionAdded, eventbus.ReactionEventPayload{
				TargetType:    targetType,
				TargetID:      targetID,
				Kind:          prevKind,
				ActorID:       user.ID,
				ActorName:     user.Username,
				TargetOwnerID: ownerID,
				Delta:         -1,
				TargetTitle:   title,
				TargetURL:     targetURL,
			})
		}
		delta := -1
		if active {
			delta = 1
		}
		eventbus.PublishTyped(s.bus, eventbus.EventReactionAdded, eventbus.ReactionEventPayload{
			TargetType:    targetType,
			TargetID:      targetID,
			Kind:          kind,
			ActorID:       user.ID,
			ActorName:     user.Username,
			TargetOwnerID: ownerID,
			Delta:         delta,
			TargetTitle:   title,
			TargetURL:     targetURL,
		})
	}
	return sum, nil
}

// GetSummary reads current counters and optional viewer vote cleanly even for anonymous visitors.
func (s *Service) GetSummary(ctx context.Context, targetType string, targetID, viewerID int64) (domain.ReactionSummary, error) {
	if !s.isEnabled() || s.repo == nil {
		return domain.ReactionSummary{}, domain.ErrNotFound
	}
	return s.repo.GetSummary(ctx, targetType, targetID, viewerID)
}

// ToggleBookmark saves/unsaves a post or project for user.
func (s *Service) ToggleBookmark(ctx context.Context, user *domain.User, targetType string, targetID int64) (bool, error) {
	if !s.isEnabled() || s.repo == nil {
		return false, domain.ErrNotFound
	}
	if user == nil || (user.Status != "" && user.Status != domain.UserStatusActive) {
		return false, domain.ErrUnauthorized
	}
	if targetType != domain.ModTargetPost && targetType != domain.ModTargetProject {
		return false, fmt.Errorf("%w: invalid bookmark target", domain.ErrValidation)
	}
	if _, _, _, err := s.resolveReactionTarget(ctx, targetType, targetID); err != nil {
		return false, err
	}
	return s.repo.ToggleBookmark(ctx, user.ID, targetType, targetID)
}

// IsBookmarked reports whether user bookmarked target.
func (s *Service) IsBookmarked(ctx context.Context, userID int64, targetType string, targetID int64) bool {
	if !s.isEnabled() || s.repo == nil || userID <= 0 {
		return false
	}
	ok, _ := s.repo.IsBookmarked(ctx, userID, targetType, targetID)
	return ok
}

// ListBookmarks returns bookmarks for user.
func (s *Service) ListBookmarks(ctx context.Context, userID int64) ([]domain.Bookmark, error) {
	if !s.isEnabled() || s.repo == nil || userID <= 0 {
		return nil, nil
	}
	return s.repo.ListBookmarks(ctx, userID)
}

// ToggleSubscription toggles user's subscription to an "author" or "post".
func (s *Service) ToggleSubscription(ctx context.Context, user *domain.User, targetType string, targetID int64) (bool, error) {
	if !s.isEnabled() || s.repo == nil {
		return false, domain.ErrNotFound
	}
	if user == nil || (user.Status != "" && user.Status != domain.UserStatusActive) {
		return false, domain.ErrUnauthorized
	}
	if targetType != "author" && targetType != domain.ModTargetPost {
		return false, fmt.Errorf("%w: invalid subscription target", domain.ErrValidation)
	}
	if targetID <= 0 {
		return false, domain.ErrValidation
	}
	return s.repo.ToggleSubscription(ctx, user.ID, targetType, targetID)
}

// IsSubscribed reports whether user is subscribed to targetType/targetID.
func (s *Service) IsSubscribed(ctx context.Context, userID int64, targetType string, targetID int64) bool {
	if !s.isEnabled() || s.repo == nil || userID <= 0 {
		return false
	}
	ok, _ := s.repo.IsSubscribed(ctx, userID, targetType, targetID)
	return ok
}

// ListSubscriptions lists active subscriptions for user.
func (s *Service) ListSubscriptions(ctx context.Context, userID int64) ([]domain.Subscription, error) {
	if !s.isEnabled() || s.repo == nil || userID <= 0 {
		return nil, nil
	}
	return s.repo.ListSubscriptions(ctx, userID)
}

// ListSubscribers lists user IDs subscribed to targetType/targetID.
func (s *Service) ListSubscribers(ctx context.Context, targetType string, targetID int64) ([]int64, error) {
	if !s.isEnabled() || s.repo == nil || targetID <= 0 {
		return nil, nil
	}
	return s.repo.ListSubscribers(ctx, targetType, targetID)
}

// ListTopReacted returns top reacted targets and ExportJSON serializes them cleanly.
func (s *Service) ListTopReacted(ctx context.Context, limit int) ([]domain.ReactionCount, error) {
	if !s.isEnabled() || s.repo == nil {
		return nil, nil
	}
	return s.repo.ListTopReacted(ctx, limit)
}

// ExportJSON exports current aggregated reaction counters cleanly.
func (s *Service) ExportJSON(ctx context.Context) ([]byte, error) {
	list, err := s.ListTopReacted(ctx, 500)
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(list, "", "  ")
}

func (s *Service) resolveReactionTarget(ctx context.Context, targetType string, targetID int64) (ownerID int64, title, targetURL string, err error) {
	if targetID <= 0 {
		return 0, "", "", domain.ErrValidation
	}
	switch targetType {
	case domain.ModTargetPost:
		if s.posts == nil {
			return 0, "", "", domain.ErrNotFound
		}
		p, err := s.posts.GetByID(ctx, targetID)
		if err != nil || p.Status != domain.PostStatusPublished {
			return 0, "", "", domain.ErrNotFound
		}
		return p.AuthorID, p.Title, "/datalogs/" + p.Slug, nil
	case domain.ModTargetProject:
		if s.constructs == nil {
			return 0, "", "", domain.ErrNotFound
		}
		c, err := s.constructs.GetByID(ctx, targetID)
		if err != nil || (c.PublishStatus != "" && c.PublishStatus != domain.PublishStatusPublished) {
			return 0, "", "", domain.ErrNotFound
		}
		return c.AuthorID, c.Name, "/constructs", nil
	case domain.ModTargetComment:
		if s.comments == nil {
			return 0, "", "", domain.ErrNotFound
		}
		cm, err := s.comments.GetByID(ctx, targetID)
		if err != nil || cm.Status != domain.CommentStatusPublished {
			return 0, "", "", domain.ErrNotFound
		}
		var owner int64
		if cm.AuthorID != nil {
			owner = *cm.AuthorID
		}
		url := "/"
		if cm.TargetType == domain.ModTargetPost && s.posts != nil {
			if p, pErr := s.posts.GetByID(ctx, cm.TargetID); pErr == nil {
				url = "/datalogs/" + p.Slug
			}
		} else if cm.TargetType == domain.ModTargetProject {
			url = "/constructs"
		}
		return owner, "comment", url, nil
	default:
		return 0, "", "", fmt.Errorf("%w: unsupported reaction target %q", domain.ErrValidation, targetType)
	}
}
