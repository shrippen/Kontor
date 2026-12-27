package health

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The report tells a kind of job only if it knows it: a new one fails here.
func TestDiagnosisKnowsAllJobKinds(t *testing.T) {
	found := map[string]bool{}
	err := filepath.WalkDir("../..", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		for _, kind := range kindsIn(t, file) {
			found[kind] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	for kind := range found {
		if !slices.Contains(jobKinds, kind) {
			t.Errorf("%q is not in jobKinds", kind)
		}
	}
	for _, kind := range jobKinds {
		if !found[kind] {
			t.Errorf("jobKinds names %q, which no code declares", kind)
		}
	}
}

// kindsIn are the values of the constants typed jobs.Kind.
func kindsIn(t *testing.T, file *ast.File) (out []string) {
	t.Helper()
	ast.Inspect(file, func(node ast.Node) bool {
		spec, ok := node.(*ast.ValueSpec)
		if !ok {
			return true
		}
		of, ok := spec.Type.(*ast.SelectorExpr)
		if !ok || of.Sel.Name != "Kind" {
			return false
		}
		if pkg, ok := of.X.(*ast.Ident); !ok || pkg.Name != "jobs" {
			return false
		}
		for _, value := range spec.Values {
			text, ok := value.(*ast.BasicLit)
			if !ok {
				continue
			}
			kind, err := strconv.Unquote(text.Value)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, kind)
		}
		return false
	})
	return out
}
