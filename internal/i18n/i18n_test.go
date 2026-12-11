package i18n_test

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"testing"
	"time"

	"github.com/simplecms/simplecms/internal/i18n"
)

var placeholderRE = regexp.MustCompile(`\{[a-zA-Z0-9_]+\}`)

func extractPlaceholders(s string) []string {
	m := placeholderRE.FindAllString(s, -1)
	uniq := make(map[string]struct{}, len(m))
	for _, p := range m {
		uniq[p] = struct{}{}
	}
	out := make([]string, 0, len(uniq))
	for p := range uniq {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func TestLocaleParityAndPlaceholders(t *testing.T) {
	baseKeys, err := i18n.Keys("en")
	if err != nil {
		t.Fatalf("load en keys: %v", err)
	}
	if len(baseKeys) < 100 {
		t.Fatalf("unexpectedly small locale catalog: %d keys", len(baseKeys))
	}

	baseSet := make(map[string]struct{}, len(baseKeys))
	for _, k := range baseKeys {
		baseSet[k] = struct{}{}
		v, ok := i18n.LookupRaw("en", k)
		if !ok || v == "" {
			t.Fatalf("empty value for base en key %q", k)
		}
	}

	for _, opt := range i18n.SupportedLanguages {
		keys, err := i18n.Keys(opt.Code)
		if err != nil {
			t.Fatalf("load %s keys: %v", opt.Code, err)
		}
		langSet := make(map[string]struct{}, len(keys))
		for _, k := range keys {
			langSet[k] = struct{}{}
			if _, exists := baseSet[k]; !exists {
				t.Errorf("locale %s has extra key %q not in en", opt.Code, k)
			}
			val, ok := i18n.LookupRaw(opt.Code, k)
			if !ok || val == "" {
				t.Errorf("locale %s has empty value for key %q", opt.Code, k)
			}
			baseVal, _ := i18n.LookupRaw("en", k)
			basePH := extractPlaceholders(baseVal)
			langPH := extractPlaceholders(val)
			if len(basePH) != len(langPH) {
				t.Errorf("locale %s key %q placeholders %v != en %v", opt.Code, k, langPH, basePH)
				continue
			}
			for i := range basePH {
				if basePH[i] != langPH[i] {
					t.Errorf("locale %s key %q placeholder mismatch %v != %v", opt.Code, k, langPH, basePH)
				}
			}
		}
		for _, k := range baseKeys {
			if _, exists := langSet[k]; !exists {
				t.Errorf("locale %s is missing key %q", opt.Code, k)
			}
		}
	}
}

func TestPluralRules(t *testing.T) {
	cases := []struct {
		lang  string
		count int
		want  string
	}{
		{"en", 0, "other"},
		{"en", 1, "one"},
		{"en", 2, "other"},
		{"fr", 0, "one"},
		{"fr", 1, "one"},
		{"fr", 2, "other"},
		{"ru", 1, "one"},
		{"ru", 2, "few"},
		{"ru", 5, "many"},
		{"ru", 11, "many"},
		{"ru", 21, "one"},
		{"uk", 3, "few"},
		{"uk", 14, "many"},
		{"uk", 24, "few"},
		{"ja", 1, "other"},
		{"ja", 5, "other"},
	}
	for _, tc := range cases {
		if got := i18n.PluralCategory(tc.lang, tc.count); got != tc.want {
			t.Errorf("PluralCategory(%q, %d) = %q want %q", tc.lang, tc.count, got, tc.want)
		}
	}
}

func TestResolveLangAndIsBot(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Accept-Language", "uk-UA,uk;q=0.9,en;q=0.8")
	if got := i18n.ResolveLang(req, ""); got != "uk" {
		t.Fatalf("ResolveLang from Accept-Language = %q want uk", got)
	}

	req.AddCookie(&http.Cookie{Name: "lang", Value: "ja"})
	if got := i18n.ResolveLang(req, "en"); got != "ja" {
		t.Fatalf("ResolveLang cookie priority = %q want ja", got)
	}

	if !i18n.IsBot("Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)") {
		t.Fatalf("expected Googlebot to be detected")
	}
	if i18n.IsBot("Mozilla/5.0 (X11; Linux x86_64) Gecko/20100101 Firefox/132.0") {
		t.Fatalf("did not expect Firefox UA to be classified as bot")
	}
}

func TestFormattingAcrossLocales(t *testing.T) {
	ts := time.Date(2026, 12, 11, 14, 30, 0, 0, time.UTC)
	if got := i18n.FormatDate("ja", &ts); got != "2026/12/11" {
		t.Fatalf("ja date = %q", got)
	}
	if got := i18n.FormatDate("de", &ts); got != "11.12.2026" {
		t.Fatalf("de date = %q", got)
	}
	if got := i18n.RelativeTime("ru", ts.Add(-3*time.Hour), ts); got != "3 часа назад" {
		t.Fatalf("ru relative time = %q", got)
	}
	if got := i18n.FormatBytes("uk", 2048); got != "2.0 КБ" {
		t.Fatalf("uk bytes = %q", got)
	}
	if js := i18n.ForJSJSON("ja"); js == "" || js == "{}" {
		t.Fatalf("expected non-empty JS dictionary JSON")
	}
}
