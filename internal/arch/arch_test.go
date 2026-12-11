package arch

import (
	"bufio"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const root = "../.."

// TestImportsFollowLayers parses every non-test Go file and checks its imports
// against Layers. Tests are exempt: they may wire anything together.
func TestImportsFollowLayers(t *testing.T) {
	module := modulePath(t)
	layers := map[string]Layer{}
	for _, l := range Layers {
		layers[l.Path] = l
	}

	for pkg, imports := range packageImports(t) {
		l, ok := layers[pkg]
		if !ok {
			t.Errorf("%s: package isn't in arch.Layers; add it with its tier, role and allowed imports", pkg)
			continue
		}
		for imp, file := range imports {
			if own, ok := strings.CutPrefix(imp, module+"/"); ok {
				if own != pkg && !slices.Contains(l.MayImport, "*") && !slices.Contains(l.MayImport, own) {
					t.Errorf("%s: imports %s, which %s may not use (allowed: %v)", file, own, pkg, l.MayImport)
				}
				continue
			}
			for banned, why := range l.Forbidden {
				if imp == banned || strings.HasPrefix(imp, banned+"/") {
					t.Errorf("%s: imports %s — %s", file, imp, why)
				}
			}
		}
	}
}

// TestFeaturesHoldStorageAsInterfaces stops a feature package keeping the
// concrete sqlc type in a struct: it would lose its fake-able seam, and its
// unit tests would need a database. Constructors may still accept the real one.
func TestFeaturesHoldStorageAsInterfaces(t *testing.T) {
	fset := token.NewFileSet()
	for _, l := range Layers {
		if l.Tier != "Feature" {
			continue
		}
		files, _ := filepath.Glob(filepath.Join(root, l.Path, "*.go"))
		for _, path := range files {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(f, func(n ast.Node) bool {
				st, ok := n.(*ast.StructType)
				if !ok {
					return true
				}
				for _, field := range st.Fields.List {
					typ := field.Type
					if star, ok := typ.(*ast.StarExpr); ok {
						typ = star.X
					}
					if sel, ok := typ.(*ast.SelectorExpr); ok && sel.Sel.Name == "Queries" {
						if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "store" {
							t.Errorf("%s: a struct field holds store.Queries; hold a small interface the feature defines (see todo.Store)", fset.Position(field.Pos()))
						}
					}
				}
				return true
			})
		}
	}
}

func TestEveryLayerExistsAndHasAKnownTier(t *testing.T) {
	for _, l := range Layers {
		if _, err := os.Stat(filepath.Join(root, l.Path)); err != nil {
			t.Errorf("arch.Layers lists %s, which doesn't exist", l.Path)
		}
		if !slices.Contains(Tiers, l.Tier) {
			t.Errorf("%s: tier %q isn't in arch.Tiers", l.Path, l.Tier)
		}
	}
}

// packageImports maps package dir -> import path -> first file importing it.
func packageImports(t *testing.T) map[string]map[string]string {
	t.Helper()
	out := map[string]map[string]string{}
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() && path != root && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "bin" || name == "testdata") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		pkg := filepath.ToSlash(filepath.Dir(rel))
		if out[pkg] == nil {
			out[pkg] = map[string]string{}
		}
		for _, imp := range f.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			if _, seen := out[pkg][p]; !seen {
				out[pkg][p] = filepath.ToSlash(rel)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func modulePath(t *testing.T) string {
	t.Helper()
	f, err := os.Open(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if m, ok := strings.CutPrefix(sc.Text(), "module "); ok {
			return strings.TrimSpace(m)
		}
	}
	t.Fatal("no module line in go.mod")
	return ""
}
