package safego

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// TestNoBareGoStatements keeps every background goroutine of the server behind Go (a panic in a bare one kills the
// API process). internal/social is changed on other branches and is not covered yet.
func TestNoBareGoStatements(t *testing.T) {
	skip := map[string]bool{"safego": true, "social": true, "testdb": true}
	fset := token.NewFileSet()
	var bare []string
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != ".." && skip[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if g, ok := n.(*ast.GoStmt); ok {
				bare = append(bare, fset.Position(g.Pos()).String())
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(bare) > 0 {
		t.Fatalf("bare go statements (use safego.Go):\n%s", strings.Join(bare, "\n"))
	}
}
