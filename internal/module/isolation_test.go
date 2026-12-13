package module_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

const modulesPrefix = "github.com/simplecms/simplecms/internal/modules/"

// TestModuleIsolation verifies that no module under internal/modules/<id> imports another module.
func TestModuleIsolation(t *testing.T) {
	modulesRoot := filepath.Join("..", "modules")
	entries, err := filepath.Glob(filepath.Join(modulesRoot, "*"))
	if err != nil {
		t.Fatalf("glob modules: %v", err)
	}

	fset := token.NewFileSet()
	for _, modDir := range entries {
		modID := filepath.Base(modDir)
		err := filepath.WalkDir(modDir, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil || d.IsDir() || !strings.HasSuffix(p, ".go") {
				return walkErr
			}
			f, err := parser.ParseFile(fset, p, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			for _, imp := range f.Imports {
				pkgPath := strings.Trim(imp.Path.Value, `"`)
				if strings.HasPrefix(pkgPath, modulesPrefix) {
					targetMod := strings.TrimPrefix(pkgPath, modulesPrefix)
					targetMod = strings.SplitN(targetMod, "/", 2)[0]
					if targetMod != modID {
						t.Errorf("module isolation violation in %s: module %q imports internal module %q (%s)", p, modID, targetMod, pkgPath)
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", modDir, err)
		}
	}
}
