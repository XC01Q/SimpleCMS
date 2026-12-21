package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/i18n"
	"github.com/simplecms/simplecms/internal/metrics"
)

// CLIHandler handles interactive cyber-terminal commands at POST /api/cli.
type CLIHandler struct {
	settings   domain.SettingsRepository
	posts      *cms.PostService
	constructs *cms.ConstructService
	metrics    *metrics.Collector
}

// NewCLIHandler creates a CLIHandler.
func NewCLIHandler(
	settings domain.SettingsRepository,
	posts *cms.PostService,
	constructs *cms.ConstructService,
	collector *metrics.Collector,
) *CLIHandler {
	return &CLIHandler{
		settings:   settings,
		posts:      posts,
		constructs: constructs,
		metrics:    collector,
	}
}

type cliRequest struct {
	Command string `json:"command"`
}

type cliResponse struct {
	Output     string `json:"output"`
	Theme      string `json:"theme,omitempty"`
	Background string `json:"background,omitempty"`
	BgScene    string `json:"bg_scene,omitempty"`
	Lang       string `json:"lang,omitempty"`
	Navigate   string `json:"navigate,omitempty"`
}

// Handle executes safe read-only terminal commands and returns JSON output.
func (h *CLIHandler) Handle(w http.ResponseWriter, r *http.Request) {
	sc := LoadSiteContextForRequest(r.Context(), r, h.settings, nil, "", false)
	if !sc.FeatureCLI {
		http.NotFound(w, r)
		return
	}

	var req cliRequest
	if strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeCLIJSON(w, http.StatusBadRequest, cliResponse{Output: i18n.T(sc.Lang, "cli.err_invalid_json")})
			return
		}
	} else {
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if err := r.ParseForm(); err != nil {
			writeCLIJSON(w, http.StatusBadRequest, cliResponse{Output: i18n.T(sc.Lang, "cli.err_invalid_json")})
			return
		}
		req.Command = r.FormValue("command")
	}

	raw := strings.TrimSpace(req.Command)
	if raw == "" {
		writeCLIJSON(w, http.StatusOK, cliResponse{Output: ""})
		return
	}

	fields := strings.Fields(raw)
	cmd := strings.ToLower(fields[0])
	args := fields[1:]

	var resp cliResponse
	switch cmd {
	case "help":
		resp.Output = i18n.T(sc.Lang, "cli.help")

	case "whoami":
		resp.Output = fmt.Sprintf("user=%s role=%s node=%s lang=%s",
			sc.OwnerName, fallbackStr(sc.OwnerRole, "operator"), sc.SiteName, sc.Lang)

	case "ls":
		if len(args) == 0 || args[0] == "logs" || args[0] == "datalogs" {
			if !sc.FeatureDatalogs {
				resp.Output = i18n.T(sc.Lang, "cli.mod_datalogs_off")
				break
			}
			posts, err := h.posts.List(r.Context(), domain.PostFilter{
				Status: domain.PostStatusPublished,
				Limit:  20,
			})
			if err != nil {
				resp.Output = "error listing datalogs"
				break
			}
			if len(posts) == 0 {
				resp.Output = i18n.T(sc.Lang, "cli.empty")
				break
			}
			var lines []string
			for _, p := range posts {
				date := "-"
				if p.PublishedAt != nil {
					date = p.PublishedAt.UTC().Format("2006.01.02")
				}
				lines = append(lines, fmt.Sprintf("%s  %s.md  [%s] (%dm)", date, p.Slug, p.Title, p.ReadingTimeMin))
			}
			resp.Output = strings.Join(lines, "\n")
		} else if args[0] == "constructs" {
			if !sc.FeatureConstructs {
				resp.Output = i18n.T(sc.Lang, "cli.mod_constructs_off")
				break
			}
			list, err := h.constructs.ListPublic(r.Context())
			if err != nil {
				resp.Output = "error listing constructs"
				break
			}
			if len(list) == 0 {
				resp.Output = i18n.T(sc.Lang, "cli.empty")
				break
			}
			var lines []string
			for _, c := range list {
				lines = append(lines, fmt.Sprintf("%-18s [%s] %dms", c.Name, strings.ToUpper(string(c.Status)), c.LastLatencyMS))
			}
			resp.Output = strings.Join(lines, "\n")
		} else {
			resp.Output = i18n.T(sc.Lang, "cli.ls_unknown", "target", args[0])
		}

	case "cat":
		if len(args) == 0 {
			resp.Output = i18n.T(sc.Lang, "cli.cat_usage")
			break
		}
		slug := strings.TrimSuffix(args[0], ".md")
		p, err := h.posts.GetBySlug(r.Context(), slug)
		if err != nil || p.Status != domain.PostStatusPublished {
			resp.Output = i18n.T(sc.Lang, "cli.cat_not_found", "slug", args[0])
			break
		}
		resp.Output = fmt.Sprintf("# %s\n%s\n-> %s", p.Title, p.Summary, LangPath(sc.Lang, sc.SiteLang, "/datalogs/"+p.Slug))

	case "status":
		if h.metrics == nil {
			resp.Output = i18n.T(sc.Lang, "cli.telemetry_off")
			break
		}
		snap := h.metrics.Snapshot(r.Context())
		resp.Output = i18n.T(sc.Lang, "cli.status_fmt",
			"uptime", snap.UptimeSec,
			"goroutines", snap.Goroutines,
			"mem", fmt.Sprintf("%.2f", float64(snap.MemAllocBytes)/(1024*1024)),
			"db", snap.DBSizeBytes,
			"readers", snap.ActiveReaders,
		)

	case "themes":
		resp.Output = i18n.T(sc.Lang, "cli.themes_list", "list", strings.Join(cms.AllowedThemes, ", "))

	case "theme":
		if len(args) == 0 {
			resp.Output = i18n.T(sc.Lang, "cli.theme_usage", "list", strings.Join(cms.AllowedThemes, ", "))
			break
		}
		target := strings.ToLower(args[0])
		if !cms.IsValidTheme(target) {
			resp.Output = i18n.T(sc.Lang, "cli.theme_unknown", "theme", target, "list", strings.Join(cms.AllowedThemes, ", "))
			break
		}
		resp.Theme = target
		resp.Output = i18n.T(sc.Lang, "cli.theme_set", "theme", target)

	case "bg":
		if len(args) == 0 {
			resp.Output = i18n.T(sc.Lang, "cli.bg_usage")
			break
		}
		sub := strings.ToLower(args[0])
		if sub == "scene" && len(args) >= 2 {
			scID := strings.ToLower(strings.TrimSpace(args[1]))
			if !IsValidBackgroundScene(scID) {
				resp.Output = i18n.T(sc.Lang, "cli.bg_scene_unknown", "scene", scID, "list", strings.Join(BuiltinBackgroundScenes, ", "))
				break
			}
			resp.Background = "scene"
			resp.BgScene = scID
			resp.Output = i18n.T(sc.Lang, "cli.bg_scene_set", "scene", scID)
			break
		}
		if sub != "scene" && sub != "rotate" && sub != "generative" && sub != "static" && sub != "off" {
			resp.Output = i18n.T(sc.Lang, "cli.bg_unknown", "mode", sub)
			break
		}
		mode := NormalizeBackgroundMode(sub)
		resp.Background = mode
		resp.Output = i18n.T(sc.Lang, "cli.bg_set", "mode", mode)

	case "lang":
		if len(args) == 0 {
			resp.Output = i18n.T(sc.Lang, "cli.lang_usage")
			break
		}
		code := strings.ToLower(args[0])
		if !i18n.IsSupported(code) {
			resp.Output = i18n.T(sc.Lang, "cli.lang_unknown", "lang", code)
			break
		}
		norm := i18n.NormalizeLang(code)
		resp.Lang = norm
		resp.Output = i18n.T(norm, "cli.lang_set", "lang", norm)
		resp.Navigate = "/lang/" + norm + "?next=/"

	default:
		resp.Output = i18n.T(sc.Lang, "cli.cmd_not_found", "cmd", cmd)
	}

	writeCLIJSON(w, http.StatusOK, resp)
}

func writeCLIJSON(w http.ResponseWriter, status int, payload cliResponse) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
