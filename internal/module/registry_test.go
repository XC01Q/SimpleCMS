package module_test

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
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

func (s stubModule) ID() string                 { return s.id }
func (s stubModule) Version() string            { return s.version }
func (s stubModule) Deps() []string             { return s.deps }
func (s stubModule) Migrations() fs.FS          { return s.migrations }
func (s stubModule) Assets() fs.FS              { return s.assets }
func (s stubModule) NavItems() []module.NavItem { return s.navs }
func (s stubModule) Jobs() []module.Job         { return s.jobs }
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

func TestRegistryConcurrentEnableDisable(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = db.Close() }()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate core: %v", err)
	}

	bus := eventbus.New()
	defer bus.Close()

	reg := module.NewRegistry(module.RegistryOptions{
		Settings: sqlite.NewSettingsRepo(db),
		Migrator: db,
		Bus:      bus,
	})
	_ = reg.Register(stubModule{id: "core", version: "1.0.0"})
	_ = reg.Register(stubModule{
		id:      "base",
		version: "1.0.0",
		deps:    []string{"core"},
		jobs: []module.Job{{
			Name: "base-worker",
			Run: func(jctx context.Context) error {
				<-jctx.Done()
				return jctx.Err()
			},
		}},
	})
	_ = reg.Register(stubModule{
		id:      "ext",
		version: "1.0.0",
		deps:    []string{"base"},
	})

	if err := reg.Configure(ctx, module.ConfigureOptions{ExplicitModules: "all"}); err != nil {
		t.Fatalf("configure: %v", err)
	}
	if err := reg.StartJobs(ctx); err != nil {
		t.Fatalf("start jobs: %v", err)
	}
	defer reg.StopJobs()

	errCh := make(chan error, 64)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 15; i++ {
				if (worker+i)%2 == 0 {
					if _, err := reg.Enable(ctx, "ext"); err != nil {
						errCh <- err
						return
					}
				} else {
					if _, err := reg.Disable(ctx, "base", true); err != nil {
						errCh <- err
						return
					}
				}
				if !reg.IsEnabled("core") {
					errCh <- errors.New("core module became disabled")
					return
				}
			}
		}(g)
	}
	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Fatalf("concurrent lifecycle error: %v", err)
	}
	if !reg.IsEnabled("core") {
		t.Fatal("expected core to remain enabled")
	}
	if reg.IsEnabled("ext") && !reg.IsEnabled("base") {
		t.Fatal("invariant violated: ext enabled while hard dependency base is disabled")
	}
	// Persisted settings must match in-memory registry state.
	settingsRepo := sqlite.NewSettingsRepo(db)
	allSettings, err := settingsRepo.GetAll(ctx)
	if err != nil {
		t.Fatalf("read persisted settings: %v", err)
	}
	for _, id := range []string{"core", "base", "ext"} {
		want := "false"
		if reg.IsEnabled(id) {
			want = "true"
		}
		if got := allSettings["module_enabled_"+id]; got != want {
			t.Fatalf("persisted module_enabled_%s=%q does not match runtime state %q", id, got, want)
		}
	}
}

type failingSettingsRepo struct {
	domain.SettingsRepository
	failSetMany atomic.Bool
}

func (f *failingSettingsRepo) SetMany(ctx context.Context, kv map[string]string) error {
	if f.failSetMany.Load() {
		return errors.New("injected settings SetMany failure")
	}
	return f.SettingsRepository.SetMany(ctx, kv)
}

