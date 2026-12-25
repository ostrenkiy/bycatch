package brand_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/ostrenkiy/bycatch/internal/brand"
)

// TestNameLivesInOnePlace enforces the spec's "keep it in one constant that is easy to
// change": outside this package no Go string literal may spell the product name as a
// word (in any case: "bycatch init", ".bycatch.toml" and "BYCATCH_SESSION" all count). Build such
// strings from brand.Name, brand.Cmd, brand.Env and brand.ProjectFile instead. Import
// paths, test files and embedded template files are exempt.
func TestNameLivesInOnePlace(t *testing.T) {
	root := moduleRoot(t)
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") || name == "testdata" || name == "dist" || name == "bin") {
				return filepath.SkipDir
			}
			if path == filepath.Join(root, "internal", "brand") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		imports := map[*ast.BasicLit]bool{}
		for _, imp := range f.Imports {
			imports[imp.Path] = true
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING || imports[lit] {
				return true
			}
			s, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			if hasNameAsWord(s, brand.Name) || hasNameAsWord(s, brand.Former) {
				rel, _ := filepath.Rel(root, path)
				t.Errorf("%s:%d: string literal %s spells the product name; build it from internal/brand",
					rel, fset.Position(lit.Pos()).Line, lit.Value)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// hasNameAsWord reports whether s contains name, in any case, with no letter or digit
// directly before or after it.
func hasNameAsWord(s, name string) bool {
	low := strings.ToLower(s)
	name = strings.ToLower(name)
	for from := 0; ; {
		i := strings.Index(low[from:], name)
		if i < 0 {
			return false
		}
		i += from
		before := i == 0 || !isWordRune(rune(low[i-1]))
		end := i + len(name)
		after := end == len(low) || !isWordRune(rune(low[end]))
		if before && after {
			return true
		}
		from = i + 1
	}
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found above the test directory")
		}
		dir = parent
	}
}
