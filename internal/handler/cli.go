package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/domain"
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
	Navigate   string `json:"navigate,omitempty"`
}

// Handle executes safe read-only terminal commands and returns JSON output.
func (h *CLIHandler) Handle(w http.ResponseWriter, r *http.Request) {
	sc := LoadSiteContext(r.Context(), h.settings, nil)
	if !sc.FeatureCLI {
		http.NotFound(w, r)
		return
	}

	var req cliRequest
	if strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeCLIJSON(w, http.StatusBadRequest, cliResponse{Output: "error: invalid JSON payload"})
			return
		}
	} else {
		_ = r.ParseForm()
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
		resp.Output = strings.Join([]string{
			"Available commands:",
			"  help              Show this command reference",
			"  whoami            Show node & operator identity",
			"  ls logs           List published datalog entries",
			"  cat <slug>        Open or inspect datalog summary",
			"  ls constructs     List tracked projects/daemons",
			"  status            Show live node telemetry",
			"  themes            List available color themes",
			"  theme <name>      Switch active UI theme",
			"  bg <mode>         Set background (generative|static|off)",
			"  clear             Clear terminal output",
		}, "\n")

	case "whoami":
		resp.Output = fmt.Sprintf("user=%s role=%s node=%s lang=%s",
			sc.OwnerName, fallbackStr(sc.OwnerRole, "operator"), sc.SiteName, sc.Lang)

	case "ls":
		if len(args) == 0 || args[0] == "logs" || args[0] == "datalogs" {
			if !sc.FeatureDatalogs {
				resp.Output = "datalogs module is disabled"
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
				resp.Output = "(empty)"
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
				resp.Output = "constructs module is disabled"
				break
			}
			list, err := h.constructs.List(r.Context())
			if err != nil {
				resp.Output = "error listing constructs"
				break
			}
			if len(list) == 0 {
				resp.Output = "(empty)"
				break
			}
			var lines []string
			for _, c := range list {
				lines = append(lines, fmt.Sprintf("%-18s [%s] %dms", c.Name, strings.ToUpper(string(c.Status)), c.LastLatencyMS))
			}
			resp.Output = strings.Join(lines, "\n")
		} else {
			resp.Output = fmt.Sprintf("ls: unknown target %q (try 'ls logs' or 'ls constructs')", args[0])
		}

	case "cat":
		if len(args) == 0 {
			resp.Output = "usage: cat <slug>"
			break
		}
		slug := strings.TrimSuffix(args[0], ".md")
		p, err := h.posts.GetBySlug(r.Context(), slug)
		if err != nil || p.Status != domain.PostStatusPublished {
			resp.Output = fmt.Sprintf("cat: %s: no such datalog", args[0])
			break
		}
		resp.Output = fmt.Sprintf("# %s\n%s\n-> /datalogs/%s", p.Title, p.Summary, p.Slug)

	case "status":
		if h.metrics == nil {
			resp.Output = "telemetry unavailable"
			break
		}
		snap := h.metrics.Snapshot(r.Context())
		resp.Output = fmt.Sprintf("uptime=%ds goroutines=%d mem_alloc=%.2fMB db_bytes=%d active_readers=%d",
			snap.UptimeSec, snap.Goroutines, float64(snap.MemAllocBytes)/(1024*1024), snap.DBSizeBytes, snap.ActiveReaders)

	case "themes":
		resp.Output = "themes: " + strings.Join(cms.AllowedThemes, ", ")

	case "theme":
		if len(args) == 0 {
			resp.Output = "usage: theme <name>\navailable: " + strings.Join(cms.AllowedThemes, ", ")
			break
		}
		target := strings.ToLower(args[0])
		if !cms.IsValidTheme(target) {
			resp.Output = fmt.Sprintf("unknown theme %q. available: %s", target, strings.Join(cms.AllowedThemes, ", "))
			break
		}
		resp.Theme = target
		resp.Output = fmt.Sprintf("theme switched to %q", target)

	case "bg":
		if len(args) == 0 {
			resp.Output = "usage: bg <generative|static|off>"
			break
		}
		mode := strings.ToLower(args[0])
		if mode != "generative" && mode != "static" && mode != "off" {
			resp.Output = fmt.Sprintf("unknown background mode %q (generative|static|off)", mode)
			break
		}
		resp.Background = mode
		resp.Output = fmt.Sprintf("background mode set to %q", mode)

	default:
		resp.Output = fmt.Sprintf("command not found: %s (type 'help')", cmd)
	}

	writeCLIJSON(w, http.StatusOK, resp)
}

func writeCLIJSON(w http.ResponseWriter, status int, payload cliResponse) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
