package module

import "strings"

// DefaultPreset is the built-in deployment preset selected when none is configured.
const DefaultPreset = "blog"

// PresetDef defines a curated bundle of modules and preset-level runtime setting overrides.
type PresetDef struct {
	ID               string
	LabelKey         string
	DescriptionKey   string
	Modules          []string
	SettingOverrides map[string]string
}

var builtinPresets = []PresetDef{
	{
		ID:             "minimal",
		LabelKey:       "preset.minimal.label",
		DescriptionKey: "preset.minimal.desc",
		Modules: []string{
			"core",
			"datalogs",
			"seo",
		},
	},
	{
		ID:             "blog",
		LabelKey:       "preset.blog.label",
		DescriptionKey: "preset.blog.desc",
		Modules: []string{
			"core",
			"datalogs",
			"seo",
			"constructs",
			"analytics",
			"i18n",
			"background",
		},
		SettingOverrides: map[string]string{
			"default_background": "static",
		},
	},
	{
		ID:             "community",
		LabelKey:       "preset.community.label",
		DescriptionKey: "preset.community.desc",
		Modules: []string{
			"core",
			"datalogs",
			"seo",
			"constructs",
			"analytics",
			"i18n",
			"background",
			// Future community-tier modules (skipped gracefully until registered):
			"accounts",
			"rbac",
			"moderation",
			"comments",
			"reactions",
			"notifications",
		},
		SettingOverrides: map[string]string{
			"default_background": "static",
		},
	},
	{
		ID:             "full",
		LabelKey:       "preset.full.label",
		DescriptionKey: "preset.full.desc",
		Modules: []string{
			"core",
			"datalogs",
			"seo",
			"constructs",
			"analytics",
			"i18n",
			"background",
			// Future community-tier modules (skipped gracefully until registered):
			"accounts",
			"rbac",
			"moderation",
			"comments",
			"reactions",
			"notifications",
			"cloudflare",
		},
		SettingOverrides: map[string]string{
			"default_background": "generative",
		},
	},
}

// AllPresets returns all built-in deployment presets in canonical order.
func AllPresets() []PresetDef {
	out := make([]PresetDef, len(builtinPresets))
	for i, p := range builtinPresets {
		mods := make([]string, len(p.Modules))
		copy(mods, p.Modules)
		var ov map[string]string
		if p.SettingOverrides != nil {
			ov = make(map[string]string, len(p.SettingOverrides))
			for k, v := range p.SettingOverrides {
				ov[k] = v
			}
		}
		out[i] = PresetDef{
			ID:               p.ID,
			LabelKey:         p.LabelKey,
			DescriptionKey:   p.DescriptionKey,
			Modules:          mods,
			SettingOverrides: ov,
		}
	}
	return out
}

// GetPreset returns the PresetDef for id (case-insensitive) and whether it exists.
func GetPreset(id string) (PresetDef, bool) {
	norm := strings.ToLower(strings.TrimSpace(id))
	for _, p := range AllPresets() {
		if p.ID == norm {
			return p, true
		}
	}
	return PresetDef{}, false
}

// IsValidPreset reports whether id matches a supported built-in preset name.
func IsValidPreset(id string) bool {
	_, ok := GetPreset(id)
	return ok
}
