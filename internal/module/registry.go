package module

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
)

var (
	// ErrCyclicDependency indicates a circular module dependency graph.
	ErrCyclicDependency = errors.New("cyclic module dependency")
	// ErrMissingDependency indicates a required hard dependency is missing or disabled.
	ErrMissingDependency = errors.New("missing required module dependency")
	// ErrUnknownModule indicates a referenced module ID does not exist in the registry.
	ErrUnknownModule = errors.New("unknown module")
	// ErrCoreProtected indicates the core module cannot be disabled.
	ErrCoreProtected = errors.New("core module cannot be disabled")
	// ErrHasDependents indicates disabling a module would break enabled dependent modules without cascade=true.
	ErrHasDependents = errors.New("module has enabled dependents")
	// ErrInvalidPreset indicates an unknown preset name.
	ErrInvalidPreset = errors.New("invalid preset")
)

// DependentsError carries the list of currently enabled modules that depend on Target.
type DependentsError struct {
	Target     string
	Dependents []string
}

func (e *DependentsError) Error() string {
	return fmt.Sprintf("%s: module %q is required by active modules: %s", ErrHasDependents.Error(), e.Target, strings.Join(e.Dependents, ", "))
}

func (e *DependentsError) Unwrap() error {
	return ErrHasDependents
}

// RegistryOptions supplies infrastructure adapters needed by Registry.
type RegistryOptions struct {
	Settings domain.SettingsRepository
	Migrator domain.ModuleMigrator
	Vault    domain.SecretVault
	Bus      *eventbus.Bus
	Logger   *slog.Logger
}

// ConfigureOptions captures boot-time module selection and backwards-compatibility hints.
type ConfigureOptions struct {
	Preset              string
	ExplicitModules     string
	CloudflareMode      string
	TurnstileConfigured bool
}

type runningJob struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// Registry manages registered modules, dependency resolution, presets, routes, jobs, and runtime state.
type Registry struct {
	lifecycleMu sync.Mutex
	mu          sync.RWMutex
	modules     map[string]Module
	order       []string
	resolved    []Module
	enabled     map[string]bool
	active      string

	settings domain.SettingsRepository
	migrator domain.ModuleMigrator
	vault    domain.SecretVault
	bus      *eventbus.Bus
	logger   *slog.Logger

	jobsMu  sync.Mutex
	rootCtx context.Context
	jobs    map[string][]runningJob
}

// NewRegistry creates an initialized module Registry.
func NewRegistry(opts RegistryOptions) *Registry {
	l := opts.Logger
	if l == nil {
		l = slog.Default()
	}
	return &Registry{
		modules:  make(map[string]Module),
		enabled:  make(map[string]bool),
		active:   DefaultPreset,
		settings: opts.Settings,
		migrator: opts.Migrator,
		vault:    opts.Vault,
		bus:      opts.Bus,
		logger:   l,
		jobs:     make(map[string][]runningJob),
	}
}

// Register adds m to the registry. Duplicate or empty IDs return an error.
func (r *Registry) Register(m Module) error {
	if m == nil {
		return fmt.Errorf("cannot register nil module")
	}
	id := strings.TrimSpace(strings.ToLower(m.ID()))
	if id == "" {
		return fmt.Errorf("module ID must not be empty")
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.modules[id]; exists {
		return fmt.Errorf("module %q is already registered", id)
	}
	r.modules[id] = m
	r.order = append(r.order, id)
	r.resolved = nil
	return nil
}

// Resolve topologically sorts registered modules and detects missing dependencies and cycles.
func (r *Registry) Resolve() ([]Module, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.resolveLocked()
}

func (r *Registry) resolveLocked() ([]Module, error) {
	if r.resolved != nil {
		out := make([]Module, len(r.resolved))
		copy(out, r.resolved)
		return out, nil
	}

	inDegree := make(map[string]int, len(r.order))
	dependents := make(map[string][]string, len(r.order))
	orderIdx := make(map[string]int, len(r.order))

	for i, id := range r.order {
		orderIdx[id] = i
		inDegree[id] = 0
	}

	for _, id := range r.order {
		m := r.modules[id]
		seenDep := make(map[string]bool)
		for _, dep := range m.Deps() {
			dep = strings.TrimSpace(strings.ToLower(dep))
			if dep == "" || seenDep[dep] {
				continue
			}
			seenDep[dep] = true
			if dep == id {
				return nil, fmt.Errorf("%w: module %q cannot depend on itself", ErrCyclicDependency, id)
			}
			if _, ok := r.modules[dep]; !ok {
				return nil, fmt.Errorf("%w: module %q requires unregistered module %q", ErrMissingDependency, id, dep)
			}
			inDegree[id]++
			dependents[dep] = append(dependents[dep], id)
		}
	}

	queue := make([]string, 0, len(r.order))
	for _, id := range r.order {
		if inDegree[id] == 0 {
			queue = append(queue, id)
		}
	}

	sorted := make([]Module, 0, len(r.order))
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		sorted = append(sorted, r.modules[cur])

		for _, next := range dependents[cur] {
			inDegree[next]--
			if inDegree[next] == 0 {
				queue = append(queue, next)
			}
		}
		sort.Slice(queue, func(i, j int) bool {
			return orderIdx[queue[i]] < orderIdx[queue[j]]
		})
	}

	if len(sorted) != len(r.order) {
		var cycleIDs []string
		for _, id := range r.order {
			if inDegree[id] > 0 {
				cycleIDs = append(cycleIDs, id)
			}
		}
		return nil, fmt.Errorf("%w involving: %s", ErrCyclicDependency, strings.Join(cycleIDs, ", "))
	}

	r.resolved = sorted
	out := make([]Module, len(sorted))
	copy(out, sorted)
	return out, nil
}

