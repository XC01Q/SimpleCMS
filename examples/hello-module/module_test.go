package hellomodule_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	hellomodule "github.com/simplecms/simplecms/examples/hello-module"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/i18n"
	"github.com/simplecms/simplecms/internal/module"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/security"
)

type coreStub struct {
	module.BaseModule
}

func (coreStub) ID() string      { return "core" }
func (coreStub) Version() string { return "1.0.0" }

func TestHelloModuleLifecycleAndDataPreservation(t *testing.T) {
	ctx := context.Background()

	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("core migrate: %v", err)
	}

	bus := eventbus.New()
	defer bus.Close()

	vault, err := security.NewVault("hello-module-test-secret-0123456789")
	if err != nil {
		t.Fatalf("vault: %v", err)
	}

	settingsRepo := sqlite.NewSettingsRepo(db)
	reg := module.NewRegistry(module.RegistryOptions{
		Settings: settingsRepo,
		Migrator: db,
		Vault:    vault,
		Bus:      bus,
	})

	hello := hellomodule.New(hellomodule.Deps{
		DB:       db.SQL(),
		Settings: settingsRepo,
	})
	if err := reg.Register(coreStub{}); err != nil {
		t.Fatalf("register core: %v", err)
	}
	if err := reg.Register(hello); err != nil {
		t.Fatalf("register hello: %v", err)
	}

	if err := reg.Configure(ctx, module.ConfigureOptions{ExplicitModules: "core,hello"}); err != nil {
		t.Fatalf("configure: %v", err)
	}
	if err := reg.RunMigrations(ctx); err != nil {
		t.Fatalf("run migrations: %v", err)
	}
	if err := i18n.RegisterFS(hello.Locales()); err != nil {
		t.Fatalf("register locales: %v", err)
	}
	if got := i18n.T("en", "mod.hello.nav"); got != "Hello" {
		t.Fatalf("expected localized label Hello, got %q", got)
	}
	if err := hello.Health(); err != nil {
		t.Fatalf("health check failed: %v", err)
	}

	mux := http.NewServeMux()
	if err := reg.MountRoutes(mux, "/_sysadmin", http.NotFound); err != nil {
		t.Fatalf("mount routes: %v", err)
	}

	// Enabled -> public route returns 200 JSON and seeded DB row count.
	req := httptest.NewRequest(http.MethodGet, "/hello", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /hello when enabled expected 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	var body struct {
		Module     string `json:"module"`
		Greeting   string `json:"greeting"`
		NotesCount int    `json:"notes_count"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode /hello JSON: %v", err)
	}
	if body.Module != "hello" || body.NotesCount != 1 {
		t.Fatalf("unexpected /hello payload: %+v", body)
	}

	// Disable -> routes return uniform 404, DB data stays preserved.
	if _, err := reg.Disable(ctx, "hello", false); err != nil {
		t.Fatalf("disable hello: %v", err)
	}
	reqDis := httptest.NewRequest(http.MethodGet, "/hello", nil)
	recDis := httptest.NewRecorder()
	mux.ServeHTTP(recDis, reqDis)
	if recDis.Code != http.StatusNotFound {
		t.Fatalf("GET /hello when disabled expected 404, got %d", recDis.Code)
	}

	// Verify table and row remain intact in SQLite while disabled, then survive rollback test on clean DB or re-enable.
	var persisted int
	if err := db.SQL().QueryRowContext(ctx, `SELECT COUNT(*) FROM mod_hello_notes`).Scan(&persisted); err != nil || persisted != 1 {
		t.Fatalf("expected mod_hello_notes data preserved while disabled, count=%d err=%v", persisted, err)
	}

	// Re-enable -> 200 restored immediately.
	if _, err := reg.Enable(ctx, "hello"); err != nil {
		t.Fatalf("re-enable hello: %v", err)
	}
	reqRe := httptest.NewRequest(http.MethodGet, "/hello", nil)
	recRe := httptest.NewRecorder()
	mux.ServeHTTP(recRe, reqRe)
	if recRe.Code != http.StatusOK {
		t.Fatalf("GET /hello after re-enable expected 200, got %d", recRe.Code)
	}
}
