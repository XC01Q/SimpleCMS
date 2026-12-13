package module_test

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/module"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/security"
)

type stubModule struct {
	module.BaseModule
	id         string
	version    string
	deps       []string
	migrations fs.FS
	assets     fs.FS
	routePath  string
	navs       []module.NavItem
	jobs       []module.Job
}

func (s stubModule) ID() string              { return s.id }
func (s stubModule) Version() string         { return s.version }
func (s stubModule) Deps() []string          { return s.deps }
func (s stubModule) Migrations() fs.FS       { return s.migrations }
func (s stubModule) Assets() fs.FS           { return s.assets }
func (s stubModule) NavItems() []module.NavItem { return s.navs }
func (s stubModule) Jobs() []module.Job      { return s.jobs }
func (s stubModule) Routes(r module.Router) {
	if s.routePath == "" {
		return
	}
	r.HandleFunc("GET "+s.routePath, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok:" + s.id))
	})
}

func TestRegistryTopologicalSortAndErrors(t *testing.T) {
	reg := module.NewRegistry(module.RegistryOptions{})
	_ = reg.Register(stubModule{id: "seo", version: "1.0.0", deps: []string{"core", "datalogs"}})
	_ = reg.Register(stubModule{id: "datalogs", version: "1.0.0", deps: []string{"core"}})
	_ = reg.Register(stubModule{id: "core", version: "1.0.0"})

	ordered, err := reg.Resolve()
	if err != nil {
		t.Fatalf("resolve failed: %v", err)
	}
	if len(ordered) != 3 || ordered[0].ID() != "core" || ordered[1].ID() != "datalogs" || ordered[2].ID() != "seo" {
		t.Fatalf("unexpected topological order: [%s, %s, %s]", ordered[0].ID(), ordered[1].ID(), ordered[2].ID())
	}

	// Missing hard dependency produces explicit ErrMissingDependency.
	missingReg := module.NewRegistry(module.RegistryOptions{})
	_ = missingReg.Register(stubModule{id: "analytics", version: "1.0.0", deps: []string{"core"}})
	if _, err := missingReg.Resolve(); !errors.Is(err, module.ErrMissingDependency) {
		t.Fatalf("expected ErrMissingDependency, got %v", err)
	}

	// Cycle detection produces ErrCyclicDependency.
	cycleReg := module.NewRegistry(module.RegistryOptions{})
	_ = cycleReg.Register(stubModule{id: "a", version: "1.0.0", deps: []string{"b"}})
	_ = cycleReg.Register(stubModule{id: "b", version: "1.0.0", deps: []string{"a"}})
	if _, err := cycleReg.Resolve(); !errors.Is(err, module.ErrCyclicDependency) {
		t.Fatalf("expected ErrCyclicDependency, got %v", err)
	}
}

