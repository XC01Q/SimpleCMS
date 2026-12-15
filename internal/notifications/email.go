package notifications

import (
	"fmt"
	"net"
	"net/url"
	"strings"

	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/i18n"
)

// SafePublicBaseURL returns a sanitized public https/http URL or "" if base points to localhost/private/internal hosts
// (protecting origin IP and internal hostnames from ever leaking into outbound notification emails).
func SafePublicBaseURL(raw string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return ""
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
			return ""
		}
	}
	return u.Scheme + "://" + u.Host
}

// SafePublicTargetPath sanitizes target links so admin paths, internal hosts, or protocol-relative redirects never enter emails.
func SafePublicTargetPath(targetURL, adminPath string) string {
	t := strings.TrimSpace(targetURL)
	if t == "" || !strings.HasPrefix(t, "/") || strings.HasPrefix(t, "//") || strings.ContainsAny(t, "\r\n\\") {
		return ""
	}
	if adm := strings.TrimRight(strings.TrimSpace(adminPath), "/"); adm != "" && strings.HasPrefix(t, adm) {
		return ""
	}
	return t
}

// BuildLocalizedEmail formats a localized plain-text subject & body without exposing internal IPs or hidden admin URLs.
func BuildLocalizedEmail(lang, siteName, baseURL, adminPath string, n domain.Notification) (subject, body string) {
	lang = i18n.NormalizeLang(lang)
	if siteName == "" {
		siteName = "SimpleCMS"
	}

	kindLabel := translateOrFallback(lang, "notif.kind."+n.Kind, n.Kind)
	subject = fmt.Sprintf("[%s] %s: %s", siteName, kindLabel, sanitizeLine(n.Title))

	var b strings.Builder
	b.WriteString(translateOrFallback(lang, "notif.email.greeting", "Hello,"))
	b.WriteString("\n\n")
	b.WriteString(n.Title)
	b.WriteByte('\n')
	if n.Body != "" {
		b.WriteString(n.Body)
		b.WriteByte('\n')
	}
	if pubBase := SafePublicBaseURL(baseURL); pubBase != "" {
		if rel := SafePublicTargetPath(n.TargetURL, adminPath); rel != "" {
			b.WriteByte('\n')
			b.WriteString(pubBase + rel)
			b.WriteByte('\n')
		}
	}
	b.WriteByte('\n')
	b.WriteString(translateOrFallback(lang, "notif.email.manage_hint", "Manage your notification preferences on your /me/notifications page."))
	b.WriteByte('\n')
	return subject, b.String()
}

func sanitizeLine(s string) string {
	return strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(s))
}

func translateOrFallback(lang, key, fallback string) string {
	val := i18n.T(lang, key)
	if val == "" || val == key {
		return fallback
	}
	return val
}
