package i18n

import (
	"fmt"
	"time"

	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

func printerFor(lang string) *message.Printer {
	norm := NormalizeLang(lang)
	tag, err := language.Parse(norm)
	if err != nil {
		tag = language.English
	}
	return message.NewPrinter(tag)
}

// FormatNumber formats an integer with locale grouping separators.
func FormatNumber(lang string, n int64) string {
	return printerFor(lang).Sprintf("%d", n)
}

// FormatDate formats a date in the locale's standard numeric order.
func FormatDate(lang string, t *time.Time) string {
	if t == nil || t.IsZero() {
		return "-"
	}
	u := t.UTC()
	switch NormalizeLang(lang) {
	case "ja":
		return fmt.Sprintf("%04d/%02d/%02d", u.Year(), u.Month(), u.Day())
	case "ru", "uk", "de":
		return fmt.Sprintf("%02d.%02d.%04d", u.Day(), u.Month(), u.Year())
	case "fr", "es":
		return fmt.Sprintf("%02d/%02d/%04d", u.Day(), u.Month(), u.Year())
	default:
		return u.Format("2006-01-02")
	}
}

// FormatDateTime formats date + time consistently in UTC using locale date order.
func FormatDateTime(lang string, t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	u := t.UTC()
	return FormatDate(lang, &u) + " " + u.Format("15:04")
}

// FormatBytes formats a byte count with localized unit labels.
func FormatBytes(lang string, b int64) string {
	if b < 1024 {
		return fmt.Sprintf("%d %s", b, T(lang, "time.unit_b"))
	}
	kb := float64(b) / 1024.0
	if kb < 1024 {
		return fmt.Sprintf("%.1f %s", kb, T(lang, "time.unit_kb"))
	}
	return fmt.Sprintf("%.2f %s", kb/1024.0, T(lang, "time.unit_mb"))
}

// RelativeTime formats an elapsed duration relative to now in the target locale.
func RelativeTime(lang string, t time.Time, now time.Time) string {
	if t.IsZero() {
		return "-"
	}
	diff := now.Sub(t)
	if diff < 0 {
		diff = 0
	}
	if diff < time.Hour {
		return T(lang, "time.just_now")
	}
	hours := int(diff.Hours())
	if hours < 24 {
		return Tn(lang, "time.hours_ago", hours)
	}
	days := hours / 24
	return Tn(lang, "time.days_ago", days)
}
