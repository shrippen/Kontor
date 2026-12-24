package change_test

import (
	"slices"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/change"
)

func lib(rel string) model.Place   { return model.Place{Root: model.RootLibrary, Rel: rel} }
func in(rel string) model.Place    { return model.Place{Root: model.RootInbox, Rel: rel} }
func trash(rel string) model.Place { return model.Place{Root: model.RootTrash, Rel: rel} }

// Each kind of change says what it does and to what.
func TestDeeds(t *testing.T) {
	shelf := func(to ...model.Place) (steps []model.Step) {
		for i, at := range to {
			name := "/CD1/" + string(rune('1'+i)) + ".flac"
			steps = append(steps, model.Step{Kind: model.StepMove, From: in("auto/Fog" + name), To: model.Place{Root: at.Root, Rel: at.Rel + name}})
		}
		return steps
	}
	tagged := func(tags ...string) (steps []model.Step) {
		for _, name := range tags {
			steps = append(steps, model.Step{Kind: model.StepMove, From: lib("A/1.flac"), To: trash("x/A/1.flac")}, model.Step{Kind: model.StepCopy, To: lib("A/1.flac"), After: model.Tags{name: {"x"}}})
		}
		return steps
	}
	album := []model.Step{{Kind: model.StepCopy, From: in("auto/Fog/1.flac"), To: lib("Ann/Fog/1.flac"), After: model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}}}}
	for name, c := range map[string]struct {
		change         model.Change
		deed           change.Deed
		title, by, way string
	}{
		"stored":       {model.Change{Kind: model.ChangeImport, Title: "fog", Folder: "Ann/Fog", Steps: album}, change.DeedStore, "Fog", "Ann", ""},
		"book stored":  {model.Change{Kind: model.ChangeImport, Library: "Novels", Title: "Fog"}, change.DeedStore, "Fog", "", ""},
		"joined":       {model.Change{Kind: model.ChangeImport, Joins: []string{"2.flac"}, Steps: album}, change.DeedJoin, "Fog", "Ann", ""},
		"to a lane":    {model.Change{Kind: model.ChangeShelve, Title: "auto/Fog", Folder: "auto/Fog", Steps: shelf(in("preview/Fog"), in("preview/Fog"))}, change.DeedLane, "Fog", "", "preview"},
		"to the trash": {model.Change{Kind: model.ChangeShelve, Title: "auto/Fog", Folder: "auto/Fog", Steps: shelf(trash("1/auto/Fog"), trash("1/auto/Fog"))}, change.DeedTrash, "Fog", "", ""},
		"split":        {model.Change{Kind: model.ChangeShelve, Title: "auto/Fog", Folder: "auto/Fog", Steps: shelf(in("auto/Fog - A"), in("auto/Fog - B"))}, change.DeedSplit, "Fog", "", ""},
		"tags":         {model.Change{Kind: model.ChangeEdit, Steps: tagged("GENRE", "LYRICS")}, change.DeedTags, "", "", ""},
		"words":        {model.Change{Kind: model.ChangeEdit, Steps: tagged("LYRICS")}, change.DeedLyrics, "", "", ""},
		"cover": {model.Change{Kind: model.ChangeEdit, Steps: []model.Step{{Kind: model.StepMove, From: lib("A/cover.jpg"), To: trash("x/A/cover.jpg")}, {Kind: model.StepWrite, From: lib("A/cover.jpg"), To: lib("A/cover.jpg")}}},
			change.DeedTags, "", "", ""},
		"text":  {model.Change{Kind: model.ChangeText, Library: "Novels", Title: "Sea"}, change.DeedText, "Sea", "", ""},
		"moved": {model.Change{Kind: model.ChangeMove, Library: "Novels", Title: "Sea"}, change.DeedMove, "Sea", "", ""},
	} {
		title, by := change.NameOf(c.change)
		if got := change.DeedOf(c.change); got != c.deed || title != c.title || by != c.by || change.Lane(c.change) != c.way {
			t.Errorf("%s: %q, %q by %q to %q", name, got, title, by, change.Lane(c.change))
		}
	}
}