// Configure resolves dependencies and initializes module enabled/disabled states from env vars, DB, or defaults.
func (r *Registry) Configure(ctx context.Context, cfg ConfigureOptions) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, err := r.resolveLocked(); err != nil {
		return err
	}

	var allSettings map[string]string
	if r.settings != nil {
		allSettings, _ = r.settings.GetAll(ctx)
	}
	if allSettings == nil {
		allSettings = map[string]string{}
	}

	// 1. Explicit SIMPLECMS_MODULES env var takes highest precedence.
	if rawMods := strings.TrimSpace(cfg.ExplicitModules); rawMods != "" {
		nextEnabled := make(map[string]bool, len(r.order))
		if strings.EqualFold(rawMods, "all") {
			for _, id := range r.order {
				nextEnabled[id] = true
			}
		} else {
			if _, hasCore := r.modules["core"]; hasCore {
				nextEnabled["core"] = true
			}
			for _, part := range strings.Split(rawMods, ",") {
				id := strings.TrimSpace(strings.ToLower(part))
				if id == "" {
					continue
				}
				if _, exists := r.modules[id]; !exists {
					return fmt.Errorf("%w: SIMPLECMS_MODULES specifies unregistered module %q", ErrUnknownModule, id)
				}
				nextEnabled[id] = true
			}
			for id, on := range nextEnabled {
				if !on {
					continue
				}
				for _, dep := range r.modules[id].Deps() {
					dep = strings.TrimSpace(strings.ToLower(dep))
					if dep != "" && !nextEnabled[dep] {
						return fmt.Errorf("%w: enabled module %q requires %q (also include it in SIMPLECMS_MODULES)", ErrMissingDependency, id, dep)
					}
				}
			}
		}
		r.enabled = nextEnabled
		r.active = "custom"
		return nil
	}

	// 2. Check if module states have already been persisted in DB.
	hasDBModules := false
	for k := range allSettings {
		if strings.HasPrefix(k, "module_enabled_") {
			hasDBModules = true
			break
		}
	}
	if hasDBModules {
		nextEnabled := make(map[string]bool, len(r.order))
		for _, id := range r.order {
			if id == "core" {
				nextEnabled[id] = true
				continue
			}
			if val, ok := allSettings["module_enabled_"+id]; ok {
				nextEnabled[id] = val == "true"
			}
		}
		for _, m := range r.resolved {
			if !nextEnabled[m.ID()] {
				continue
			}
			for _, dep := range m.Deps() {
				dep = strings.TrimSpace(strings.ToLower(dep))
				if dep != "" && !nextEnabled[dep] {
					nextEnabled[m.ID()] = false
					break
				}
			}
		}
		r.enabled = nextEnabled
		if p := strings.TrimSpace(allSettings["active_preset"]); IsValidPreset(p) {
			r.active = p
		}
		return nil
	}

	// 3. Explicit SIMPLECMS_PRESET env var or DB preset.
	presetName := strings.TrimSpace(cfg.Preset)
	if presetName == "" {
		presetName = strings.TrimSpace(allSettings["active_preset"])
	}
	if presetName != "" {
		return r.applyPresetLocked(ctx, presetName, allSettings["is_installed"] == "true")
	}

	// 4. Legacy / fresh defaults:
	// - If Cloudflare or Turnstile env is configured on a fresh install, include cloudflare cleanly via full preset.
	// - If an existing pre-module DB is already installed without module_enabled_* rows, preserve registered modules honoring feature_* flags.
	if allSettings["is_installed"] == "true" {
		nextEnabled := make(map[string]bool, len(r.order))
		for _, id := range r.order {
			nextEnabled[id] = true
		}
		if allSettings["feature_datalogs"] == "false" {
			nextEnabled["datalogs"] = false
		}
		if allSettings["feature_constructs"] == "false" {
			nextEnabled["constructs"] = false
		}
		if allSettings["feature_analytics"] == "false" {
			nextEnabled["analytics"] = false
		}
		r.enabled = nextEnabled
		r.active = "full"
		return nil
	}

	if (cfg.CloudflareMode != "" && cfg.CloudflareMode != "off") || cfg.TurnstileConfigured {
		return r.applyPresetLocked(ctx, "full", false)
	}
	return r.applyPresetLocked(ctx, DefaultPreset, false)
}