func TestRegistryPresetsAndMissingFutureModules(t *testing.T) {
	ctx := context.Background()
	reg := module.NewRegistry(module.RegistryOptions{})
	for _, id := range []string{"core", "datalogs", "seo", "constructs", "analytics", "cloudflare", "i18n", "background"} {
		deps := []string{"core"}
		if id == "core" {
			deps = nil
		}
		_ = reg.Register(stubModule{id: id, version: "1.0.0", deps: deps})
	}

	if err := reg.Configure(ctx, module.ConfigureOptions{Preset: "minimal"}); err != nil {
		t.Fatalf("configure minimal: %v", err)
	}
	if !reg.IsEnabled("core") || !reg.IsEnabled("datalogs") || !reg.IsEnabled("seo") {
		t.Fatalf("minimal preset must enable core, datalogs, seo: %v", reg.EnabledIDs())
	}
	if reg.IsEnabled("constructs") || reg.IsEnabled("cloudflare") {
		t.Fatalf("minimal preset must leave constructs and cloudflare disabled: %v", reg.EnabledIDs())
	}

	// "community" lists future unregistered modules (accounts, rbac, ...) which must be skipped cleanly.
	if err := reg.Configure(ctx, module.ConfigureOptions{Preset: "community"}); err != nil {
		t.Fatalf("configure community with unregistered future modules failed: %v", err)
	}
	if !reg.IsEnabled("analytics") || reg.IsEnabled("cloudflare") {
		t.Fatalf("community preset state mismatch: %v", reg.EnabledIDs())
	}

	// SIMPLECMS_MODULES must reject missing hard dep.
	if err := reg.Configure(ctx, module.ConfigureOptions{ExplicitModules: "seo"}); err != nil {
		t.Fatalf("seo depends only on core (always enabled), got %v", err)
	}
	_ = reg.Register(stubModule{id: "submod", version: "1.0.0", deps: []string{"datalogs"}})
	if err := reg.Configure(ctx, module.ConfigureOptions{ExplicitModules: "submod"}); !errors.Is(err, module.ErrMissingDependency) {
		t.Fatalf("expected ErrMissingDependency when hard dep omitted from SIMPLECMS_MODULES, got %v", err)
	}
}

