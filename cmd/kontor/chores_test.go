package main

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"kontor/internal/model"
)

// A run shows once it takes long, and no more once it is done.
func TestChores(t *testing.T) {
	var c chores
	first := c.begin(model.ChoreSound)
	second := c.begin(model.ChoreSound)
	backup := c.begin(model.ChoreBackup)
	if got := c.list(); !slices.Equal(got, []model.Chore{model.ChoreSound, model.ChoreBackup}) {
		t.Errorf("at work: %v", got)
	}
	first()
	backup()
	if got := c.list(); !slices.Equal(got, []model.Chore{model.ChoreSound}) {
		t.Errorf("one of two done: %v", got)
	}
	second()
	if got := c.list(); len(got) != 0 {
		t.Errorf("all done: %v", got)
	}

	slow := chores{hold: time.Hour}
	defer slow.begin(model.ChoreInbox)()
	if got := slow.list(); len(got) != 0 {
		t.Errorf("a short run shows: %v", got)
	}
}

func TestRepairShows(t *testing.T) {
	a := &app{}
	var during []model.Chore
	a.repairFirst(context.Background(), time.Minute, func() error {
		during = a.chores.list()
		return nil
	})
	a.running.Wait()
	if !slices.Equal(during, []model.Chore{model.ChoreRepair}) || len(a.chores.list()) != 0 {
		t.Errorf("during %v, after %v", during, a.chores.list())
	}
}

// The search of the inbox tells of itself.
func TestInboxPassTold(t *testing.T) {
	a, _, _ := autoApp(t, "auto/Fog")
	var over atomic.Int32
	a.inbox.OnPass(func() func() { return func() { over.Add(1) } })
	watching(t, a)
	waitFor(t, "a pass told", func() bool { return over.Load() > 0 })
}

// runs are what serve starts in the background: the chores each notes, or why
// it notes none.
var runs = map[string]struct {
	chores []string
	why    string
}{
	"a.fetch.Serve":    {why: "the page reads the downloads from the database"},
	"a.supply.Serve":   {why: "it waits for the jobs of the page"},
	"a.supply.Repair":  {why: "some renames at the start"},
	"a.lookForPlugins": {why: "one request, the page of the plugins tells"},
	"a.noteCut":        {why: "a look of milliseconds each minute"},
	"a.backup":         {chores: []string{"ChoreBackup"}},
	"a.measure":        {chores: []string{"ChoreMeasure"}},
	"a.rescan":         {why: "the scans tell how far they are"},
	"a.checkSound":     {chores: []string{"ChoreSound"}},
	"a.findDoubles":    {chores: []string{"ChoreDoubles"}},
	"a.findFakes":      {chores: []string{"ChoreFakes"}},
	"a.checkTags":      {chores: []string{"ChoreTags"}},
	"a.renewVolumes":   {chores: []string{"ChoreVolumes"}},
	"a.checkRevised":   {chores: []string{"ChoreRevised"}},
	"a.watchInbox":     {chores: []string{"ChoreInbox"}},
	"a.books.Watch":    {chores: []string{"ChoreBooks"}},
	"a.artists.Run":    {chores: []string{"ChoreArtists"}},
	"a.suggest":        {why: "it queues a job"},
	"a.findConcerts":   {why: "it queues a job"},
	"a.askMachine":     {why: "once at the start, for the report"},
	"a.report":         {chores: []string{"ChoreReport"}},
	"a.repairFirst":    {chores: []string{"ChoreRepair"}},
	"a.repairOthers":   {chores: []string{"ChoreRepair"}},
	"a.serveQueues":    {why: "the queues are listed"},
	"a.tellNavidrome":  {why: "short and often"},
	"a.restoreJobs":    {why: "it queues jobs"},
	"a.pages":          {why: "it wires the pages"},
	"a.noteKeys":       {why: "it logs once"},
	"a.lockConfig":     {why: "it takes a lock"},
	"a.stop":           {why: "the end of the program"},
	"a.again":          {why: "the end of this run"},
	"a.untilQuiet":     {why: "the end of this run; the page says it restarts"},
	"a.config":         {why: "a folder"},
	"a.library.Hush":   {why: "the end of the program"},
	"a.inbox.OnPass":   {why: "it wires a hook"},
	"a.books.OnPass":   {why: "it wires a hook"},
	"a.artists.OnPass": {why: "it wires a hook"},
	"a.chores.of":      {why: "it wires a hook"},
	"a.start":          {why: "it starts those above"},
	"a.changes.Repair": {why: "repairFirst runs it"},
}

// A new run in serve must say whether the pages tell of it.
func TestServeRunsKnown(t *testing.T) {
	funcs := sources(t)

	found := namesOf(funcs["serve"], "a.")
	for _, name := range found {
		if _, known := runs[name]; !known {
			t.Errorf("serve has %s: note its chore, or say here why not", name)
		}
	}
	var noted []string
	for name, run := range runs {
		if !slices.Contains(found, name) {
			t.Errorf("serve has no %s", name)
		}
		// The run notes it itself, or serve wires it into a service.
		body := funcs[strings.TrimPrefix(name, "a.")]
		if body == nil || strings.Count(name, ".") > 1 || name == "a.watchInbox" {
			body = funcs["serve"]
		}
		for _, chore := range run.chores {
			if !slices.Contains(namesOf(body, "model."), "model."+chore) {
				t.Errorf("%s does not note %s", name, chore)
			}
		}
		noted = append(noted, run.chores...)
	}
	slices.Sort(noted)
	if got := len(slices.Compact(noted)); got != len(model.Chores) {
		t.Errorf("%d chores are noted, %d exist", got, len(model.Chores))
	}
}

// sources are the functions of the program, by name.
func sources(t *testing.T) map[string]*ast.FuncDecl {
	t.Helper()
	funcs := map[string]*ast.FuncDecl{}
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			if f, ok := decl.(*ast.FuncDecl); ok {
				funcs[f.Name.Name] = f
			}
		}
	}
	return funcs
}

// namesOf are the selectors in a function that begin like this: "a.books.Watch".
func namesOf(f *ast.FuncDecl, begin string) (out []string) {
	ast.Inspect(f, func(node ast.Node) bool {
		s, ok := node.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		name := s.Sel.Name
		for x := s.X; ; {
			if inner, ok := x.(*ast.SelectorExpr); ok {
				name, x = inner.Sel.Name+"."+name, inner.X
				continue
			}
			if base, ok := x.(*ast.Ident); ok {
				name = base.Name + "." + name
			}
			break
		}
		// Fields that are only read are no runs.
		if strings.HasPrefix(name, begin) && !slices.Contains(fields, name) {
			out = append(out, name)
		}
		return false
	})
	return out
}

// fields are what serve reads of the app.
var fields = []string{"a.set.Listen", "a.set.ReadOnly", "a.db", "a.health", "a.set"}