func (r *Registry) resolvePresetModulesLocked(p PresetDef) map[string]bool {
	want := make(map[string]bool, len(p.Modules))
	for _, id := range p.Modules {
		norm := strings.TrimSpace(strings.ToLower(id))
		if norm != "" {
			want[norm] = true
		}
	}
	if _, hasCore := r.modules["core"]; hasCore {
		want["core"] = true
	}

	// Expand transitively over hard dependencies so a preset can never violate dependency invariants.
	expanded := make(map[string]bool, len(want))
	var visit func(string)
	visit = func(id string) {
		if expanded[id] {
			return
		}
		m, ok := r.modules[id]
		if !ok {
			return
		}
		expanded[id] = true
		for _, dep := range m.Deps() {
			depID := strings.TrimSpace(strings.ToLower(dep))
			if depID != "" {
				visit(depID)
			}
		}
	}
	for id := range want {
		visit(id)
	}

	next := make(map[string]bool, len(r.order))
	for _, id := range r.order {
		if expanded[id] {
			next[id] = true
		}
	}
	return next
}

func (r *Registry) applyPresetLocked(ctx context.Context, presetName string, persist bool) error {
	p, ok := GetPreset(presetName)
	if !ok {
		return fmt.Errorf("%w: %q", ErrInvalidPreset, presetName)
	}
	nextEnabled := r.resolvePresetModulesLocked(p)
	r.enabled = nextEnabled
	r.active = p.ID

	if persist && r.settings != nil {
		updates := map[string]string{
			"active_preset": p.ID,
		}
		for _, id := range r.order {
			updates["module_enabled_"+id] = strconv.FormatBool(nextEnabled[id])
		}
		for k, v := range p.SettingOverrides {
			// Apply preset override only for registered modules that own the setting.
			if k == "default_background" && !nextEnabled["background"] {
				continue
			}
			updates[k] = v
		}
		if err := r.settings.SetMany(ctx, updates); err != nil {
			return err
		}
	}
	return nil
}

// ApplyPreset switches active modules to presetName cleanly without deleting module tables or rows.
//
// Transitive hard dependencies of preset modules are auto-enabled and core stays enabled if registered.
// Migrations and settings persistence run strictly outside r.mu (while serialized by r.lifecycleMu);
// in-memory state, persisted flags, running jobs, and event bus notifications are updated only after
// persistence succeeds.
//
// Note on SQLite DDL atomicity: SQLite module migrations executed across multiple newly enabled modules
// are not rolled back atomically on mid-way failure. If a migration fails partway through, in-memory state,
// persisted flags, jobs, and events remain untouched, while any earlier successfully applied module
// migration DDL stays safely in SQLite as non-destructive.
func (r *Registry) ApplyPreset(ctx context.Context, presetName string) error {
	r.lifecycleMu.Lock()
	defer r.lifecycleMu.Unlock()

	p, ok := GetPreset(presetName)
	if !ok {
		return fmt.Errorf("%w: %q", ErrInvalidPreset, presetName)
	}

	r.mu.Lock()
	if _, err := r.resolveLocked(); err != nil {
		r.mu.Unlock()
		return err
	}
	prev := make(map[string]bool, len(r.enabled))
	for k, v := range r.enabled {
		prev[k] = v
	}
	next := r.resolvePresetModulesLocked(p)
	updates := map[string]string{
		"active_preset": p.ID,
	}
	for _, id := range r.order {
		updates["module_enabled_"+id] = strconv.FormatBool(next[id])
	}
	for k, v := range p.SettingOverrides {
		// Apply preset override only for registered modules that own the setting.
		if k == "default_background" && !next["background"] {
			continue
		}
		updates[k] = v
	}
	resolved := make([]Module, len(r.resolved))
	copy(resolved, r.resolved)
	r.mu.Unlock()

	// Run migrations for newly enabled modules BEFORE mutating state or persisting.
	for _, m := range resolved {
		id := m.ID()
		if !prev[id] && next[id] {
			if err := r.migrateOne(ctx, m); err != nil {
				return err
			}
		}
	}

	// Persist outside r.mu while still serialized by r.lifecycleMu.
	if r.settings != nil {
		if err := r.settings.SetMany(ctx, updates); err != nil {
			return err
		}
	}

	r.mu.Lock()
	r.enabled = next
	r.active = p.ID
	r.mu.Unlock()

	for _, m := range resolved {
		id := m.ID()
		if !prev[id] && next[id] {
			r.startModuleJobs(m)
			eventbus.PublishTyped(r.bus, eventbus.EventModuleEnabled, eventbus.ModuleEventPayload{ModuleID: id, Version: m.Version()})
		}
	}
	for i := len(resolved) - 1; i >= 0; i-- {
		m := resolved[i]
		id := m.ID()
		if prev[id] && !next[id] {
			r.stopModuleJobs(id)
			eventbus.PublishTyped(r.bus, eventbus.EventModuleDisabled, eventbus.ModuleEventPayload{ModuleID: id, Version: m.Version()})
		}
	}

	enabledIDs := make([]string, 0, len(resolved))
	for _, m := range resolved {
		if next[m.ID()] {
			enabledIDs = append(enabledIDs, m.ID())
		}
	}
	eventbus.PublishTyped(r.bus, eventbus.EventPresetApplied, eventbus.PresetEventPayload{
		Preset:  p.ID,
		Enabled: enabledIDs,
	})
	return nil
}

