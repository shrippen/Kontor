package web_test

import (
	"database/sql"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

func at(root model.Root, rel string) model.Place { return model.Place{Root: root, Rel: rel} }

// logged stores a change of a library as it is.
func logged(t *testing.T, d *sql.DB, c model.Change) int64 {
	t.Helper()
	if c.Created.IsZero() {
		c.Created = time.Now()
	}
	id, err := repos.NewChanges(d).Of(c.Library).Add(c)
	if err == nil && c.Note != "" {
		err = repos.NewChanges(d).SetState(id, c.State, c.Note)
	}
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// historyOn serves the history of d and lets it take changes back.
func historyOn(t *testing.T, d *sql.DB) *httptest.Server {
	t.Helper()
	folders := testkit.Folders(t)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	libraries[in]["Novels"] = libraries[in][model.MusicLibrary] // nothing is taken back here
	watching(t, in)
	until(t, queues[in].Serving)
	return server
}

// open is what a page shows without unfolding anything.
func open(body string) string {
	_, body, _ = strings.Cut(body, "<main")
	var out strings.Builder
	depth := 0
	for len(body) > 0 {
		start, end := strings.Index(body, "<details"), strings.Index(body, "</details>")
		switch {
		case end < 0:
			out.WriteString(body)
			return out.String()
		case start >= 0 && start < end:
			if depth == 0 {
				_, summary, _ := strings.Cut(body[start:], "<summary>")
				summary, _, _ = strings.Cut(summary, "</summary>")
				out.WriteString(body[:start] + summary)
			}
			depth++
			body = body[start+len("<details"):]
		default:
			if depth--; depth == 0 {
				out.WriteString(" ")
			}
			body = body[end+len("</details>"):]
		}
	}
	return out.String()
}

var titleTag = regexp.MustCompile(`<h1 class="page-title">([^<]*)</h1>`)

func pageTitle(body string) string {
	if m := titleTag.FindStringSubmatch(body); m != nil {
		return html.UnescapeString(m[1])
	}
	return ""
}

// imported is an import of two tracks whose genres differed.
func imported() model.Change {
	c := model.Change{Kind: model.ChangeImport, Title: "fog", Folder: "Ann/Fog"}
	for i, genre := range []string{"Folk", "Rock"} {
		name := fmt.Sprintf("%d.flac", i+1)
		c.Steps = append(c.Steps, model.Step{Kind: model.StepCopy, From: at(model.RootInbox, "auto/fog/"+name), To: at(model.RootLibrary, "Ann/Fog/0"+name),
			Before: model.Tags{"GENRE": {genre}, "TITLE": {"old " + name}},
			After:  model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "GENRE": {"Indie"}, "TITLE": {"new " + name}, "MUSICBRAINZ_ALBUMID": {"11111111"}, "LABEL": {"Sea Records"}}})
	}
	return plan.Clear(c, "auto/fog", time.Now())
}

// kinds are one change of each kind, and how each is told when it is done and
// as the wish it was.
func kinds() map[string]struct {
	change             model.Change
	done, wish, joined string
} {
	shelve := func(to ...model.Place) model.Change {
		c := model.Change{Kind: model.ChangeShelve, Title: "auto/Fog", Folder: "auto/Fog"}
		for i, place := range to {
			name := fmt.Sprintf("/%d.flac", i)
			c.Steps = append(c.Steps, model.Step{Kind: model.StepMove, From: at(model.RootInbox, "auto/Fog"+name), To: at(place.Root, place.Rel+name)})
		}
		return c
	}
	edit := func(tag string) model.Change {
		return model.Change{Kind: model.ChangeEdit, Title: "Fog – Ann", Folder: "Ann/Fog", Steps: []model.Step{
			{Kind: model.StepMove, From: at(model.RootLibrary, "Ann/Fog/1.flac"), To: at(model.RootTrash, "x/1.flac")},
			{Kind: model.StepCopy, From: at(model.RootTrash, "x/1.flac"), To: at(model.RootLibrary, "Ann/Fog/1.flac"), Before: model.Tags{tag: {"a"}}, After: model.Tags{tag: {"b"}}}}}
	}
	cover := model.Change{Kind: model.ChangeEdit, Title: "Fog – Ann", Folder: "Ann/Fog", Steps: []model.Step{
		{Kind: model.StepWrite, From: at(model.RootLibrary, "Ann/Fog/cover.jpg"), To: at(model.RootLibrary, "Ann/Fog/cover.jpg")}}}
	joins := imported()
	joins.Joins = []string{"3.flac"}
	book := model.Change{Kind: model.ChangeImport, Library: "Novels", Title: "Sea", Folder: "Bob/Sea"}
	text := model.Change{Kind: model.ChangeText, Library: "Novels", Title: "Sea", Folder: "Bob/Sea"}
	move := model.Change{Kind: model.ChangeMove, Library: "Novels", Title: "Sea", Folder: "Bob/Sea", Replaces: "Bob/x", Steps: []model.Step{
		{Kind: model.StepMove, From: at(model.RootLibrary, "Bob/x/1.m4b"), To: at(model.RootLibrary, "Bob/Sea/1.m4b")}}}

	return map[string]struct {
		change             model.Change
		done, wish, joined string
	}{
		"album":  {change: imported(), done: "Fog eingelagert", wish: "Fog einlagern"},
		"tracks": {change: joins, done: "Fog ergänzt", wish: "Fog ergänzen"},
		"lane":   {change: shelve(at(model.RootInbox, "preview/Fog")), done: "Fog nach „preview“ verschoben", wish: "Fog nach „preview“ verschieben"},
		"trash":  {change: shelve(at(model.RootTrash, "1/auto/Fog")), done: "Fog in den Papierkorb gelegt", wish: "Fog in den Papierkorb legen"},
		"split":  {change: shelve(at(model.RootInbox, "auto/Fog - A"), at(model.RootInbox, "auto/Fog - B")), done: "Fog geteilt", wish: "Fog teilen"},
		"tags":   {change: edit("GENRE"), done: "Tags von Fog geändert", wish: "Tags von Fog ändern"},
		"words":  {change: edit("LYRICS"), done: "Liedtexte von Fog geändert", wish: "Liedtexte von Fog ändern"},
		"cover":  {change: cover, done: "Cover von Fog geändert", wish: "Cover von Fog ändern"},
		"book":   {change: book, done: "Sea eingelagert", wish: "Sea einlagern"},
		"text":   {change: text, done: "Text von Sea neu gespeichert", wish: "Text von Sea neu speichern"},
		"move":   {change: move, done: "Sea verschoben", wish: "Sea verschieben"},
	}
}

// The title of a change says what happened to what. It speaks of the past only
// when the change is done; the list has a pill for all else, and only then.
func TestChangeTitles(t *testing.T) {
	d := testkit.Database(t)
	if err := repos.NewAlbums(d).Put([]model.Entry{{Album: model.Album{Folder: "Ann/Fog", Title: "Fog", Artist: "Ann"}}}); err != nil {
		t.Fatal(err)
	}
	states := map[model.ChangeState]string{model.StateApplied: "", model.StatePlanned: "Geplant: ", model.StateRunning: "Läuft: ", model.StateReverting: "Wird zurückgenommen: ",
		model.StateUndone: "Zurückgenommen: ", model.StateFailed: "Gescheitert: ", model.StateStuck: "Hängt: "}
	type told struct {
		id                 int64
		title, line, state string
	}
	var all []told
	for _, kind := range kinds() {
		for state, before := range states {
			c := kind.change
			c.State = state
			one := told{logged(t, d, c), before + kind.wish, kind.wish, string(state)}
			undo := plan.Reverse(c)
			undo.Library, undo.Undoes, undo.State = c.Library, one.id, state
			back := told{logged(t, d, undo), before + "„" + kind.wish + "“ rückgängig machen", "„" + kind.wish + "“ rückgängig machen", string(state)}
			if state == model.StateApplied {
				one.title, one.line = kind.done, kind.done
				back.title = "„" + kind.wish + "“ rückgängig gemacht"
				back.line = back.title
			}
			all = append(all, one, back)
		}
	}
	server := historyOn(t, d)

	list := ""
	for page := 1; page <= 4; page++ {
		_, body := get(t, server, fmt.Sprint("/verlauf?seite=", page), "de")
		list += body
	}
	for _, one := range all {
		if code, body := get(t, server, fmt.Sprint("/verlauf/", one.id), "de"); code != http.StatusOK || pageTitle(body) != one.title {
			t.Errorf("%d: %q, want %q", code, pageTitle(body), one.title)
		}
		_, line, listed := strings.Cut(list, fmt.Sprintf(`<a href="/verlauf/%d">`, one.id))
		line, _, _ = strings.Cut(line, "</li>")
		switch {
		case one.state == string(model.StatePlanned):
			if listed {
				t.Errorf("a preview is listed: %s", one.line)
			}
		case !strings.HasPrefix(line, one.line+"</a>"):
			t.Errorf("the list says %.60q, want %q", line, one.line)
		case strings.Contains(line, `class="pill"`) != (one.state != string(model.StateApplied)):
			t.Errorf("%s, %s: wrong pill in %s", one.line, one.state, line)
		}
	}
}

// tellsSteps checks that a page names each file and tag of these steps.
func tellsSteps(t *testing.T, name, body string, steps []change.StepView) {
	t.Helper()
	plain := html.UnescapeString(regexp.MustCompile(`</?(ins|code)[^>]*>`).ReplaceAllString(body, ""))
	for _, step := range steps {
		var parts []string
		for _, place := range []string{step.From, step.To} {
			_, rel, _ := strings.Cut(place, ":")
			parts = append(parts, rel)
		}
		for _, tag := range step.Tags {
			parts = append(parts, tag.Name, tag.Was, tag.Will)
		}
		for _, part := range parts {
			if !strings.Contains(plain, part) {
				t.Errorf("%s: %q is nowhere", name, part)
			}
		}
	}
}

// Whatever a change does can be found on its page and on the question, folded
// or not. In the open are a different value each file had, what goes to the
// trash, why it failed, and the later change.
func TestNothingHidden(t *testing.T) {
	d := testkit.Database(t)
	c := imported()
	c.State, c.Note = model.StateApplied, "a <note>"
	for i := range 9 {
		name := fmt.Sprintf("%d.lrc", i)
		c.Steps = append(c.Steps, model.Step{Kind: model.StepCopy, From: at(model.RootInbox, "auto/fog/"+name), To: at(model.RootLibrary, "Ann/Fog/"+name)})
	}
	id := logged(t, d, c)
	server := historyOn(t, d)

	_, page := get(t, server, fmt.Sprint("/verlauf/", id), "de")
	_, asked := postBody(t, server, fmt.Sprint("/verlauf/", id, "/zuruecknehmen"), nil)
	for name, body := range map[string]string{"page": page, "question": asked} {
		tellsSteps(t, name, body, change.View(c))
		for _, want := range []string{">Folk <small>1 von 2 Dateien</small></span>", ">Rock <small>1 von 2 Dateien</small></span>", ">Indie</span>", "a &lt;note&gt;", "11 Dateien"} {
			if !strings.Contains(open(body), want) {
				t.Errorf("%s: %q is not in the open", name, want)
			}
		}
		if strings.Contains(open(body), "11111111") {
			t.Errorf("%s: an ID is in the open", name)
		}
	}
	// What the page calls after, the question has before: it goes again.
	if now := `<td class="was" data-label="Jetzt"><span class="tag-line">Indie</span>`; !strings.Contains(asked, now) {
		t.Errorf("the question does not say what goes: no %s", now)
	}
	// Eleven files go to the trash: five are named at once.
	if plain := open(asked); !strings.Contains(plain, "<code>Ann/Fog/8.lrc</code>") || !strings.Contains(plain, "und 6 weitere") || strings.Contains(plain, "<code>Ann/Fog/01.flac</code>") {
		t.Errorf("the files for the trash:\n%s", plain)
	}
}

// ran stores a run of moves and takes back one of them, among other changes.
func ran(t *testing.T, d *sql.DB, others int) {
	t.Helper()
	single := func() {
		for i := range others {
			logged(t, d, model.Change{Kind: model.ChangeImport, State: model.StateApplied, Title: fmt.Sprint("single ", i), Folder: "x"})
		}
	}
	states := []model.ChangeState{model.StateFailed, model.StateUndone, model.StateFailed}
	for i := range 48 {
		c := model.Change{Library: "Novels", Kind: model.ChangeMove, Run: 7, State: model.StateApplied, Title: fmt.Sprint("Book ", i), Folder: fmt.Sprint("new/", i), Replaces: fmt.Sprint("old/", i)}
		if i < len(states) {
			c.State = states[i]
		}
		id := logged(t, d, c)
		if c.State == model.StateUndone {
			logged(t, d, model.Change{Library: "Novels", Kind: model.ChangeUndo, State: model.StateApplied, Undoes: id, Title: c.Title, Folder: c.Folder, Replaces: c.Replaces})
		}
		if i == 20 {
			single()
		}
	}
	single()
}

// A run is one line, on one page only, with what does not stand; unfolded it
// names those first and leads to all.
func TestRunLine(t *testing.T) {
	d := testkit.Database(t)
	ran(t, d, 60)
	server := historyOn(t, d)

	var pages []string
	for page := 1; page <= 3; page++ {
		_, body := get(t, server, fmt.Sprint("/verlauf?seite=", page), "de")
		pages = append(pages, body)
	}
	const line = "45 Hörbücher verschoben"
	if strings.Count(strings.Join(pages, ""), line) != 1 || !strings.Contains(pages[1], line) {
		t.Fatal("the run is not one line of the second page")
	}
	_, item, _ := strings.Cut(pages[1], line)
	item, _, _ = strings.Cut(item, `<li><span class="cover-art`)
	for _, want := range []string{">2 gescheitert</span>", ">1 zurückgenommen</span>", "Book 0", "Book 1", "Book 2", "Book 47", "Alle 48 zeigen"} {
		if !strings.Contains(item, want) {
			t.Errorf("no %q in the line:\n%s", want, item)
		}
	}
	if strings.Index(item, "Book 2<") > strings.Index(item, "Book 47<") {
		t.Error("the failed ones are not first")
	}

	link := regexp.MustCompile(`href="([^"]*durchgang[^"]*)"`).FindStringSubmatch(item)
	if link == nil {
		t.Fatal("no link to all of the run")
	}
	_, all := get(t, server, html.UnescapeString(link[1]), "de")
	if got := strings.Count(all, "<li><span class=\"cover-art"); got != 48 || strings.Contains(all, "single") {
		t.Errorf("%d changes of the run", got)
	}
	if !strings.Contains(pages[2], "„Book 1 verschieben“ rückgängig gemacht") {
		t.Error("the single undo is not a line of its own")
	}
}

// The button for the whole run is in its line.
func TestRunLineBack(t *testing.T) {
	server, service, begin, _ := fixing(t, map[string]string{"Ann/A": "\xfc", "Ann/B": "\xe4"})
	begin()
	postLocation(t, server, fixPage+"/texte", picked(says(t, server, fixPage+"?art=book.desc")))
	service.AwaitFix(t.Context(), "Novels & Plays")
	says(t, server, "/verlauf", "Texte von 2 Hörbüchern neu gespeichert", "Alle dieses Durchgangs zurücknehmen (2)", `name="durchgang" value="1"`)

	form := url.Values{"durchgang": {"1"}, "confirm": {"1"}}
	postLocation(t, server, fixPage+"/zuruecknehmen", form)
	service.AwaitFix(t.Context(), "Novels & Plays")
	body := says(t, server, "/verlauf", "„Texte von Hörbüchern neu speichern“: 2 zurückgenommen", ">2 zurückgenommen</span>")
	if strings.Contains(body, "dieses Durchgangs") {
		t.Error("still a button")
	}
}

// Every question names the first five things and counts the others.
func TestQuestionNames(t *testing.T) {
	texts := map[string]string{}
	for i := range 8 {
		texts[fmt.Sprintf("Ann/B%d", i)] = "\xfc"
	}
	server, service, begin, _ := fixing(t, texts)
	begin()
	five := func(name, body string) {
		t.Helper()
		plain := open(body)
		for i := range 8 {
			if shown := strings.Contains(plain, fmt.Sprintf(">B%d</a>", i)); shown != (i < 5) && name != "run" || strings.Count(body, fmt.Sprintf(">B%d</a>", i)) != 1 {
				t.Errorf("%s: B%d shown %v", name, i, shown)
			}
		}
		if !strings.Contains(plain, "und 3 weitere") || strings.Count(plain, "</a></li>")+strings.Count(plain, "</code></li>") < 5 {
			t.Errorf("%s: %s", name, plain)
		}
	}

	form := picked(says(t, server, fixPage+"?art=book.desc"))
	form.Del("confirm")
	_, body := postBody(t, server, fixPage+"/texte", form)
	if pageTitle(body) != "Texte von 8 Büchern neu speichern?" {
		t.Error(pageTitle(body))
	}
	five("texts", body)
	form.Set("confirm", "1")
	postLocation(t, server, fixPage+"/texte", form)
	service.AwaitFix(t.Context(), "Novels & Plays")
	_, body = postBody(t, server, fixPage+"/zuruecknehmen", url.Values{"durchgang": {"1"}})
	five("run", body)
}

// The history stays quick with 20,000 changes, 5,000 of them in one run: its
// first page, a late one, that of the run and the question about a change.
func TestHistorySpeed(t *testing.T) {
	d := testkit.Database(t)
	for _, fill := range []string{
		`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 20000)
			INSERT INTO changes (id, library, kind, title, folder, replaces, state, created, run)
			SELECT i, iif(i % 4, '', 'Novels'), CASE WHEN i % 4 = 0 THEN 'move' WHEN i % 8 = 1 THEN 'shelve' ELSE 'import' END, 'Title ' || i, 'Artist/New ' || i, iif(i % 4, '', 'Artist/Old ' || i), iif(i % 40, 'applied', 'failed'), 1766000000 + i, iif(i % 4, 0, 3) FROM n`,
		`WITH RECURSIVE n(i) AS (SELECT 0 UNION ALL SELECT i + 1 FROM n WHERE i < 11)
			INSERT INTO steps (change_id, seq, kind, from_root, from_rel, from_sum, to_root, to_rel, before, after)
			SELECT id, i, 'copy', 'inbox', 'auto/' || id || '/' || i, '', 'library', folder || '/' || i, '{"GENRE":["Rock"]}', '{"GENRE":["Folk"],"ALBUM":["Fog"]}' FROM changes, n`,
	} {
		if _, err := d.Exec(fill); err != nil {
			t.Fatal(err)
		}
	}
	server := historyOn(t, d)
	timed(t, server, "/verlauf")
	timed(t, server, "/verlauf?seite=290")
	timed(t, server, "/verlauf?durchgang=3&bibliothek=Novels&seite=90")
	timed(t, server, "/verlauf/2")
	within(t, "the question", pageBudget, func() { postBody(t, server, "/verlauf/1/zuruecknehmen", nil) })
}
