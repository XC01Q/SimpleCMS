package domain

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Centralized Unicode rune length limits for user-editable fields.
// Validation rejects values outside bounds rather than silently truncating.
const (
	MaxPostTitleLen        = 200
	MaxPostSlugLen         = 120
	MaxPostSummaryLen      = 500
	MaxPostExcerptLen      = 500
	MaxPostBodyLen         = 200_000
	MaxPostTagLen          = 48
	MaxPostTagsCount       = 20
	MaxSEOTitleLen         = 120
	MaxSEODescriptionLen   = 320
	MaxCanonicalURLLen     = 512
	MaxTranslationGroupLen = 120

	MaxConstructNameLen = 120
	MaxConstructSlugLen = 120
	MaxConstructDescLen = 2_000
	MaxConstructURLLen  = 512

	MaxCommentBodyLen       = 2_000
	MaxCommentBodyHardLimit = 10_000
	MaxGuestNameLen         = 48

	MaxSiteNameLen     = 120
	MaxSiteDomainLen   = 255
	MaxSiteSubtitleLen = 240
	MaxOwnerNameLen    = 80
	MaxOwnerRoleLen    = 120
	MaxOwnerBioLen     = 1_000

	MaxUserDisplayNameLen = 64
	MaxUserBioLen         = 500
	MaxReportDetailsLen   = 500
)

// FieldValidationError describes a validation failure for a specific field
// and wraps ErrValidation so callers using errors.Is still match.
type FieldValidationError struct {
	Field   string
	Code    string // "required" | "invalid_utf8" | "too_long" | "too_many" | "invalid"
	Max     int
	Actual  int
	Message string
}

// Error implements the error interface.
func (e *FieldValidationError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	switch e.Code {
	case "required":
		return fmt.Sprintf("%s is required", e.Field)
	case "invalid_utf8":
		return fmt.Sprintf("%s contains invalid UTF-8", e.Field)
	case "too_long":
		return fmt.Sprintf("%s exceeds maximum length of %d characters (got %d)", e.Field, e.Max, e.Actual)
	case "too_many":
		return fmt.Sprintf("%s exceeds maximum count of %d items (got %d)", e.Field, e.Max, e.Actual)
	default:
		return fmt.Sprintf("%s is invalid", e.Field)
	}
}

// Unwrap returns ErrValidation so errors.Is(err, ErrValidation) returns true.
func (e *FieldValidationError) Unwrap() error {
	return ErrValidation
}

// ValidateRequiredText validates that s is valid UTF-8, non-empty after trimming,
// and within maxRunes Unicode code points. It returns the trimmed string.
func ValidateRequiredText(field, s string, maxRunes int) (string, error) {
	if !utf8.ValidString(s) {
		return "", &FieldValidationError{Field: field, Code: "invalid_utf8"}
	}
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return "", &FieldValidationError{Field: field, Code: "required"}
	}
	n := utf8.RuneCountInString(trimmed)
	if maxRunes > 0 && n > maxRunes {
		return "", &FieldValidationError{Field: field, Code: "too_long", Max: maxRunes, Actual: n}
	}
	return trimmed, nil
}

// ValidateOptionalText validates that s is valid UTF-8 and within maxRunes
// Unicode code points. It returns the trimmed string (possibly empty).
func ValidateOptionalText(field, s string, maxRunes int) (string, error) {
	if !utf8.ValidString(s) {
		return "", &FieldValidationError{Field: field, Code: "invalid_utf8"}
	}
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return "", nil
	}
	n := utf8.RuneCountInString(trimmed)
	if maxRunes > 0 && n > maxRunes {
		return "", &FieldValidationError{Field: field, Code: "too_long", Max: maxRunes, Actual: n}
	}
	return trimmed, nil
}