// PersistStates writes all current module_enabled_<id> and active_preset flags to settings storage.
func (r *Registry) PersistStates(ctx context.Context) error {
	if r.settings == nil {
		return nil
	}
	r.mu.RLock()
	updates := map[string]string{
		"active_preset": r.active,
	}
	for _, id := range r.order {
		updates["module_enabled_"+id] = strconv.FormatBool(r.enabled[id])
	}
	r.mu.RUnlock()
	return r.settings.SetMany(ctx, updates)
}

// SyncModuleStates applies module enabled/disabled overrides while enforcing hard dependency invariants.
//
// If the resulting enabled module set diverges from the active preset's resolved module set, active_preset
// transitions to "custom" and is committed together with the enabled flags only after persistence succeeds.
//
// Note on SQLite DDL atomicity: SQLite module migrations executed across multiple newly enabled modules
// are not rolled back atomically on mid-way failure. If a migration fails partway through, in-memory state,
// persisted flags, jobs, and events remain untouched, while any earlier successfully applied module
// migration DDL stays safely in SQLite as non-destructive.
func (r *Registry) SyncModuleStates(ctx context.Context, states map[string]bool) error {
	r.lifecycleMu.Lock()
	defer r.lifecycleMu.Unlock()

	r.mu.Lock()
	if _, err := r.resolveLocked(); err != nil {
		r.mu.Unlock()
		return err
	}
	prev := make(map[string]bool, len(r.enabled))
	next := make(map[string]bool, len(r.enabled))
	for k, v := range r.enabled {
		prev[k] = v
		next[k] = v
	}
	resolved := make([]Module, len(r.resolved))
	copy(resolved, r.resolved)

	normStates := make(map[string]bool, len(states))
	for k, v := range states {
		normStates[strings.TrimSpace(strings.ToLower(k))] = v
	}

	// 1. Disable explicitly false modules (except core) and cascade-disable reverse hard dependents.
	toDisable := make(map[string]bool)
	for _, id := range r.order {
		if id == "core" {
			continue
		}
		if on, ok := normStates[id]; ok && !on {
			next[id] = false
			toDisable[id] = true
		}
	}
	if len(toDisable) > 0 {
		changed := true
		for changed {
			changed = false
			for _, m := range r.resolved {
				mid := m.ID()
				if mid == "core" || !next[mid] || toDisable[mid] {
					continue
				}
				for _, dep := range m.Deps() {
					if toDisable[strings.TrimSpace(strings.ToLower(dep))] {
						next[mid] = false
						toDisable[mid] = true
						changed = true
						break
					}
				}
			}
		}
	}

	// 2. Enable explicitly true modules and auto-enable their transitive hard dependencies.
	visited := make(map[string]bool, len(r.order))
	var enableWithDeps func(string)
	enableWithDeps = func(cur string) {
		if visited[cur] {
			return
		}
		visited[cur] = true
		m, exists := r.modules[cur]
		if !exists {
			return
		}
		next[cur] = true
		for _, dep := range m.Deps() {
			depID := strings.TrimSpace(strings.ToLower(dep))
			if depID != "" {
				enableWithDeps(depID)
			}
		}
	}
	for _, id := range r.order {
		if on, ok := normStates[id]; ok && on {
			enableWithDeps(id)
		}
	}

	// 3. Always keep core enabled if registered.
	if _, hasCore := r.modules["core"]; hasCore {
		next["core"] = true
	}

	nextActive := r.activePresetForLocked(next)

	updates := map[string]string{
		"active_preset": nextActive,
	}
	for _, id := range r.order {
		updates["module_enabled_"+id] = strconv.FormatBool(next[id])
	}
	r.mu.Unlock()

	for _, m := range resolved {
		id := m.ID()
		if !prev[id] && next[id] {
			if err := r.migrateOne(ctx, m); err != nil {
				return err
			}
		}
	}

	if r.settings != nil {
		if err := r.settings.SetMany(ctx, updates); err != nil {
			return err
		}
	}

	r.mu.Lock()
	r.enabled = next
	r.active = nextActive
	r.mu.Unlock()

	for _, m := range resolved {
		id := m.ID()
		if !prev[id] && next[id] {
			r.startModuleJobs(m)
			eventbus.PublishTyped(r.bus, eventbus.EventModuleEnabled, eventbus.ModuleEventPayload{
				ModuleID: id,
				Version:  m.Version(),
			})
		}
	}
	for i := len(resolved) - 1; i >= 0; i-- {
		m := resolved[i]
		id := m.ID()
		if prev[id] && !next[id] {
			r.stopModuleJobs(id)
			eventbus.PublishTyped(r.bus, eventbus.EventModuleDisabled, eventbus.ModuleEventPayload{
				ModuleID: id,
				Version:  m.Version(),
			})
		}
	}
	return nil
}