func TestRegistrySyncModuleStates(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = db.Close() }()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate core: %v", err)
	}

	bus := eventbus.New()
	defer bus.Close()

	settingsRepo := &failingSettingsRepo{SettingsRepository: sqlite.NewSettingsRepo(db)}
	var baseRunning atomic.Int32
	baseStarted := make(chan struct{}, 4)
	baseStopped := make(chan struct{}, 4)

	reg := module.NewRegistry(module.RegistryOptions{
		Settings: settingsRepo,
		Migrator: db,
		Bus:      bus,
	})
	_ = reg.Register(stubModule{id: "core", version: "1.0.0"})
	_ = reg.Register(stubModule{id: "datalogs", version: "1.0.0", deps: []string{"core"}})
	_ = reg.Register(stubModule{id: "seo", version: "1.0.0", deps: []string{"core"}})
	_ = reg.Register(stubModule{
		id:      "base",
		version: "1.0.0",
		deps:    []string{"core"},
		jobs: []module.Job{{
			Name: "base-worker",
			Run: func(jctx context.Context) error {
				baseRunning.Store(1)
				baseStarted <- struct{}{}
				<-jctx.Done()
				baseRunning.Store(0)
				baseStopped <- struct{}{}
				return jctx.Err()
			},
		}},
	})
	_ = reg.Register(stubModule{
		id:      "ext",
		version: "1.0.0",
		deps:    []string{"base"},
	})

	if err := reg.Configure(ctx, module.ConfigureOptions{ExplicitModules: "core"}); err != nil {
		t.Fatalf("configure: %v", err)
	}
	if err := reg.StartJobs(ctx); err != nil {
		t.Fatalf("start jobs: %v", err)
	}
	defer reg.StopJobs()

	assertPersistedParity := func() {
		t.Helper()
		allSettings, err := settingsRepo.GetAll(ctx)
		if err != nil {
			t.Fatalf("read persisted settings: %v", err)
		}
		for _, id := range []string{"core", "datalogs", "seo", "base", "ext"} {
			want := "false"
			if reg.IsEnabled(id) {
				want = "true"
			}
			if got := allSettings["module_enabled_"+id]; got != want {
				t.Fatalf("persisted module_enabled_%s=%q does not match runtime state %q", id, got, want)
			}
		}
	}

	// Enabling ext must auto-enable its hard dependency base and start base's job.
	if err := reg.SyncModuleStates(ctx, map[string]bool{"ext": true}); err != nil {
		t.Fatalf("sync enable ext: %v", err)
	}
	if !reg.IsEnabled("ext") || !reg.IsEnabled("base") || !reg.IsEnabled("core") {
		t.Fatalf("expected core, base, ext enabled; got %v", reg.EnabledIDs())
	}
	select {
	case <-baseStarted:
	case <-time.After(time.Second):
		t.Fatal("expected base job to start when ext auto-enabled base")
	}
	assertPersistedParity()

	// Disabling base must cascade-disable ext and stop base's job.
	if err := reg.SyncModuleStates(ctx, map[string]bool{"base": false, "core": false}); err != nil {
		t.Fatalf("sync disable base: %v", err)
	}
	if reg.IsEnabled("base") || reg.IsEnabled("ext") {
		t.Fatalf("expected base and ext disabled after cascade; got %v", reg.EnabledIDs())
	}
	if !reg.IsEnabled("core") {
		t.Fatal("expected core to remain protected and enabled")
	}
	select {
	case <-baseStopped:
	case <-time.After(time.Second):
		t.Fatal("expected base job to stop on disable")
	}
	if baseRunning.Load() != 0 {
		t.Fatal("expected baseRunning=0 after disable")
	}
	assertPersistedParity()

	// Persist failure must leave in-memory state untouched for both ApplyPreset and SyncModuleStates.
	settingsRepo.failSetMany.Store(true)
	prevPreset := reg.ActivePreset()
	if err := reg.SyncModuleStates(ctx, map[string]bool{"ext": true}); err == nil {
		t.Fatal("expected error when SetMany fails during SyncModuleStates")
	}
	if reg.IsEnabled("base") || reg.IsEnabled("ext") {
		t.Fatalf("expected in-memory state untouched after SyncModuleStates failure; got %v", reg.EnabledIDs())
	}
	if err := reg.ApplyPreset(ctx, "minimal"); err == nil {
		t.Fatal("expected error when SetMany fails during ApplyPreset")
	}
	if reg.ActivePreset() != prevPreset || reg.IsEnabled("datalogs") || reg.IsEnabled("seo") {
		t.Fatalf("expected in-memory state and preset untouched after ApplyPreset failure; preset=%q enabled=%v", reg.ActivePreset(), reg.EnabledIDs())
	}
}

