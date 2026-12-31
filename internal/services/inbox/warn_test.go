package inbox

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/jobs"
)

// declared reads the reasons warn.go declares; the excused ones follow them in
// the same block, without a type of their own if written so.
func declared(t *testing.T) (out []Warning) {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "warn.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	ast.Inspect(file, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok {
			return true
		}
		if of, ok := spec.Type.(*ast.Ident); ok && of.Name == "Warning" {
			value, err := strconv.Unquote(spec.Values[0].(*ast.BasicLit).Value)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, Warning(value))
		}
		return true
	})
	return out
}

// warning arranges a row for each warning.
var warning = map[Warning]func(*Result){
	WarnDamaged:   func(r *Result) { r.Damaged = []model.Damaged{{File: "1.flac", What: model.Cut}} },
	WarnUnchecked: func(r *Result) { r.Damaged = nil },
	WarnEnding:    func(r *Result) { r.Misnamed = []model.Misnamed{{File: "1.mp3", Format: model.FormatFLAC}} },
	WarnMixed:     func(r *Result) { r.Albums = []model.Group{{Name: "a"}, {Name: "b"}} },
	WarnLacking:   func(r *Result) { r.Candidates[0].Missing = 2 },
	WarnReplaces:  func(r *Result) { r.Replaces = "Bo/x" },
	WarnLoses:     func(r *Result) { r.Doubts = []model.Doubt{{Kind: model.DoubtLost}} },
	WarnUnproven:  func(r *Result) { r.Doubts = []model.Doubt{{Kind: model.DoubtSame}} },
	WarnTaken: func(r *Result) {
		r.Problem, r.Existing = model.FolderProblem{Kind: model.ProblemImport, Text: "taken"}, "Bo/x"
	},
	WarnThere: func(r *Result) { r.There = &There{Folder: "Bo/x", Kind: ThereNames} },
	WarnFailed: func(r *Result) {
		r.Problem = model.FolderProblem{Kind: model.ProblemImport, Text: "input/output error"}
	},
	WarnUndone: func(r *Result) { r.Import = model.StateUndone },
	WarnJoins:  func(r *Result) { r.Joins = "Bo/x" },
	WarnShut:   func(r *Result) { r.shut, r.PlanID = true, 1 },
}

// Every reason for which a pass leaves an album warns, or is excused with why.
// A new one fails here until it is one of both.
func TestWarningsAll(t *testing.T) {
	sure := func() Result {
		return Result{Found: model.Found{Folder: "auto/x", Damaged: []model.Damaged{}, Misnamed: []model.Misnamed{}, Tries: 1, Candidates: []model.Candidate{{ReleaseID: "r", Match: 99}}}}
	}
	clean := sure()
	if got := clean.Warnings(); len(got) != 0 || !takes(clean.Found, 95) {
		t.Fatalf("a sure album: %v", got)
	}

	all := declared(t)
	if len(all) < len(severity)+len(excused) {
		t.Fatalf("read %d reasons only", len(all))
	}
	for _, why := range all {
		if excused[why] != "" {
			if slices.Contains(severity, why) {
				t.Errorf("%s: excused and a warning", why)
			}
			continue
		}
		arrange := warning[why]
		if arrange == nil || !slices.Contains(severity, why) {
			t.Errorf("%s: a warning with its place in severity and its case here, or excused with why", why)
			continue
		}
		row := sure()
		arrange(&row)
		if got := row.Warnings(); !slices.Contains(got, why) {
			t.Errorf("%s: warns %v", why, got)
		}
	}
}

// A release typed by its ID tells what lacks only by the track numbers.
func TestShortPreview(t *testing.T) {
	track := func(disc string, total ...string) model.Step {
		return model.Step{Kind: model.StepCopy, After: model.Tags{model.TagDisc: {disc}, model.TagTrackTotal: {"2"}, model.TagDiscTotal: total}}
	}
	for name, c := range map[string]struct {
		steps []model.Step
		check discCheck
		short bool
	}{
		"both discs whole": {[]model.Step{track("1", "2"), track("1", "2"), track("2", "2"), track("2", "2")}, discsTagged, false},
		"one track lacks":  {[]model.Step{track("1"), track("1"), track("2")}, discsScored, true},
		"one disc lacks":   {[]model.Step{track("1", "2"), track("1", "2")}, discsTagged, true},
		"a DVD, scored":    {[]model.Step{track("1", "2"), track("1", "2")}, discsScored, false},
		"one disc of one":  {[]model.Step{track("1", "1"), track("1", "1")}, discsTagged, false},
		"no disc total":    {[]model.Step{track("1"), track("1")}, discsTagged, false},
		"no track totals":  {[]model.Step{{Kind: model.StepCopy}}, discsTagged, false},
	} {
		if got := short(model.Change{Steps: c.steps}, c.check); got != c.short {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// Only what the queue's limit leaves out counts for Fulls.
func TestFulls(t *testing.T) {
	var folders []string
	for i := range jobs.Limit + 3 {
		folders = append(folders, fmt.Sprintf("preview/album %02d", i))
	}
	s, _ := shelver(t, folders...)

	for _, c := range []struct {
		folders []string
		fulls   int64
	}{{folders, 3}, {[]string{"preview/none"}, 3}} {
		if _, _, err := s.AskTrash(c.folders); err != nil || s.Fulls() != c.fulls {
			t.Errorf("%d folders: %d left out by the limit, %v, want %d", len(c.folders), s.Fulls(), err, c.fulls)
		}
	}
}

// What an import left behind on purpose is no failed try.
func TestAttempted(t *testing.T) {
	for problem, want := range map[model.ProblemKind]bool{
		model.ProblemImport:   true,
		model.ProblemPreview:  true,
		model.ProblemLeft:     false,
		model.ProblemNameless: false,
	} {
		if got := (model.FolderProblem{Kind: problem}).Attempted(); got != want {
			t.Errorf("%q: attempted %v", problem, got)
		}
	}
}