func (r *Registry) activePresetForLocked(next map[string]bool) string {
	if p, ok := GetPreset(r.active); ok {
		presetSet := r.resolvePresetModulesLocked(p)
		for _, id := range r.order {
			if next[id] != presetSet[id] {
				return "custom"
			}
		}
	}
	return r.active
}

func (r *Registry) buildStateUpdatesLocked(next map[string]bool, activePreset string) map[string]string {
	updates := make(map[string]string, len(r.order)+1)
	updates["active_preset"] = activePreset
	for _, id := range r.order {
		updates["module_enabled_"+id] = strconv.FormatBool(next[id])
	}
	return updates
}

// Enable enables id along with any disabled hard dependencies, runs migrations, and starts jobs.
//
// In-memory state, running jobs, and event bus notifications are updated only after migrations
// and settings persistence succeed, so concurrent readers never observe uncommitted state on error.
func (r *Registry) Enable(ctx context.Context, id string) ([]string, error) {
	r.lifecycleMu.Lock()
	defer r.lifecycleMu.Unlock()

	id = strings.TrimSpace(strings.ToLower(id))
	r.mu.Lock()
	if _, err := r.resolveLocked(); err != nil {
		r.mu.Unlock()
		return nil, err
	}
	if _, exists := r.modules[id]; !exists {
		r.mu.Unlock()
		return nil, fmt.Errorf("%w: %q", ErrUnknownModule, id)
	}

	toEnable := make(map[string]bool)
	var collect func(string)
	collect = func(cur string) {
		if toEnable[cur] || r.enabled[cur] {
			return
		}
		toEnable[cur] = true
		for _, dep := range r.modules[cur].Deps() {
			collect(strings.TrimSpace(strings.ToLower(dep)))
		}
	}
	collect(id)

	next := make(map[string]bool, len(r.enabled)+len(toEnable))
	for k, v := range r.enabled {
		next[k] = v
	}
	var newlyEnabled []Module
	for _, m := range r.resolved {
		if toEnable[m.ID()] {
			newlyEnabled = append(newlyEnabled, m)
			next[m.ID()] = true
		}
	}
	nextActive := r.activePresetForLocked(next)
	updates := r.buildStateUpdatesLocked(next, nextActive)
	r.mu.Unlock()

	enabledIDs := make([]string, 0, len(newlyEnabled))
	for _, m := range newlyEnabled {
		if err := r.migrateOne(ctx, m); err != nil {
			return enabledIDs, err
		}
		enabledIDs = append(enabledIDs, m.ID())
	}

	if r.settings != nil {
		if err := r.settings.SetMany(ctx, updates); err != nil {
			return enabledIDs, err
		}
	}

	r.mu.Lock()
	r.enabled = next
	r.active = nextActive
	r.mu.Unlock()

	for _, m := range newlyEnabled {
		r.startModuleJobs(m)
		eventbus.PublishTyped(r.bus, eventbus.EventModuleEnabled, eventbus.ModuleEventPayload{
			ModuleID: m.ID(),
			Version:  m.Version(),
		})
	}
	return enabledIDs, nil
}