func TestRegistryConcurrentLifecycleStress(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = db.Close() }()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate core: %v", err)
	}

	bus := eventbus.New()
	defer bus.Close()

	reg := module.NewRegistry(module.RegistryOptions{
		Settings: sqlite.NewSettingsRepo(db),
		Migrator: db,
		Bus:      bus,
	})
	_ = reg.Register(stubModule{id: "core", version: "1.0.0"})
	_ = reg.Register(stubModule{id: "datalogs", version: "1.0.0", deps: []string{"core"}})
	_ = reg.Register(stubModule{id: "seo", version: "1.0.0", deps: []string{"core"}})
	_ = reg.Register(stubModule{
		id:      "base",
		version: "1.0.0",
		deps:    []string{"core"},
		jobs: []module.Job{{
			Name: "base-worker",
			Run: func(jctx context.Context) error {
				<-jctx.Done()
				return jctx.Err()
			},
		}},
	})
	_ = reg.Register(stubModule{
		id:      "ext",
		version: "1.0.0",
		deps:    []string{"base"},
	})

	if err := reg.Configure(ctx, module.ConfigureOptions{ExplicitModules: "all"}); err != nil {
		t.Fatalf("configure: %v", err)
	}
	if err := reg.StartJobs(ctx); err != nil {
		t.Fatalf("start jobs: %v", err)
	}
	defer reg.StopJobs()

	stopReaders := make(chan struct{})
	errCh := make(chan error, 64)
	var readerWG sync.WaitGroup
	for r := 0; r < 4; r++ {
		readerWG.Add(1)
		go func() {
			defer readerWG.Done()
			for {
				select {
				case <-stopReaders:
					return
				default:
					enabled := make(map[string]bool, 5)
					for _, id := range reg.EnabledIDs() {
						enabled[id] = true
					}
					if !enabled["core"] {
						errCh <- errors.New("reader observed core disabled")
						return
					}
					if enabled["ext"] && !enabled["base"] {
						errCh <- errors.New("reader observed ext enabled while base disabled")
						return
					}
					_ = reg.IsEnabled("core")
				}
			}
		}()
	}

	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 15; i++ {
				var err error
				switch (worker + i) % 5 {
				case 0:
					_, err = reg.Enable(ctx, "ext")
				case 1:
					_, err = reg.Disable(ctx, "base", true)
				case 2:
					err = reg.ApplyPreset(ctx, "minimal")
				case 3:
					if (worker+i)%2 == 0 {
						err = reg.SyncModuleStates(ctx, map[string]bool{"ext": true})
					} else {
						err = reg.SyncModuleStates(ctx, map[string]bool{"base": false})
					}
				case 4:
					reg.StopJobs()
				}
				if err != nil {
					errCh <- err
					return
				}
				if !reg.IsEnabled("core") {
					errCh <- errors.New("core module became disabled")
					return
				}
			}
		}(g)
	}
	wg.Wait()
	close(stopReaders)
	readerWG.Wait()
	close(errCh)

	for err := range errCh {
		t.Fatalf("concurrent lifecycle stress error: %v", err)
	}
	if !reg.IsEnabled("core") {
		t.Fatal("expected core to remain enabled")
	}
	if reg.IsEnabled("ext") && !reg.IsEnabled("base") {
		t.Fatal("invariant violated: ext enabled while hard dependency base is disabled")
	}
	settingsRepo := sqlite.NewSettingsRepo(db)
	allSettings, err := settingsRepo.GetAll(ctx)
	if err != nil {
		t.Fatalf("read persisted settings: %v", err)
	}
	for _, id := range []string{"core", "datalogs", "seo", "base", "ext"} {
		want := "false"
		if reg.IsEnabled(id) {
			want = "true"
		}
		if got := allSettings["module_enabled_"+id]; got != want {
			t.Fatalf("persisted module_enabled_%s=%q does not match runtime state %q", id, got, want)
		}
	}
}

type failingMigrator struct {
	domain.ModuleMigrator
	failID string
	mu     sync.Mutex
	calls  []string
}

func (f *failingMigrator) MigrateModule(ctx context.Context, moduleID string, fsys fs.FS) error {
	f.mu.Lock()
	f.calls = append(f.calls, moduleID)
	f.mu.Unlock()
	if moduleID == f.failID {
		return errors.New("injected migration failure for " + moduleID)
	}
	return f.ModuleMigrator.MigrateModule(ctx, moduleID, fsys)
}

func TestRegistryApplyPresetExpandsTransitiveHardDeps(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = db.Close() }()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate core: %v", err)
	}

	bus := eventbus.New()
	defer bus.Close()

	presetCh, unsubPreset := bus.Subscribe(eventbus.EventPresetApplied, 8)
	defer unsubPreset()

	settingsRepo := sqlite.NewSettingsRepo(db)
	reg := module.NewRegistry(module.RegistryOptions{
		Settings: settingsRepo,
		Migrator: db,
		Bus:      bus,
	})
	_ = reg.Register(stubModule{id: "core", version: "1.0.0"})
	_ = reg.Register(stubModule{id: "datalogs", version: "1.0.0", deps: []string{"core"}})
	// dep_root and dep_mid are intentionally NOT listed in the "minimal" preset,
	// yet seo depends transitively on seo -> dep_mid -> dep_root -> core.
	_ = reg.Register(stubModule{id: "dep_root", version: "1.0.0", deps: []string{"core"}})
	_ = reg.Register(stubModule{id: "dep_mid", version: "1.0.0", deps: []string{"dep_root"}})
	_ = reg.Register(stubModule{id: "seo", version: "1.0.0", deps: []string{"core", "dep_mid"}})
	_ = reg.Register(stubModule{id: "analytics", version: "1.0.0", deps: []string{"core"}})

	if err := reg.Configure(ctx, module.ConfigureOptions{ExplicitModules: "core"}); err != nil {
		t.Fatalf("configure: %v", err)
	}

	if err := reg.ApplyPreset(ctx, "minimal"); err != nil {
		t.Fatalf("ApplyPreset(minimal): %v", err)
	}

	for _, id := range []string{"core", "datalogs", "seo", "dep_mid", "dep_root"} {
		if !reg.IsEnabled(id) {
			t.Fatalf("expected %s to be enabled via transitive preset expansion; got %v", id, reg.EnabledIDs())
		}
	}
	if reg.IsEnabled("analytics") {
		t.Fatalf("expected unrelated module analytics to remain disabled; got %v", reg.EnabledIDs())
	}
	if reg.ActivePreset() != "minimal" {
		t.Fatalf("expected active preset minimal, got %q", reg.ActivePreset())
	}

	allSettings, err := settingsRepo.GetAll(ctx)
	if err != nil {
		t.Fatalf("read persisted settings: %v", err)
	}
	if allSettings["active_preset"] != "minimal" {
		t.Fatalf("expected persisted active_preset=minimal, got %q", allSettings["active_preset"])
	}
	for _, id := range []string{"core", "datalogs", "seo", "dep_mid", "dep_root"} {
		if allSettings["module_enabled_"+id] != "true" {
			t.Fatalf("expected persisted module_enabled_%s=true, got %q", id, allSettings["module_enabled_"+id])
		}
	}
	if allSettings["module_enabled_analytics"] != "false" {
		t.Fatalf("expected persisted module_enabled_analytics=false, got %q", allSettings["module_enabled_analytics"])
	}

	select {
	case <-presetCh:
	case <-time.After(time.Second):
		t.Fatal("expected EventPresetApplied event")
	}

	// SyncModuleStates with no effective change against the resolved preset keeps active_preset="minimal".
	if err := reg.SyncModuleStates(ctx, map[string]bool{"datalogs": true}); err != nil {
		t.Fatalf("SyncModuleStates no-op: %v", err)
	}
	if reg.ActivePreset() != "minimal" {
		t.Fatalf("expected active preset to remain minimal on matching sync, got %q", reg.ActivePreset())
	}
	allSettings, err = settingsRepo.GetAll(ctx)
	if err != nil {
		t.Fatalf("read persisted settings: %v", err)
	}
	if allSettings["active_preset"] != "minimal" {
		t.Fatalf("expected persisted active_preset=minimal on matching sync, got %q", allSettings["active_preset"])
	}
}

