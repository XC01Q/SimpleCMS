package seo

import (
	"encoding/json"
	"html/template"
	"strings"
	"time"
)

// MarshalScriptJSON safely marshals a JSON-LD object for embedding inside <script type="application/ld+json">.
// encoding/json escapes '<', '>', and '&' as \u003c, \u003e, \u0026 so </script> cannot break out.
func MarshalScriptJSON(v any) (template.JS, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	// #nosec G203 -- json.Marshal escapes <, >, & preventing </script> breakout
	return template.JS(b), nil
}

// BuildWebSiteJSONLD creates Schema.org WebSite (+ optional SearchAction when datalogs search is enabled).
func BuildWebSiteJSONLD(siteName, baseURL, description string, enableSearch bool) map[string]any {
	base := strings.TrimRight(baseURL, "/")
	obj := map[string]any{
		"@context":    "https://schema.org",
		"@type":       "WebSite",
		"name":        siteName,
		"url":         base + "/",
		"description": description,
	}
	if enableSearch {
		obj["potentialAction"] = map[string]any{
			"@type":       "SearchAction",
			"target":      base + "/datalogs?q={search_term_string}",
			"query-input": "required name=search_term_string",
		}
	}
	return obj
}

// BuildPersonJSONLD creates Schema.org Person for the site owner card.
func BuildPersonJSONLD(name, role, bio, baseURL, avatarURL string) map[string]any {
	base := strings.TrimRight(baseURL, "/")
	obj := map[string]any{
		"@context": "https://schema.org",
		"@type":    "Person",
		"name":     name,
		"url":      base + "/",
	}
	if role != "" {
		obj["jobTitle"] = role
	}
	if bio != "" {
		obj["description"] = TruncateMeta(bio, 240)
	}
	if avatarURL != "" {
		if strings.HasPrefix(avatarURL, "/") {
			avatarURL = base + avatarURL
		}
		obj["image"] = avatarURL
	}
	return obj
}

// BuildBlogPostingJSONLD creates Schema.org BlogPosting for a datalog article.
func BuildBlogPostingJSONLD(title, description, url, imageURL, authorName, siteName, lang string, published, modified time.Time, tags []string) map[string]any {
	obj := map[string]any{
		"@context":         "https://schema.org",
		"@type":            "BlogPosting",
		"headline":         title,
		"description":      description,
		"mainEntityOfPage": url,
		"url":              url,
		"author": map[string]any{
			"@type": "Person",
			"name":  authorName,
		},
		"publisher": map[string]any{
			"@type": "Organization",
			"name":  siteName,
		},
		"datePublished": published.UTC().Format(time.RFC3339),
		"dateModified":  modified.UTC().Format(time.RFC3339),
	}
	if imageURL != "" {
		obj["image"] = imageURL
	}
	if lang != "" {
		obj["inLanguage"] = strings.ToLower(lang)
	}
	if len(tags) > 0 {
		obj["keywords"] = strings.Join(tags, ", ")
	}
	return obj
}

// BreadcrumbItem represents one visible and Schema.org breadcrumb segment.
type BreadcrumbItem struct {
	Name string
	URL  string
}

// BuildBreadcrumbJSONLD creates Schema.org BreadcrumbList matching visible HTML breadcrumbs.
func BuildBreadcrumbJSONLD(items []BreadcrumbItem) map[string]any {
	list := make([]map[string]any, 0, len(items))
	for i, it := range items {
		list = append(list, map[string]any{
			"@type":    "ListItem",
			"position": i + 1,
			"name":     it.Name,
			"item":     it.URL,
		})
	}
	return map[string]any{
		"@context":        "https://schema.org",
		"@type":           "BreadcrumbList",
		"itemListElement": list,
	}
}

// BuildSoftwareSourceCodeJSONLD creates Schema.org SoftwareSourceCode for a construct card.
func BuildSoftwareSourceCodeJSONLD(name, description, codeRepo, liveURL string, stackTags []string) map[string]any {
	obj := map[string]any{
		"@context":    "https://schema.org",
		"@type":       "SoftwareSourceCode",
		"name":        name,
		"description": description,
	}
	if codeRepo != "" {
		obj["codeRepository"] = codeRepo
	}
	if liveURL != "" {
		obj["url"] = liveURL
	}
	if len(stackTags) > 0 {
		obj["programmingLanguage"] = stackTags
	}
	return obj
}