// Disable turns off id (plus enabled dependents when cascade=true), stops its jobs, and preserves all DB data.
//
// In-memory state, running jobs, and event bus notifications are updated only after settings
// persistence succeeds, so concurrent readers never observe uncommitted state on error.
func (r *Registry) Disable(ctx context.Context, id string, cascade bool) ([]string, error) {
	r.lifecycleMu.Lock()
	defer r.lifecycleMu.Unlock()

	id = strings.TrimSpace(strings.ToLower(id))
	if id == "core" {
		return nil, ErrCoreProtected
	}

	r.mu.Lock()
	if _, err := r.resolveLocked(); err != nil {
		r.mu.Unlock()
		return nil, err
	}
	if _, exists := r.modules[id]; !exists {
		r.mu.Unlock()
		return nil, fmt.Errorf("%w: %q", ErrUnknownModule, id)
	}
	if !r.enabled[id] {
		r.mu.Unlock()
		return nil, nil
	}

	// Collect transitive active dependents.
	toDisable := map[string]bool{id: true}
	changed := true
	for changed {
		changed = false
		for _, m := range r.resolved {
			if !r.enabled[m.ID()] || toDisable[m.ID()] {
				continue
			}
			for _, dep := range m.Deps() {
				if toDisable[strings.TrimSpace(strings.ToLower(dep))] {
					toDisable[m.ID()] = true
					changed = true
					break
				}
			}
		}
	}

	var dependents []string
	for _, m := range r.resolved {
		if m.ID() != id && toDisable[m.ID()] {
			dependents = append(dependents, m.ID())
		}
	}
	if len(dependents) > 0 && !cascade {
		r.mu.Unlock()
		return nil, &DependentsError{Target: id, Dependents: dependents}
	}

	next := make(map[string]bool, len(r.enabled))
	for k, v := range r.enabled {
		next[k] = v
	}
	var disabled []Module
	for i := len(r.resolved) - 1; i >= 0; i-- {
		m := r.resolved[i]
		if toDisable[m.ID()] {
			next[m.ID()] = false
			disabled = append(disabled, m)
		}
	}
	nextActive := r.activePresetForLocked(next)
	updates := r.buildStateUpdatesLocked(next, nextActive)
	r.mu.Unlock()

	if r.settings != nil {
		if err := r.settings.SetMany(ctx, updates); err != nil {
			return nil, err
		}
	}

	r.mu.Lock()
	r.enabled = next
	r.active = nextActive
	r.mu.Unlock()

	disabledIDs := make([]string, 0, len(disabled))
	for _, m := range disabled {
		r.stopModuleJobs(m.ID())
		disabledIDs = append(disabledIDs, m.ID())
		eventbus.PublishTyped(r.bus, eventbus.EventModuleDisabled, eventbus.ModuleEventPayload{
			ModuleID: m.ID(),
			Version:  m.Version(),
		})
	}
	return disabledIDs, nil
}

// IsEnabled reports whether module id is registered and currently enabled.
func (r *Registry) IsEnabled(id string) bool {
	if r == nil {
		return true
	}
	id = strings.TrimSpace(strings.ToLower(id))
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.enabled[id]
}

// ActivePreset returns the currently configured preset name ("minimal", "blog", "community", "full", or "custom").
func (r *Registry) ActivePreset() string {
	if r == nil {
		return DefaultPreset
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.active == "" {
		return DefaultPreset
	}
	return r.active
}

// EnabledIDs returns enabled module IDs in topological order.
func (r *Registry) EnabledIDs() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []string
	for _, m := range r.resolved {
		if r.enabled[m.ID()] {
			out = append(out, m.ID())
		}
	}
	return out
}

// RunMigrations applies module-scoped migrations for all currently enabled modules in topological order.
func (r *Registry) RunMigrations(ctx context.Context) error {
	if r.migrator == nil {
		return nil
	}
	resolved, err := r.Resolve()
	if err != nil {
		return err
	}
	for _, m := range resolved {
		if !r.IsEnabled(m.ID()) {
			continue
		}
		if err := r.migrateOne(ctx, m); err != nil {
			return err
		}
	}
	return nil
}

func (r *Registry) migrateOne(ctx context.Context, m Module) error {
	if r.migrator == nil || m.Migrations() == nil {
		return nil
	}
	return r.migrator.MigrateModule(ctx, m.ID(), m.Migrations())
}

