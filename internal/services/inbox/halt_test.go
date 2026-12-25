package inbox

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// Every reason why a sure album is not imported is told as holding up Kontor, or
// passes by itself. A new one fails here until it says which, and how it comes about.
func TestHaltAll(t *testing.T) {
	arranged := map[Block]func(w *waitWorld){
		BlockShut:    func(w *waitWorld) { must(t, w.albums.SetShut(model.Shut{"Ann"})) },
		BlockRefused: func(w *waitWorld) { w.refuse(errors.New("read-only")) },
		BlockHeld:    func(w *waitWorld) { w.stall(errors.New("the inbox is away")) },
		BlockLane:    func(w *waitWorld) { w.keepLanes(model.Shut{autoLane}) },
	}
	passes := []Block{BlockUnchecked}

	for _, block := range blocks(t) {
		t.Run(string(block), func(t *testing.T) {
			w := newWait(t)
			arrange := arranged[block]
			if arrange == nil {
				if !slices.Contains(passes, block) {
					t.Fatal("say how it comes about and have Halt tell it, or that it passes")
				}
				arrange = func(w *waitWorld) { w.checked.Store(false) }
			}
			if got, _, err := w.Halt(); got != "" || err != nil {
				t.Fatalf("told %q before, %v", got, err)
			}
			arrange(w)
			want := block
			if slices.Contains(passes, block) {
				want = ""
			}
			if got, _, err := w.Halt(); got != want || err != nil {
				t.Errorf("told %q, %v, want %q", got, err, want)
			}
		})
	}
}

// A lane nobody may look into is told, also while nothing waits.
func TestHaltLaneShut(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		for _, lane := range append([]string{"."}, listed...) {
			t.Run(lane, func(t *testing.T) {
				w := newWait(t)
				for _, one := range listed {
					must(t, os.MkdirAll(filepath.Join(w.folders[model.RootInbox], one), 0o755))
				}
				dir := filepath.Join(w.folders[model.RootInbox], lane)
				told := func(want bool) {
					t.Helper()
					_ = w.Pass(context.Background(), time.Now(), OnlySearch) // it fails if the inbox itself is shut
					block, why, err := w.Halt()
					if (block != "") != want || lane != "." && want && why != lane || err != nil {
						t.Errorf("told %q %q, %v", block, why, err)
					}
				}
				told(false)
				testkit.Close(t, dir)
				told(true)
				must(t, os.Chmod(dir, 0o755))
				told(false)
			})
		}
	})
}

// blocks reads the reasons turn.go declares.
func blocks(t *testing.T) (out []Block) {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "turn.go", nil, 0)
	must(t, err)
	ast.Inspect(file, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok {
			return true
		}
		if of, ok := spec.Type.(*ast.Ident); ok && of.Name == "Block" {
			value, err := strconv.Unquote(spec.Values[0].(*ast.BasicLit).Value)
			must(t, err)
			out = append(out, Block(value))
		}
		return true
	})
	return out
}
