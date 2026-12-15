package rbac_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestNoDirectRoleNameChecksBypassingCan enforces that authorization decisions
// in handlers, services, modules, and templates never check user.Role string names
// directly instead of using rbac.Can / template {{ if can ... }}.
func TestNoDirectRoleNameChecksBypassingCan(t *testing.T) {
	scanDirs := []string{
		filepath.Join("..", "handler"),
		filepath.Join("..", "modules"),
		filepath.Join("..", "cms"),
		filepath.Join("..", "accounts"),
		filepath.Join("..", "moderation"),
		filepath.Join("..", "comments"),
		filepath.Join("..", "reactions"),
		filepath.Join("..", "notifications"),
	}

	fset := token.NewFileSet()
	for _, dir := range scanDirs {
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(dir, func(path string, d os.DirEntry, walkErr error) error {
			if walkErr != nil || d.IsDir() {
				return walkErr
			}
			if !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
				return nil
			}
			file, parseErr := parser.ParseFile(fset, path, nil, 0)
			if parseErr != nil {
				t.Fatalf("parse %s: %v", path, parseErr)
			}
			ast.Inspect(file, func(n ast.Node) bool {
				bin, ok := n.(*ast.BinaryExpr)
				if !ok || (bin.Op != token.EQL && bin.Op != token.NEQ) {
					return true
				}
				if isRoleFieldSelector(bin.X) || isRoleFieldSelector(bin.Y) {
					pos := fset.Position(bin.Pos())
					t.Errorf("%s:%d compares .Role directly instead of using rbac.Can(...)", pos.Filename, pos.Line)
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}
	}

	tmplDir := filepath.Join("..", "..", "web", "templates")
	if _, err := os.Stat(tmplDir); err == nil {
		err := filepath.WalkDir(tmplDir, func(path string, d os.DirEntry, walkErr error) error {
			if walkErr != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".html") {
				return walkErr
			}
			raw, readErr := os.ReadFile(path)
			if readErr != nil {
				return readErr
			}
			txt := string(raw)
			if strings.Contains(txt, `eq .User.Role`) || strings.Contains(txt, `eq .CurrentUser.Role`) || strings.Contains(txt, `.Role "admin"`) {
				t.Errorf("%s checks .Role directly in template instead of {{if can ...}}", path)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk templates: %v", err)
		}
	}
}

func isRoleFieldSelector(expr ast.Expr) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	return sel.Sel != nil && sel.Sel.Name == "Role"
}