func TestRegistrySyncModuleStatesConflictAndCustomPreset(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = db.Close() }()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate core: %v", err)
	}

	bus := eventbus.New()
	defer bus.Close()

	settingsRepo := sqlite.NewSettingsRepo(db)
	baseStarted := make(chan struct{}, 4)
	baseStopped := make(chan struct{}, 4)

	reg := module.NewRegistry(module.RegistryOptions{
		Settings: settingsRepo,
		Migrator: db,
		Bus:      bus,
	})
	_ = reg.Register(stubModule{id: "core", version: "1.0.0"})
	_ = reg.Register(stubModule{id: "datalogs", version: "1.0.0", deps: []string{"core"}})
	_ = reg.Register(stubModule{id: "seo", version: "1.0.0", deps: []string{"core"}})
	_ = reg.Register(stubModule{
		id:      "base",
		version: "1.0.0",
		deps:    []string{"core"},
		jobs: []module.Job{{
			Name: "base-worker",
			Run: func(jctx context.Context) error {
				baseStarted <- struct{}{}
				<-jctx.Done()
				baseStopped <- struct{}{}
				return jctx.Err()
			},
		}},
	})
	_ = reg.Register(stubModule{id: "ext", version: "1.0.0", deps: []string{"base"}})

	if err := reg.Configure(ctx, module.ConfigureOptions{Preset: "minimal"}); err != nil {
		t.Fatalf("configure: %v", err)
	}
	if err := reg.StartJobs(ctx); err != nil {
		t.Fatalf("start jobs: %v", err)
	}
	defer reg.StopJobs()

	if reg.ActivePreset() != "minimal" {
		t.Fatalf("expected active preset minimal, got %q", reg.ActivePreset())
	}

	// Conflicting {base: false, ext: true} when both are currently disabled:
	// ext's explicit enable wins and transitively auto-enables base, preserving the invariant.
	// Because the enabled set now diverges from "minimal", active_preset must transition to "custom".
	if err := reg.SyncModuleStates(ctx, map[string]bool{"base": false, "ext": true}); err != nil {
		t.Fatalf("SyncModuleStates conflicting enable: %v", err)
	}
	if !reg.IsEnabled("base") || !reg.IsEnabled("ext") || !reg.IsEnabled("core") {
		t.Fatalf("expected core, base, and ext enabled; got %v", reg.EnabledIDs())
	}
	select {
	case <-baseStarted:
	case <-time.After(time.Second):
		t.Fatal("expected base worker to start after conflicting {base:false, ext:true}")
	}
	if reg.ActivePreset() != "custom" {
		t.Fatalf("expected active preset to transition to custom, got %q", reg.ActivePreset())
	}
	allSettings, err := settingsRepo.GetAll(ctx)
	if err != nil {
		t.Fatalf("read persisted settings: %v", err)
	}
	if allSettings["active_preset"] != "custom" {
		t.Fatalf("expected persisted active_preset=custom, got %q", allSettings["active_preset"])
	}
	if allSettings["module_enabled_base"] != "true" || allSettings["module_enabled_ext"] != "true" {
		t.Fatalf("expected persisted base=true and ext=true, got base=%q ext=%q", allSettings["module_enabled_base"], allSettings["module_enabled_ext"])
	}

	// Calling conflicting {base: false, ext: true} again while both are enabled must keep both enabled
	// and must not stop base's running worker.
	if err := reg.SyncModuleStates(ctx, map[string]bool{"base": false, "ext": true}); err != nil {
		t.Fatalf("SyncModuleStates conflicting steady-state: %v", err)
	}
	if !reg.IsEnabled("base") || !reg.IsEnabled("ext") {
		t.Fatalf("expected both base and ext to stay enabled; got %v", reg.EnabledIDs())
	}
	select {
	case <-baseStopped:
		t.Fatal("base worker must not stop when conflicting {base:false, ext:true} keeps both enabled")
	default:
	}
}