// MountRoutes registers public, admin, and asset routes for all modules wrapped in runtime enablement guards.
func (r *Registry) MountRoutes(
	mux *http.ServeMux,
	adminPrefix string,
	notFoundFn http.HandlerFunc,
	adminMiddlewares ...func(http.Handler) http.Handler,
) error {
	resolved, err := r.Resolve()
	if err != nil {
		return err
	}
	for _, m := range resolved {
		modID := m.ID()
		enabledCheck := func() bool {
			return r.IsEnabled(modID)
		}
		pubRouter := NewGuardedRouter(mux, "", enabledCheck, notFoundFn)
		m.Routes(pubRouter)

		admRouter := NewGuardedRouter(mux, adminPrefix, enabledCheck, notFoundFn, adminMiddlewares...)
		m.AdminRoutes(admRouter)

		if assetFS := m.Assets(); assetFS != nil {
			assetPrefix := "/static/modules/" + modID + "/"
			fileSrv := http.StripPrefix(assetPrefix, http.FileServerFS(assetFS))
			pubRouter.Handle("GET "+assetPrefix, fileSrv)
		}
	}
	return nil
}

// StartJobs launches background workers for all enabled modules and binds rootCtx for dynamic enables.
func (r *Registry) StartJobs(ctx context.Context) error {
	r.lifecycleMu.Lock()
	defer r.lifecycleMu.Unlock()

	resolved, err := r.Resolve()
	if err != nil {
		return err
	}
	r.jobsMu.Lock()
	r.rootCtx = ctx
	r.jobsMu.Unlock()

	for _, m := range resolved {
		if r.IsEnabled(m.ID()) {
			r.startModuleJobs(m)
		}
	}
	return nil
}

func (r *Registry) startModuleJobs(m Module) {
	jobs := m.Jobs()
	if len(jobs) == 0 {
		return
	}
	r.jobsMu.Lock()
	defer r.jobsMu.Unlock()
	if r.rootCtx == nil {
		return
	}
	modID := m.ID()
	if len(r.jobs[modID]) > 0 {
		return // already running
	}

	for _, jb := range jobs {
		j := jb
		if j.Run == nil {
			continue
		}
		jobCtx, cancel := context.WithCancel(r.rootCtx)
		done := make(chan struct{})
		r.jobs[modID] = append(r.jobs[modID], runningJob{cancel: cancel, done: done})
		go func() {
			defer close(done)
			defer func() {
				if rec := recover(); rec != nil {
					r.logger.Error("module background job panicked", "module", modID, "job", j.Name, "panic", rec)
				}
			}()
			if err := j.Run(jobCtx); err != nil && !errors.Is(err, context.Canceled) {
				r.logger.Warn("module background job stopped with error", "module", modID, "job", j.Name, "error", err)
			}
		}()
	}
}

func (r *Registry) stopModuleJobs(modID string) {
	r.jobsMu.Lock()
	running := r.jobs[modID]
	delete(r.jobs, modID)
	r.jobsMu.Unlock()

	for _, rj := range running {
		rj.cancel()
	}
	for _, rj := range running {
		<-rj.done
	}
}

// StopJobs cancels all running module workers and waits for clean shutdown.
func (r *Registry) StopJobs() {
	r.lifecycleMu.Lock()
	defer r.lifecycleMu.Unlock()

	r.jobsMu.Lock()
	r.rootCtx = nil
	all := r.jobs
	r.jobs = make(map[string][]runningJob)
	r.jobsMu.Unlock()

	for _, list := range all {
		for _, rj := range list {
			rj.cancel()
		}
	}
	for _, list := range all {
		for _, rj := range list {
			<-rj.done
		}
	}
}

// NavItems returns sorted navigation items matching scope for all currently enabled modules.
func (r *Registry) NavItems(scope NavScope) []NavItem {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var items []NavItem
	for _, m := range r.resolved {
		if !r.enabled[m.ID()] {
			continue
		}
		for _, item := range m.NavItems() {
			if item.Scope == scope {
				if item.ModuleID == "" {
					item.ModuleID = m.ID()
				}
				items = append(items, item)
			}
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Order != items[j].Order {
			return items[i].Order < items[j].Order
		}
		return items[i].ID < items[j].ID
	})
	return items
}

// AllSettings returns setting definitions grouped cleanly by module ID in resolved order.
func (r *Registry) AllSettings() map[string][]SettingDef {
	r.mu.RLock()
	defer r.mu.RUnlock()

	out := make(map[string][]SettingDef, len(r.resolved))
	for _, m := range r.resolved {
		defs := m.Settings()
		if len(defs) == 0 {
			continue
		}
		cp := make([]SettingDef, len(defs))
		for i, d := range defs {
			if d.ModuleID == "" {
				d.ModuleID = m.ID()
			}
			cp[i] = d
		}
		out[m.ID()] = cp
	}
	return out
}

// ResolvedModules returns all modules in topological dependency order.
func (r *Registry) ResolvedModules() []Module {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Module, len(r.resolved))
	copy(out, r.resolved)
	return out
}