func TestDisabledModuleRoutes404NavHiddenJobsStoppedAndDataPreserved(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate core: %v", err)
	}

	bus := eventbus.New()
	defer bus.Close()

	vault, err := security.NewVault("unit-test-secret-0123456789abcdef")
	if err != nil {
		t.Fatalf("vault: %v", err)
	}

	var jobRunning atomic.Int32
	jobCancelled := make(chan struct{}, 2)

	reg := module.NewRegistry(module.RegistryOptions{
		Settings: sqlite.NewSettingsRepo(db),
		Migrator: db,
		Vault:    vault,
		Bus:      bus,
	})
	_ = reg.Register(stubModule{id: "core", version: "1.0.0"})
	_ = reg.Register(stubModule{
		id:        "notes",
		version:   "1.0.0",
		deps:      []string{"core"},
		routePath: "/notes",
		migrations: fstest.MapFS{
			"0001_notes.sql": {Data: []byte(`CREATE TABLE IF NOT EXISTS mod_notes (id INTEGER PRIMARY KEY, body TEXT NOT NULL);`)},
		},
		assets: fstest.MapFS{
			"notes.js": {Data: []byte("console.log('notes');")},
		},
		navs: []module.NavItem{{
			ID:       "nav-notes",
			Scope:    module.NavScopePublic,
			LabelKey: "nav.notes",
			Path:     "/notes",
			Order:    10,
		}},
		jobs: []module.Job{{
			Name: "notes-worker",
			Run: func(jctx context.Context) error {
				jobRunning.Store(1)
				<-jctx.Done()
				jobRunning.Store(0)
				jobCancelled <- struct{}{}
				return jctx.Err()
			},
		}},
	})
	_ = reg.Register(stubModule{
		id:        "notes_ext",
		version:   "1.0.0",
		deps:      []string{"notes"},
		routePath: "/notes-ext",
	})

	if err := reg.Configure(ctx, module.ConfigureOptions{ExplicitModules: "all"}); err != nil {
		t.Fatalf("configure: %v", err)
	}
	if err := reg.RunMigrations(ctx); err != nil {
		t.Fatalf("run migrations: %v", err)
	}
	mux := http.NewServeMux()
	if err := reg.MountRoutes(mux, "/_sysadmin", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "404 uniform", http.StatusNotFound)
	}); err != nil {
		t.Fatalf("mount routes: %v", err)
	}
	if err := reg.StartJobs(ctx); err != nil {
		t.Fatalf("start jobs: %v", err)
	}
	defer reg.StopJobs()

	// Insert module data while enabled.
	if _, err := db.SQL().ExecContext(ctx, `INSERT INTO mod_notes (body) VALUES ('persisted-note')`); err != nil {
		t.Fatalf("insert note: %v", err)
	}

	// Enabled route & asset return 200; nav is visible.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/notes", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "ok:notes") {
		t.Fatalf("expected 200 ok:notes, got %d (%s)", rec.Code, rec.Body.String())
	}
	assetRec := httptest.NewRecorder()
	mux.ServeHTTP(assetRec, httptest.NewRequest(http.MethodGet, "/static/modules/notes/notes.js", nil))
	if assetRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for enabled module asset, got %d", assetRec.Code)
	}
	if len(reg.NavItems(module.NavScopePublic)) != 1 {
		t.Fatalf("expected 1 public nav item, got %d", len(reg.NavItems(module.NavScopePublic)))
	}

	// Disabling notes without cascade refuses because notes_ext depends on it.
	if _, err := reg.Disable(ctx, "notes", false); !errors.Is(err, module.ErrHasDependents) {
		t.Fatalf("expected ErrHasDependents when disabling required module, got %v", err)
	}
	if _, err := reg.Disable(ctx, "core", true); !errors.Is(err, module.ErrCoreProtected) {
		t.Fatalf("expected ErrCoreProtected when disabling core, got %v", err)
	}

	// Disable with cascade=true stops worker, hides nav, returns uniform 404 on routes & assets, and preserves DB rows.
	if _, err := reg.Disable(ctx, "notes", true); err != nil {
		t.Fatalf("cascade disable failed: %v", err)
	}
	select {
	case <-jobCancelled:
	case <-time.After(time.Second):
		t.Fatal("expected module job to stop on disable")
	}
	if jobRunning.Load() != 0 {
		t.Fatal("expected worker stopped after disable")
	}
	if reg.IsEnabled("notes") || reg.IsEnabled("notes_ext") {
		t.Fatal("expected both notes and dependent notes_ext disabled")
	}
	if len(reg.NavItems(module.NavScopePublic)) != 0 {
		t.Fatalf("expected 0 public nav items when disabled, got %d", len(reg.NavItems(module.NavScopePublic)))
	}

	for _, path := range []string{"/notes", "/notes-ext", "/static/modules/notes/notes.js"} {
		r := httptest.NewRecorder()
		mux.ServeHTTP(r, httptest.NewRequest(http.MethodGet, path, nil))
		if r.Code != http.StatusNotFound || !strings.Contains(r.Body.String(), "404 uniform") {
			t.Fatalf("expected uniform 404 for disabled %s, got %d (%s)", path, r.Code, r.Body.String())
		}
	}

	// Verify DB records preserved after disable + re-enable.
	var count int
	if err := db.SQL().QueryRowContext(ctx, `SELECT COUNT(*) FROM mod_notes WHERE body='persisted-note'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("expected preserved DB row, got count=%d err=%v", count, err)
	}
	if _, err := reg.Enable(ctx, "notes"); err != nil {
		t.Fatalf("re-enable failed: %v", err)
	}
	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/notes", nil))
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 after re-enable, got %d", rec2.Code)
	}

	// Sensitive setting must encrypt at rest via Vault.
	def := module.SettingDef{
		Key:       "notes_api_key",
		ModuleID:  "notes",
		Type:      module.SettingSecret,
		Sensitive: true,
	}
	if err := reg.SaveModuleSetting(ctx, def, "super-secret-token"); err != nil {
		t.Fatalf("save sensitive setting: %v", err)
	}
	rawStored, err := sqlite.NewSettingsRepo(db).Get(ctx, "notes_api_key")
	if err != nil || rawStored == "" || rawStored == "super-secret-token" {
		t.Fatalf("sensitive setting stored unencrypted in DB: %q err=%v", rawStored, err)
	}
	dec, err := reg.LoadModuleSetting(ctx, def)
	if err != nil || dec != "super-secret-token" {
		t.Fatalf("decrypt sensitive setting: got %q err=%v", dec, err)
	}
	_ = domain.ErrNotFound
}
