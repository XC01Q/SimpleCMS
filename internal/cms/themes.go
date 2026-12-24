package cms

import "strings"

// ThemeMeta describes a built-in Cyber-GNOME theme for shared rendering across
// setup and admin settings templates.
type ThemeMeta struct {
	ID        string
	NameKey   string
	DescKey   string
	Swatches  []string
	IsDefault bool
}

var builtinThemes = []ThemeMeta{
	{
		ID:        "gnome-dark",
		NameKey:   "theme.gnome_dark.name",
		DescKey:   "theme.gnome_dark.desc",
		Swatches:  []string{"#161618", "#242424", "#3584e4", "#2ec27e", "#ff7800"},
		IsDefault: true,
	},
	{
		ID:        "blueprint-cyan",
		NameKey:   "theme.blueprint_cyan.name",
		DescKey:   "theme.blueprint_cyan.desc",
		Swatches:  []string{"#060d18", "#0b182b", "#00e5ff", "#3b82f6", "#38bdf8"},
		IsDefault: false,
	},
	{
		ID:        "gits-phosphor",
		NameKey:   "theme.gits_phosphor.name",
		DescKey:   "theme.gits_phosphor.desc",
		Swatches:  []string{"#070b0a", "#0d1412", "#00f0b5", "#14b8a6", "#f2c94c"},
		IsDefault: false,
	},
	{
		ID:        "dedsec-crimson",
		NameKey:   "theme.dedsec_crimson.name",
		DescKey:   "theme.dedsec_crimson.desc",
		Swatches:  []string{"#09090b", "#121216", "#ff2a4b", "#22c55e", "#facc15"},
		IsDefault: false,
	},
	{
		ID:        "night-city",
		NameKey:   "theme.night_city.name",
		DescKey:   "theme.night_city.desc",
		Swatches:  []string{"#0b0a08", "#15120d", "#fcee0a", "#00f0ff", "#ff003c"},
		IsDefault: false,
	},
}

// Themes returns a copy of all built-in theme metadata entries in display order.
func Themes() []ThemeMeta {
	out := make([]ThemeMeta, len(builtinThemes))
	for i, t := range builtinThemes {
		sw := make([]string, len(t.Swatches))
		copy(sw, t.Swatches)
		t.Swatches = sw
		out[i] = t
	}
	return out
}

// ResolveTheme returns id when valid, or the default theme ("gnome-dark").
func ResolveTheme(id string) string {
	trimmed := strings.TrimSpace(id)
	if IsValidTheme(trimmed) {
		return trimmed
	}
	return "gnome-dark"
}