// SaveModuleSetting validates and persists a module setting, encrypting sensitive values through Vault.
func (r *Registry) SaveModuleSetting(ctx context.Context, def SettingDef, rawValue string) error {
	val := strings.TrimSpace(rawValue)
	if def.Validate != nil {
		if err := def.Validate(val); err != nil {
			return err
		}
	}
	switch def.Type {
	case SettingBool:
		if val != "" && val != "true" && val != "false" {
			return fmt.Errorf("%w: setting %s expects true or false", domain.ErrValidation, def.Key)
		}
	case SettingInt:
		if val != "" {
			if _, err := strconv.Atoi(val); err != nil {
				return fmt.Errorf("%w: setting %s expects integer", domain.ErrValidation, def.Key)
			}
		}
	case SettingSelect:
		if val != "" && len(def.Options) > 0 {
			found := false
			for _, opt := range def.Options {
				if opt == val {
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("%w: setting %s invalid option %q", domain.ErrValidation, def.Key, val)
			}
		}
	}

	if def.Sensitive && val != "" {
		if r.vault == nil || !r.vault.Enabled() {
			return fmt.Errorf("vault encryption is unavailable without SIMPLECMS_SECRET for sensitive setting %q", def.Key)
		}
		enc, err := r.vault.Encrypt(val)
		if err != nil {
			return fmt.Errorf("encrypt setting %s: %w", def.Key, err)
		}
		val = enc
	}

	if r.settings == nil {
		return nil
	}
	return r.settings.Set(ctx, def.Key, val)
}

// LoadModuleSetting reads a module setting from storage, decrypting sensitive values or returning def.Default.
func (r *Registry) LoadModuleSetting(ctx context.Context, def SettingDef) (string, error) {
	if r.settings == nil {
		return def.Default, nil
	}
	val, err := r.settings.Get(ctx, def.Key)
	if err != nil || val == "" {
		return def.Default, nil
	}
	if def.Sensitive {
		if r.vault == nil || !r.vault.Enabled() {
			return "", fmt.Errorf("vault unavailable for sensitive setting %q", def.Key)
		}
		return r.vault.Decrypt(val)
	}
	return val, nil
}

// Statuses returns full inspection metadata for all registered modules in topological order.
func (r *Registry) Statuses(ctx context.Context) []ModuleStatus {
	r.mu.RLock()
	resolved := make([]Module, len(r.resolved))
	copy(resolved, r.resolved)
	enabled := make(map[string]bool, len(r.enabled))
	for k, v := range r.enabled {
		enabled[k] = v
	}
	r.mu.RUnlock()

	statuses := make([]ModuleStatus, 0, len(resolved))
	for _, m := range resolved {
		id := m.ID()
		var deps []string
		for _, d := range m.Deps() {
			deps = append(deps, strings.TrimSpace(strings.ToLower(d)))
		}
		var optDeps []string
		for _, d := range m.OptionalDeps() {
			optDeps = append(optDeps, strings.TrimSpace(strings.ToLower(d)))
		}

		var enabledDependents []string
		for _, other := range resolved {
			if !enabled[other.ID()] {
				continue
			}
			for _, d := range other.Deps() {
				if strings.EqualFold(strings.TrimSpace(d), id) {
					enabledDependents = append(enabledDependents, other.ID())
				}
			}
		}

		schemaVer := 0
		if r.migrator != nil {
			schemaVer, _ = r.migrator.ModuleSchemaVersion(ctx, id)
		}

		var healthErr string
		var warnings []string
		if enabled[id] {
			if err := checkModuleHealth(ctx, m); err != nil {
				healthErr = err.Error()
				warnings = append(warnings, healthErr)
			}
		}

		statuses = append(statuses, ModuleStatus{
			ID:                id,
			Version:           m.Version(),
			Enabled:           enabled[id],
			CoreProtected:     id == "core",
			SchemaVersion:     schemaVer,
			Deps:              deps,
			OptionalDeps:      optDeps,
			EnabledDependents: enabledDependents,
			HealthErr:         healthErr,
			Warnings:          warnings,
		})
	}
	return statuses
}

func checkModuleHealth(ctx context.Context, m Module) (err error) {
	defer func() {
		if rec := recover(); rec != nil {
			err = fmt.Errorf("health check panicked: %v", rec)
		}
	}()
	if hc, ok := m.(HealthCheckerWithContext); ok {
		hCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		return hc.HealthContext(hCtx)
	}
	return m.Health()
}

// AllPermissions collects all RBAC permission declarations across registered modules in topological order.
func (r *Registry) AllPermissions() []Permission {
	r.mu.RLock()
	resolved := make([]Module, len(r.resolved))
	copy(resolved, r.resolved)
	r.mu.RUnlock()

	var perms []Permission
	for _, m := range resolved {
		perms = append(perms, m.Permissions()...)
	}
	return perms
}