func TestRegistryPersistenceFailureNoEventsOrJobs(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = db.Close() }()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate core: %v", err)
	}

	bus := eventbus.New()
	defer bus.Close()

	enabledCh, unsubEnabled := bus.Subscribe(eventbus.EventModuleEnabled, 16)
	defer unsubEnabled()
	disabledCh, unsubDisabled := bus.Subscribe(eventbus.EventModuleDisabled, 16)
	defer unsubDisabled()
	presetCh, unsubPreset := bus.Subscribe(eventbus.EventPresetApplied, 16)
	defer unsubPreset()

	settingsRepo := &failingSettingsRepo{SettingsRepository: sqlite.NewSettingsRepo(db)}
	jobStarted := make(chan struct{}, 4)

	reg := module.NewRegistry(module.RegistryOptions{
		Settings: settingsRepo,
		Migrator: db,
		Bus:      bus,
	})
	_ = reg.Register(stubModule{id: "core", version: "1.0.0"})
	_ = reg.Register(stubModule{id: "datalogs", version: "1.0.0", deps: []string{"core"}})
	_ = reg.Register(stubModule{id: "seo", version: "1.0.0", deps: []string{"core"}})
	_ = reg.Register(stubModule{
		id:      "worker",
		version: "1.0.0",
		deps:    []string{"core"},
		jobs: []module.Job{{
			Name: "w",
			Run: func(jctx context.Context) error {
				jobStarted <- struct{}{}
				<-jctx.Done()
				return jctx.Err()
			},
		}},
	})

	if err := reg.Configure(ctx, module.ConfigureOptions{ExplicitModules: "core"}); err != nil {
		t.Fatalf("configure: %v", err)
	}
	if err := reg.PersistStates(ctx); err != nil {
		t.Fatalf("persist baseline: %v", err)
	}
	if err := reg.StartJobs(ctx); err != nil {
		t.Fatalf("start jobs: %v", err)
	}
	defer reg.StopJobs()

	settingsRepo.failSetMany.Store(true)

	if err := reg.ApplyPreset(ctx, "minimal"); err == nil {
		t.Fatal("expected ApplyPreset error on SetMany failure")
	}
	if err := reg.SyncModuleStates(ctx, map[string]bool{"worker": true}); err == nil {
		t.Fatal("expected SyncModuleStates error on SetMany failure")
	}

	if reg.ActivePreset() != "custom" || reg.IsEnabled("datalogs") || reg.IsEnabled("seo") || reg.IsEnabled("worker") {
		t.Fatalf("in-memory state mutated on persistence failure: preset=%q enabled=%v", reg.ActivePreset(), reg.EnabledIDs())
	}

	settingsRepo.failSetMany.Store(false)
	allSettings, err := settingsRepo.GetAll(ctx)
	if err != nil {
		t.Fatalf("read persisted settings: %v", err)
	}
	if allSettings["active_preset"] != "custom" ||
		allSettings["module_enabled_datalogs"] != "false" ||
		allSettings["module_enabled_seo"] != "false" ||
		allSettings["module_enabled_worker"] != "false" {
		t.Fatalf("persisted state mutated unexpectedly: %v", allSettings)
	}

	select {
	case <-jobStarted:
		t.Fatal("worker job must not start when persistence fails")
	default:
	}
	select {
	case ev := <-enabledCh:
		t.Fatalf("unexpected EventModuleEnabled: %+v", ev)
	case ev := <-disabledCh:
		t.Fatalf("unexpected EventModuleDisabled: %+v", ev)
	case ev := <-presetCh:
		t.Fatalf("unexpected EventPresetApplied: %+v", ev)
	default:
	}
}