// A digest tells each tag once and still holds every step and every change of
// every file.
func TestDigested(t *testing.T) {
	folk, indie := []string{"Folk"}, []string{"Indie"}
	steps := change.View(model.Change{Kind: model.ChangeImport, Steps: []model.Step{
		{Kind: model.StepCopy, From: in("auto/Fog/1.flac"), To: lib("Fog/1.flac"), Before: model.Tags{"GENRE": folk}, After: model.Tags{"GENRE": indie, "LABEL": {"Sea"}, "TITLE": {"a"}}},
		{Kind: model.StepCopy, From: in("auto/Fog/2.flac"), To: lib("Fog/2.flac"), Before: model.Tags{"GENRE": {"Rock"}}, After: model.Tags{"GENRE": indie, "LABEL": {"Sea"}, "TITLE": {"b"}}},
		{Kind: model.StepCopy, From: in("auto/Fog/3.flac"), To: lib("Fog/3.flac"), Before: model.Tags{"GENRE": folk}, After: model.Tags{"GENRE": indie, "LABEL": {"Sea"}}},
		{Kind: model.StepWrite, From: lib("Fog/cover.jpg"), To: lib("Fog/cover.jpg")},
		{Kind: model.StepMove, From: in("auto/Fog/1.flac"), To: trash("1/1.flac")},
		{Kind: model.StepMove, From: in("auto/Fog/2.flac"), To: trash("1/2.flac")},
	}})
	got := change.Digested(steps)

	const want = "GENRE merges Folk>Indie*2 Rock>Indie*1, LABEL new >Sea*3, TITLE new >a*1 >b*1"
	if told := tagsTold(got); told != want || got.Tagged != 3 {
		t.Errorf("%d files: %v, want %s", got.Tagged, told, want)
	}
	const flows = "inbox:auto/Fog>library:Fog inbox:auto/Fog/1.flac+inbox:auto/Fog/2.flac+inbox:auto/Fog/3.flac; library:Fog>library:Fog library:Fog/cover.jpg; inbox:auto/Fog>trash:1 inbox:auto/Fog/1.flac+inbox:auto/Fog/2.flac; "
	if told := flowsTold(got); told != flows {
		t.Errorf("flows %s", told)
	}
	holdsSteps(t, got, steps)
}

func flowsTold(d change.Digest) (out string) {
	for _, f := range d.Flows {
		out += f.Source + ">" + f.Target + " " + strings.Join(f.Files, "+") + "; "
	}
	return out
}

func tagsTold(d change.Digest) string {
	var told []string
	for _, tag := range d.Tags {
		line := tag.Name
		if tag.Added() {
			line += " new"
		}
		if tag.Merges() {
			line += " merges"
		}
		for _, p := range tag.Pairs {
			line += " " + p.Was + ">" + p.Will + "*" + string(rune('0'+p.Files))
		}
		told = append(told, line)
	}
	return strings.Join(told, ", ")
}

// holdsSteps checks that a digest still has all of these steps.
func holdsSteps(t *testing.T, got change.Digest, steps []change.StepView) {
	t.Helper()
	if len(got.Files) != len(steps) {
		t.Fatalf("%d of %d steps", len(got.Files), len(steps))
	}
	for i, step := range steps {
		if got.Files[i].From != step.From || got.Files[i].To != step.To {
			t.Errorf("step %d is %+v", i, got.Files[i])
		}
		for _, tag := range step.Tags {
			shared := slices.ContainsFunc(got.Tags, func(d change.TagDigest) bool { return d.Pairs[0].TagView == tag && d.Pairs[0].Files == got.Tagged })
			if !shared && !slices.Contains(got.Files[i].Tags, tag) {
				t.Errorf("step %d lost %+v", i, tag)
			}
		}
	}
}

// Files of several folders share the one above, or only the root.
func TestDigestedFolders(t *testing.T) {
	steps := func(from ...string) []change.StepView {
		c := model.Change{Kind: model.ChangeShelve}
		for _, name := range from {
			c.Steps = append(c.Steps, model.Step{Kind: model.StepMove, From: in(name), To: in(name)})
		}
		return change.View(c)
	}
	for want, from := range map[string][]string{"inbox:auto/Fog": {"auto/Fog/CD1/1.flac", "auto/Fog/CD2/1.flac", "auto/Fog/x.txt"}, "inbox:auto": {"auto/Fog/1.flac", "auto/Fog 2/1.flac"},
		"inbox:auto/Box": {"auto/Box/Vol 1:/CD1/1.flac", "auto/Box/Vol 2:/CD1/1.flac"}, "inbox:auto/Vol 1:": {"auto/Vol 1:/CD1/1.flac", "auto/Vol 1:/CD2/1.flac"},
		"inbox:": {"auto/Fog/1.flac", "preview/Fog/1.flac"}} {
		if got := change.Digested(steps(from...)).Flows; len(got) != 1 || got[0].Source != want {
			t.Errorf("%v: %+v, want %s", from, got, want)
		}
	}
}

// Taking an import back puts its files in the trash and brings back the
// originals and what it replaced.
func TestReversal(t *testing.T) {
	c := model.Change{Kind: model.ChangeImport, Steps: []model.Step{
		{Kind: model.StepMove, From: lib("Fog/1.mp3"), To: trash("0/Fog/1.mp3")},
		{Kind: model.StepCopy, From: in("auto/Fog/1.flac"), To: lib("Fog/1.flac")},
		{Kind: model.StepMove, From: in("auto/Fog/1.flac"), To: trash("1/1.flac")},
	}}
	flows := ""
	for _, f := range change.Digested(change.Reversal(c)).Flows {
		flows += string(f.From) + ">" + string(f.To) + " " + f.Files[0] + "; "
	}
	if flows != "trash>inbox trash:1/1.flac; library>trash library:Fog/1.flac; trash>library trash:0/Fog/1.mp3; " {
		t.Error(flows)
	}
}