func TestRegistryMidWayMigrationFailureLeavesStateUntouched(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = db.Close() }()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate core: %v", err)
	}

	bus := eventbus.New()
	defer bus.Close()

	enabledCh, unsubEnabled := bus.Subscribe(eventbus.EventModuleEnabled, 16)
	defer unsubEnabled()
	disabledCh, unsubDisabled := bus.Subscribe(eventbus.EventModuleDisabled, 16)
	defer unsubDisabled()
	presetCh, unsubPreset := bus.Subscribe(eventbus.EventPresetApplied, 16)
	defer unsubPreset()

	migrator := &failingMigrator{ModuleMigrator: db, failID: "seo"}
	settingsRepo := sqlite.NewSettingsRepo(db)
	datalogsStarted := make(chan struct{}, 4)

	reg := module.NewRegistry(module.RegistryOptions{
		Settings: settingsRepo,
		Migrator: migrator,
		Bus:      bus,
	})
	_ = reg.Register(stubModule{id: "core", version: "1.0.0"})
	_ = reg.Register(stubModule{
		id:      "datalogs",
		version: "1.0.0",
		deps:    []string{"core"},
		migrations: fstest.MapFS{
			"0001_datalogs_stub.sql": {Data: []byte(`CREATE TABLE IF NOT EXISTS mod_datalogs_stub (id INTEGER PRIMARY KEY);`)},
		},
		jobs: []module.Job{{
			Name: "datalogs-worker",
			Run: func(jctx context.Context) error {
				datalogsStarted <- struct{}{}
				<-jctx.Done()
				return jctx.Err()
			},
		}},
	})
	_ = reg.Register(stubModule{
		id:      "seo",
		version: "1.0.0",
		deps:    []string{"core", "datalogs"},
		migrations: fstest.MapFS{
			"0001_seo_stub.sql": {Data: []byte(`CREATE TABLE IF NOT EXISTS mod_seo_stub (id INTEGER PRIMARY KEY);`)},
		},
	})

	if err := reg.Configure(ctx, module.ConfigureOptions{ExplicitModules: "core"}); err != nil {
		t.Fatalf("configure: %v", err)
	}
	if err := reg.PersistStates(ctx); err != nil {
		t.Fatalf("persist baseline: %v", err)
	}
	if err := reg.StartJobs(ctx); err != nil {
		t.Fatalf("start jobs: %v", err)
	}
	defer reg.StopJobs()

	assertUntouched := func(op string) {
		t.Helper()
		if reg.ActivePreset() != "custom" || reg.IsEnabled("datalogs") || reg.IsEnabled("seo") {
			t.Fatalf("%s: in-memory state mutated on migration failure: preset=%q enabled=%v", op, reg.ActivePreset(), reg.EnabledIDs())
		}
		allSettings, gErr := settingsRepo.GetAll(ctx)
		if gErr != nil {
			t.Fatalf("%s: read persisted settings: %v", op, gErr)
		}
		if allSettings["active_preset"] != "custom" ||
			allSettings["module_enabled_datalogs"] != "false" ||
			allSettings["module_enabled_seo"] != "false" {
			t.Fatalf("%s: persisted settings mutated on migration failure: %v", op, allSettings)
		}
		select {
		case <-datalogsStarted:
			t.Fatalf("%s: datalogs job must not start on mid-way migration failure", op)
		default:
		}
		select {
		case ev := <-enabledCh:
			t.Fatalf("%s: unexpected EventModuleEnabled: %+v", op, ev)
		case ev := <-disabledCh:
			t.Fatalf("%s: unexpected EventModuleDisabled: %+v", op, ev)
		case ev := <-presetCh:
			t.Fatalf("%s: unexpected EventPresetApplied: %+v", op, ev)
		default:
		}
	}

	// Mid-way failure in SyncModuleStates: datalogs migrates first (non-destructive DDL), seo fails.
	if err := reg.SyncModuleStates(ctx, map[string]bool{"seo": true}); err == nil {
		t.Fatal("expected SyncModuleStates error on mid-way migration failure")
	}
	assertUntouched("SyncModuleStates")

	// Confirm earlier module DDL remains non-destructively in SQLite.
	var tblCount int
	if err := db.SQL().QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='mod_datalogs_stub'`).Scan(&tblCount); err != nil || tblCount != 1 {
		t.Fatalf("expected non-destructive mod_datalogs_stub table to persist, count=%d err=%v", tblCount, err)
	}

	// Mid-way failure in ApplyPreset("minimal"): datalogs migrates, seo fails.
	if err := reg.ApplyPreset(ctx, "minimal"); err == nil {
		t.Fatal("expected ApplyPreset error on mid-way migration failure")
	}
	assertUntouched("ApplyPreset")
}

func TestRegistryStartStopJobsIdempotentAndNoLeaks(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = db.Close() }()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate core: %v", err)
	}

	bus := eventbus.New()
	defer bus.Close()

	var (
		activeJobs atomic.Int32
		totalStart atomic.Int32
		totalExit  atomic.Int32
	)
	startedCh := make(chan struct{}, 256)
	exitedCh := make(chan struct{}, 256)

	reg := module.NewRegistry(module.RegistryOptions{
		Settings: sqlite.NewSettingsRepo(db),
		Migrator: db,
		Bus:      bus,
	})
	_ = reg.Register(stubModule{id: "core", version: "1.0.0"})
	_ = reg.Register(stubModule{id: "datalogs", version: "1.0.0", deps: []string{"core"}})
	_ = reg.Register(stubModule{id: "seo", version: "1.0.0", deps: []string{"core"}})
	_ = reg.Register(stubModule{
		id:      "base",
		version: "1.0.0",
		deps:    []string{"core"},
		jobs: []module.Job{{
			Name: "tracked-worker",
			Run: func(jctx context.Context) error {
				activeJobs.Add(1)
				totalStart.Add(1)
				startedCh <- struct{}{}
				<-jctx.Done()
				activeJobs.Add(-1)
				totalExit.Add(1)
				exitedCh <- struct{}{}
				return jctx.Err()
			},
		}},
	})
	_ = reg.Register(stubModule{id: "ext", version: "1.0.0", deps: []string{"base"}})

	if err := reg.Configure(ctx, module.ConfigureOptions{ExplicitModules: "all"}); err != nil {
		t.Fatalf("configure: %v", err)
	}

	// Repeated StartJobs calls must be idempotent and spawn only one worker instance.
	for i := 0; i < 3; i++ {
		if err := reg.StartJobs(ctx); err != nil {
			t.Fatalf("StartJobs #%d: %v", i+1, err)
		}
	}
	select {
	case <-startedCh:
	case <-time.After(time.Second):
		t.Fatal("expected tracked worker to start once")
	}
	if totalStart.Load() != 1 || activeJobs.Load() != 1 {
		t.Fatalf("expected exactly 1 running worker after repeated StartJobs, starts=%d active=%d", totalStart.Load(), activeJobs.Load())
	}

	// Repeated StopJobs calls must be idempotent and stop cleanly.
	for i := 0; i < 3; i++ {
		reg.StopJobs()
	}
	select {
	case <-exitedCh:
	case <-time.After(time.Second):
		t.Fatal("expected tracked worker to exit on StopJobs")
	}
	if totalExit.Load() != 1 || activeJobs.Load() != 0 {
		t.Fatalf("expected 0 active workers after repeated StopJobs, exits=%d active=%d", totalExit.Load(), activeJobs.Load())
	}

	// Restarting after StopJobs works cleanly.
	if err := reg.StartJobs(ctx); err != nil {
		t.Fatalf("StartJobs restart: %v", err)
	}
	select {
	case <-startedCh:
	case <-time.After(time.Second):
		t.Fatal("expected tracked worker to restart after StopJobs")
	}
	if totalStart.Load() != 2 || activeJobs.Load() != 1 {
		t.Fatalf("expected 2 total starts and 1 active worker, starts=%d active=%d", totalStart.Load(), activeJobs.Load())
	}

	// Concurrent StartJobs / StopJobs / ApplyPreset / SyncModuleStates behind a barrier.
	barrier := make(chan struct{})
	errCh := make(chan error, 64)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			<-barrier
			for i := 0; i < 12; i++ {
				var opErr error
				switch (worker + i) % 4 {
				case 0:
					opErr = reg.StartJobs(ctx)
				case 1:
					reg.StopJobs()
				case 2:
					opErr = reg.ApplyPreset(ctx, "minimal")
				case 3:
					opErr = reg.SyncModuleStates(ctx, map[string]bool{"ext": (worker+i)%2 == 0, "base": (worker+i)%2 == 0})
				}
				if opErr != nil {
					errCh <- opErr
					return
				}
			}
		}(g)
	}
	close(barrier)
	wg.Wait()
	close(errCh)

	for opErr := range errCh {
		t.Fatalf("concurrent lifecycle error: %v", opErr)
	}

	// Final StopJobs must leave zero running worker goroutines.
	reg.StopJobs()
	if activeJobs.Load() != 0 {
		t.Fatalf("expected 0 active jobs after final StopJobs, got %d", activeJobs.Load())
	}
	if gotStarts, gotExits := totalStart.Load(), totalExit.Load(); gotStarts != gotExits {
		t.Fatalf("goroutine leak detected: starts=%d exits=%d", gotStarts, gotExits)
	}
	if !reg.IsEnabled("core") {
		t.Fatal("expected core to remain enabled")
	}
	if reg.IsEnabled("ext") && !reg.IsEnabled("base") {
		t.Fatal("invariant violated: ext enabled while base disabled")
	}
}

type blockingFailSettingsRepo struct {
	domain.SettingsRepository
	entered chan struct{}
	release chan struct{}
}

func (b *blockingFailSettingsRepo) SetMany(ctx context.Context, kv map[string]string) error {
	if b.entered != nil {
		select {
		case b.entered <- struct{}{}:
		default:
		}
	}
	if b.release != nil {
		<-b.release
	}
	return errors.New("injected blocking SetMany failure")
}

func TestRegistryEnableDisableNeverExposeUncommittedState(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = db.Close() }()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate core: %v", err)
	}

	bus := eventbus.New()
	defer bus.Close()

	enabledCh, unsubEnabled := bus.Subscribe(eventbus.EventModuleEnabled, 8)
	defer unsubEnabled()
	disabledCh, unsubDisabled := bus.Subscribe(eventbus.EventModuleDisabled, 8)
	defer unsubDisabled()

	baseSettings := sqlite.NewSettingsRepo(db)
	blocker := &blockingFailSettingsRepo{
		SettingsRepository: baseSettings,
		entered:            make(chan struct{}, 1),
		release:            make(chan struct{}),
	}

	started := make(chan struct{}, 4)
	stopped := make(chan struct{}, 4)

	reg := module.NewRegistry(module.RegistryOptions{
		Settings: blocker,
		Migrator: db,
		Bus:      bus,
	})
	_ = reg.Register(stubModule{id: "core", version: "1.0.0"})
	_ = reg.Register(stubModule{id: "datalogs", version: "1.0.0", deps: []string{"core"}})
	_ = reg.Register(stubModule{id: "seo", version: "1.0.0", deps: []string{"core"}})
	_ = reg.Register(stubModule{
		id:      "worker",
		version: "1.0.0",
		deps:    []string{"core"},
		jobs: []module.Job{{
			Name: "w",
			Run: func(jctx context.Context) error {
				started <- struct{}{}
				<-jctx.Done()
				stopped <- struct{}{}
				return jctx.Err()
			},
		}},
	})

	// Configure minimal: core, datalogs, seo enabled; worker disabled.
	if err := reg.Configure(ctx, module.ConfigureOptions{Preset: "minimal"}); err != nil {
		t.Fatalf("configure: %v", err)
	}
	if err := reg.StartJobs(ctx); err != nil {
		t.Fatalf("start jobs: %v", err)
	}
	defer reg.StopJobs()

	// 1. Failing Enable("worker"): while SetMany is blocked in-flight, concurrent IsEnabled("worker")
	// and ActivePreset() must NEVER observe uncommitted state.
	errDone := make(chan error, 1)
	go func() {
		_, eErr := reg.Enable(ctx, "worker")
		errDone <- eErr
	}()
	select {
	case <-blocker.entered:
	case <-time.After(time.Second):
		t.Fatal("Enable did not reach SetMany")
	}
	if reg.IsEnabled("worker") {
		t.Fatal("Enable exposed uncommitted worker=true while SetMany was in-flight")
	}
	if reg.ActivePreset() != "minimal" {
		t.Fatalf("Enable exposed uncommitted preset=%q while SetMany was in-flight", reg.ActivePreset())
	}
	close(blocker.release)
	if eErr := <-errDone; eErr == nil {
		t.Fatal("expected Enable error on SetMany failure")
	}
	if reg.IsEnabled("worker") || reg.ActivePreset() != "minimal" {
		t.Fatalf("Enable mutated state on failure: worker=%v preset=%q", reg.IsEnabled("worker"), reg.ActivePreset())
	}
	select {
	case <-started:
		t.Fatal("Enable must not start worker job when SetMany fails")
	case ev := <-enabledCh:
		t.Fatalf("Enable must not emit EventModuleEnabled when SetMany fails: %+v", ev)
	default:
	}

	// 2. Failing Disable("datalogs", false): while SetMany is blocked in-flight, concurrent
	// IsEnabled("datalogs") and ActivePreset() must stay true / "minimal".
	blocker.release = make(chan struct{})
	go func() {
		_, dErr := reg.Disable(ctx, "datalogs", false)
		errDone <- dErr
	}()
	select {
	case <-blocker.entered:
	case <-time.After(time.Second):
		t.Fatal("Disable did not reach SetMany")
	}
	if !reg.IsEnabled("datalogs") {
		t.Fatal("Disable exposed uncommitted datalogs=false while SetMany was in-flight")
	}
	if reg.ActivePreset() != "minimal" {
		t.Fatalf("Disable exposed uncommitted preset=%q while SetMany was in-flight", reg.ActivePreset())
	}
	close(blocker.release)
	if dErr := <-errDone; dErr == nil {
		t.Fatal("expected Disable error on SetMany failure")
	}
	if !reg.IsEnabled("datalogs") || reg.ActivePreset() != "minimal" {
		t.Fatalf("Disable mutated state on failure: datalogs=%v preset=%q", reg.IsEnabled("datalogs"), reg.ActivePreset())
	}
	select {
	case <-stopped:
		t.Fatal("Disable must not stop jobs when SetMany fails")
	case ev := <-disabledCh:
		t.Fatalf("Disable must not emit EventModuleDisabled when SetMany fails: %+v", ev)
	default:
	}
}
