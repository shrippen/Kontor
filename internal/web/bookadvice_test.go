package web_test

import (
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/services/bookcare"
	"kontor/internal/services/books"
	"kontor/internal/settings"
	"kontor/internal/testkit"
)

// tidy is a library whose owner follows an advice by hand.
type tidy struct {
	*testing.T
	root, away string // the library, and a place outside it
}

func (o tidy) at(name string) string {
	if rest, gone := strings.CutPrefix(name, "../"); gone {
		return filepath.Join(o.away, rest)
	}
	return filepath.Join(o.root, name)
}

// file writes a file: audio of an album and an author, "Fog|Ann", or any other.
func (o tidy) file(name, tags string) {
	o.Helper()
	if to, link := strings.CutPrefix(tags, "->"); link {
		o.must(os.Symlink(o.at(to), o.at(name)))
		return
	}
	album, author, sounds := strings.Cut(tags, "|")
	if !sounds {
		o.must(os.MkdirAll(filepath.Dir(o.at(name)), 0o755))
		o.must(os.WriteFile(o.at(name), []byte(tags), 0o644))
		return
	}
	set := model.Tags{}
	if album != "" {
		set["ALBUM"] = []string{album}
	}
	if author != "" {
		set["ARTIST"] = []string{author}
	}
	testkit.Audio(o.T, o.at(name), set)
}

// move takes a file or folder to a place where nothing is yet.
func (o tidy) move(from, to string) {
	o.Helper()
	if _, err := os.Lstat(o.at(to)); err == nil {
		o.Fatalf("%s is there already", to)
	}
	o.must(os.MkdirAll(filepath.Dir(o.at(to)), 0o755))
	o.must(os.Rename(o.at(from), o.at(to)))
}

func (o tidy) must(err error) {
	o.Helper()
	if err != nil {
		o.Fatal(err)
	}
}

// count is how many files are left, wherever they lie.
func (o tidy) count() (n int) {
	for _, dir := range []string{o.root, o.away} {
		o.must(filepath.WalkDir(dir, func(_ string, entry fs.DirEntry, err error) error {
			if err == nil && !entry.IsDir() {
				n++
			}
			return err
		}))
	}
	return n
}

// advice is a library with a book that is left out, what the page says of it, and
// what the owner does then.
type advice struct {
	files map[string]string
	says  []string
	do    func(tidy)
	// moves are the books that can be moved then; stays the reason one still has,
	// where the page says that Kontor cannot do it.
	moves []string
	stays string
}

const (
	partsJoin = "den ersten Teil mit allem darin als Unterordner CD1"
	partsStay = "Ist einer eine m4b, lass sie, wie sie sind"
	never     = "Teile eines Buchs, etwa Teil 1 und Teil 2, sind kein Doppel"
)

var advices = map[string]advice{
	"a file not in UTF-8": {
		files: map[string]string{"Ann/x/1.mp3": "Fog|Ann", "Ann/x/K\xe4se.pdf": "x"},
		says:  []string{"Ein Name ist nicht in UTF-8", "Benenne den Ordner oder die Datei um"},
		do:    func(o tidy) { o.move("Ann/x/K\xe4se.pdf", "Ann/x/K\u00e4se.pdf") }, moves: []string{"Ann/x"}},
	"author": {files: map[string]string{"Ann/x/1.mp3": "Fog|"}, says: []string{"als Künstler (ARTIST)"},
		do: func(o tidy) { o.file("Ann/x/1.mp3", "Fog|Ann") }, moves: []string{"Ann/x"}},
	"place": {files: map[string]string{"Ann/x/1.mp3": "|Ann"}, says: []string{"als Album (ALBUM)"},
		do: func(o tidy) { o.file("Ann/x/1.mp3", "Fog|Ann") }, moves: []string{"Ann/x"}},
	"unread": {files: map[string]string{"Ann/x/1.mp3": "Fog|Ann", "Ann/x/2.m4a": "broken"}, says: []string{"aus einer Sicherung", "hebe die alte auf"},
		do: func(o tidy) { o.move("Ann/x/2.m4a", "../2.m4a"); o.file("Ann/x/2.mp3", "Fog|Ann") }, moves: []string{"Ann/x"}},

	"taken, a copy": {files: map[string]string{"Ann/x/1.m4b": "Fog|Ann", "Ann/y/1.m4b": "Fog|Ann"}, says: []string{never, "Ist es sicher dasselbe doppelt", "Im Weg:"},
		do: func(o tidy) { o.move("Ann/x", "../x") }, moves: []string{"Ann/y"}},
	"taken, one title": {files: map[string]string{"Ann/x/1.m4b": "Fog|Ann", "Ann/y/1.m4b": "Fog|Ann"}, says: []string{"gib nur einem einen anderen (ALBUM)"},
		do: func(o tidy) { o.file("Ann/x/1.m4b", "Sea|Ann") }, moves: []string{"Ann/x", "Ann/y"}},
	"taken, parts": {files: map[string]string{"Ann/Nebel/Teil 1/1.mp3": "Fog|Ann", "Ann/Nebel/Teil 1/cover.txt": "one", "Ann/Nebel/Teil 2/1.mp3": "Fog|Ann"}, says: []string{never, partsJoin},
		do: func(o tidy) { o.move("Ann/Nebel/Teil 1", "Ann/new/CD1"); o.move("Ann/Nebel/Teil 2", "Ann/new/CD2") }, moves: []string{"Ann/new"}},
	"taken, parts in m4b": {files: map[string]string{"Ann/a/1.m4b": "Fog|Ann", "Ann/b/2.m4b": "Fog|Ann"}, says: []string{never, partsStay},
		do: func(tidy) {}, stays: "taken"},
	"taken, loose above": {files: map[string]string{"Ann/loose.m4b": "Sun|Ann", "Ann/x/1.m4b": "Fog|Ann", "Ann/y/1.m4b": "Sea|Ann"}, says: []string{`Im Weg: <a href="/hoerbuecher/Novels%20&amp;%20Plays/buch/Ann">Ann</a>`, "folge zuerst dem Rat dort", "in einen neuen, leeren Ordner"},
		do: func(o tidy) { o.move("Ann/loose.m4b", "Ann/new/loose.m4b") }, moves: []string{"Ann/new", "Ann/x", "Ann/y"}},
	"taken, offered itself": {files: map[string]string{"Ann/Fog/1.m4b": "Sea|Ann", "Ann/x/1.m4b": "Fog|Ann"}, says: []string{"Bietet Kontor es oben zum Verschieben an, verschiebe es zuerst"},
		do: func(o tidy) { o.move("Ann/Fog", "Ann/Sea") }, moves: []string{"Ann/x"}},
	"taken, swapped": {files: map[string]string{"Ann/Fog/1.m4b": "Sea|Ann", "Ann/Sea/1.m4b": "Fog|Ann"}, says: []string{"am Platz des anderen", "einen freien Namen"},
		do: func(o tidy) { o.move("Ann/Fog", "Ann/free") }, moves: []string{"Ann/Sea"}},

	"parts": {files: map[string]string{"Ann/a/1.mp3": "Fog Teil 1|Ann", "Ann/b/1.mp3": "Fog Teil 2|Ann"}, says: []string{"Nimm keinen Teil heraus", partsJoin, "denselben Titel (ALBUM)"},
		do: func(o tidy) {
			o.move("Ann/a", "Ann/new/CD1")
			o.move("Ann/b", "Ann/new/CD2")
			o.file("Ann/new/CD1/1.mp3", "Fog|Ann")
			o.file("Ann/new/CD2/1.mp3", "Fog|Ann")
		}, moves: []string{"Ann/new"}},
	"parts with discs": {files: map[string]string{"Ann/a/CD1/1.mp3": "Fog Teil 1|Ann", "Ann/a/CD2/1.mp3": "Fog Teil 1|Ann", "Ann/b/1.mp3": "Fog Teil 2|Ann"}, says: []string{"zähle ihre Nummern fort"},
		do: func(o tidy) {
			o.move("Ann/a", "Ann/new")
			o.move("Ann/b", "Ann/new/CD3")
			for _, disc := range []string{"CD1", "CD2", "CD3"} {
				o.file("Ann/new/"+disc+"/1.mp3", "Fog|Ann")
			}
		}, moves: []string{"Ann/new"}},
	"parts in m4b": {files: map[string]string{"Ann/a/1.m4b": "Fog Teil 1|Ann", "Ann/b/2.m4b": "Fog Teil 2|Ann"}, says: []string{"Nimm keinen Teil heraus", partsStay},
		do: func(tidy) {}, stays: "parts"},
	"parts, books": {files: map[string]string{"Ann/a/1.m4b": "Fog Teil 1|Ann", "Ann/b/2.m4b": "Fog Teil 2|Ann"}, says: []string{"Sind es eigene Bücher"},
		do: func(o tidy) { o.file("Ann/b/2.m4b", "Sea|Ann") }, moves: []string{"Ann/a", "Ann/b"}},

	"several, parts": {files: map[string]string{"Ann/x/1.m4b": "Fog|Ann", "Ann/x/2.m4b": "Fog|Ann"}, says: []string{never, "auch mehrere m4b, lass alles, wie es ist"},
		do: func(tidy) {}, stays: "several"},
	"several, two books": {files: map[string]string{"Ann/x/1.m4b": "Fog|Ann", "Ann/x/2.mp3": "Sea|Ann"}, says: []string{"lege sie in einen eigenen, neuen Ordner"},
		do: func(o tidy) { o.move("Ann/x/2.mp3", "Ann/new/2.mp3") }, moves: []string{"Ann/new", "Ann/x"}},
	"several, whole": {files: map[string]string{"Ann/x/1.m4b": "Fog|Ann", "Ann/x/2.mp3": "Fog|Ann"}, says: []string{"Nur wenn die m4b sicher das ganze Buch enthält"},
		do: func(o tidy) { o.move("Ann/x/2.mp3", "../2.mp3") }, moves: []string{"Ann/x"}},

	"holds": {files: map[string]string{"Ann/j/CD1/1.mp3": "Fog|Ann", "Ann/j/CD2/1.mp3": "Fog|Ann", "Ann/j/desc.txt": "of Fog", "Ann/j/In/1.m4b": "Sea|Ann"}, says: []string{"seine Unterordner CD1, CD2"},
		do: func(o tidy) {
			for _, name := range []string{"CD1", "CD2", "desc.txt"} {
				o.move("Ann/j/"+name, "Ann/new/"+name)
			}
		}, moves: []string{"Ann/j/In", "Ann/new"}},
	"holds its place": {files: map[string]string{"Cid/1.m4b": "Deep|Cid"}, says: []string{"oder der Soll-Ordner läge darin"},
		do: func(o tidy) { o.move("Cid/1.m4b", "Cid/new/1.m4b") }, moves: []string{"Cid/new"}},

	"beside, its own": {files: map[string]string{"Ann/Nebel/Audio/1.m4b": "Fog|Ann", "Ann/Nebel/cover.jpg": "x"}, says: []string{"lege sie in Ann/Nebel/Audio"},
		do: func(o tidy) { o.move("Ann/Nebel/cover.jpg", "Ann/Nebel/Audio/cover.jpg") }, moves: []string{"Ann/Nebel/Audio"}},
	"beside, of none": {files: map[string]string{"Ann/x/1.m4b": "Fog|Ann", "Ann/map.pdf": "x"}, says: []string{"außerhalb von Ann,"},
		do: func(o tidy) { o.move("Ann/map.pdf", "../map.pdf") }, moves: []string{"Ann/x"}},
	"beside, the author": {files: map[string]string{"Lee, Ann/x/1.m4b": "Fog|Ann", "Lee, Ann/me.jpg": "x"}, says: []string{"nenne es author.jpg"},
		do: func(o tidy) { o.move("Lee, Ann/me.jpg", "Lee, Ann/author.jpg") }, moves: []string{"Lee, Ann/x"}},
	"beside, audio": {files: map[string]string{"Ann/x/1.m4b": "Fog|Ann", "Ann/.old/1.mp3": "Sea|Ann"}, says: []string{"oder ein fehlender Teil", "nicht mit einem Punkt beginnt"},
		do: func(o tidy) { o.move("Ann/.old/1.mp3", "Ann/new/1.mp3") }, moves: []string{"Ann/new", "Ann/x"}},
	"full": {files: map[string]string{"x/1.m4b": "Fog|Ann", "Ann/Fog/map.pdf": "x"}, says: []string{"aber lösche nichts", "<code>Ann/Fog/map.pdf</code></li>"},
		do: func(o tidy) { o.move("Ann/Fog/map.pdf", "../map.pdf") }, moves: []string{"x"}},
	"full, its cover": {files: map[string]string{"x/1.m4b": "Fog|Ann", "Ann/Fog/cover.jpg": "x"}, says: []string{"Audiodateien lege in einen eigenen, neuen Ordner", "lege in seinen Ordner", "<code>Ann/Fog/cover.jpg</code>"},
		do: func(o tidy) { o.move("Ann/Fog/cover.jpg", "x/cover.jpg") }, moves: []string{"x"}},
	"full, the book in it": {files: map[string]string{"Ann/Fog/Audio/1.m4b": "Fog|Ann", "Ann/Fog/.DS_Store": "x"}, says: []string{"Den Rest lege an einen Ort außerhalb", "<code>Ann/Fog/.DS_Store</code> (versteckt). Der Ordner Ann/Fog/Audio ist dein Buch: Lass ihn"},
		do: func(o tidy) { o.move("Ann/Fog/.DS_Store", "../.DS_Store") }, moves: []string{"Ann/Fog/Audio"}},
	"full, only of a system": {files: map[string]string{"x/1.m4b": "Fog|Ann", "Ann/Fog/@eaDir/1.jpg": "x"}, says: []string{"<code>Ann/Fog/@eaDir/1.jpg</code>"},
		do: func(o tidy) { o.move("Ann/Fog/@eaDir/1.jpg", "../1.jpg") }, moves: []string{"x"}},
	"way, a file": {files: map[string]string{"x/1.m4b": "Fog|Ann", "Ann": "x"}, says: []string{"einen anderen Namen", "<code>Ann</code>"},
		do: func(o tidy) { o.move("Ann", "Ann.txt") }, moves: []string{"x"}},
	"way, a link to books": {files: map[string]string{"x/1.m4b": "Fog|Ann", "../more/Sea/1.m4b": "Sea|Ann", "Ann": "->../more"}, says: []string{"lass alles, wie es ist", "<code>Ann</code>"},
		do: func(tidy) {}, stays: "way"},
}

// clumsy is what the owner makes of the same advice who reads it in haste. He may
// have to go on, but every book is still told of.
var clumsy = map[string]advice{
	"parts thrown together": {files: map[string]string{"Ann/a/1.mp3": "Fog|Ann", "Ann/b/1.mp3": "Fog|Ann"}, says: []string{"Ersetze nie eine Datei", "benenne vorher um"},
		do: func(o tidy) { o.move("Ann/a/1.mp3", "Ann/new/1.mp3"); o.move("Ann/b/1.mp3", "Ann/new/1 (2).mp3") }, moves: []string{"Ann/new"}},
	"one part into the other": {files: map[string]string{"Ann/a/1.mp3": "Fog|Ann", "Ann/b/1.mp3": "Fog|Ann"}, says: []string{"als Unterordner CD1"},
		do: func(o tidy) { o.move("Ann/b", "Ann/a/CD2") }, moves: []string{"Ann/a"}},
	"parts in m4b after all": {files: map[string]string{"Ann/a/1.m4b": "Fog Teil 1|Ann", "Ann/b/1.m4b": "Fog Teil 2|Ann"}, says: []string{partsStay},
		do: func(o tidy) { o.move("Ann/a", "Ann/new/CD1"); o.move("Ann/b", "Ann/new/CD2") }, stays: "several"},
	"parts, a title forgotten": {files: map[string]string{"Ann/a/1.mp3": "Fog Teil 1|Ann", "Ann/b/1.mp3": "Fog Teil 2|Ann"}, says: []string{"Gib allen Dateien denselben Titel"},
		do: func(o tidy) { o.move("Ann/a", "Ann/new/CD1"); o.move("Ann/b", "Ann/new/CD2") }, moves: []string{"Ann/new"}}, // the run says "mixed"
	"both of a pair renamed": {files: map[string]string{"Ann/Fog/1.m4b": "Sea|Ann", "Ann/Sea/1.m4b": "Fog|Ann"}, says: []string{"nur dem Ordner des einen"},
		do: func(o tidy) { o.move("Ann/Fog", "Ann/f"); o.move("Ann/Sea", "Ann/s") }, moves: []string{"Ann/f", "Ann/s"}},
	"others of two books": {files: map[string]string{"Ann/x/1.m4b": "Fog|Ann", "Ann/x/2.m4b": "Sea|Ann", "Ann/x/3.m4b": "Sun|Ann"}, says: []string{"in einen eigenen, neuen Ordner"},
		do: func(o tidy) { o.move("Ann/x/2.m4b", "Ann/new/2.m4b"); o.move("Ann/x/3.m4b", "Ann/new/3.m4b") }, moves: []string{"Ann/x"}, stays: "several"},
	"the inner book too": {files: map[string]string{"Ann/j/1.m4b": "Fog|Ann", "Ann/j/In/1.m4b": "Sea|Ann"}, says: []string{"Die Ordner der anderen Bücher lässt du liegen"},
		do: func(o tidy) { o.move("Ann/j", "Ann/new") }, moves: []string{"Ann/new/In"}, stays: "holds"},
	"the old file beside the new": {files: map[string]string{"Ann/x/1.mp3": "Fog|Ann", "Ann/x/2.m4a": "broken"}, says: []string{"hebe die alte auf"},
		do: func(o tidy) { o.file("Ann/x/2.mp3", "Fog|Ann") }, stays: "unread"},
	"a file into the wrong book": {files: map[string]string{"Ann/x/1.m4b": "Fog|Ann", "Ann/y/1.m4b": "Sea|Ann", "Ann/.old/1.mp3": "Sun|Ann"}, says: []string{"Lege sie nie in den Ordner eines anderen Buchs"},
		do: func(o tidy) { o.move("Ann/.old/1.mp3", "Ann/x/1.mp3") }, moves: []string{"Ann/y"}, stays: "several"},
}

// Who does what the page says loses no file, and gets on: the book can be moved
// then, or the page has said that it stays.
func TestAdvice(t *testing.T) {
	all := maps.Clone(advices)
	maps.Copy(all, clumsy)
	for name, c := range all {
		t.Run(name, func(t *testing.T) {
			server, service, _, root := fixing(t, nil)
			o := tidy{t, root, t.TempDir()}
			for _, file := range slices.Sorted(maps.Keys(c.files)) {
				o.file(file, c.files[file])
			}
			o.file("Zoe/z/1.m4b", "Zed|Zoe") // else there may be no list
			c.moves = slices.Sorted(slices.Values(append(c.moves, "Zoe/z")))
			c.follow(o, service, func(want ...string) url.Values { return picked(folderList(t, server, want...)) })
		})
	}
}

func (c advice) follow(o tidy, service *books.Service, list func(want ...string) url.Values) {
	o.Helper()
	scan := func() {
		_, err := service.Scan(o.Context(), "Novels & Plays", func(look func() error) error { return look() })
		o.must(err)
	}
	scan()
	before := o.count()
	if offered := folders(list(c.says...)); c.stays == "" && slices.Equal(offered, c.moves) {
		o.Fatalf("%q are offered already", offered)
	}

	c.do(o)
	scan()
	if now := o.count(); now < before {
		o.Errorf("%d files, there were %d", now, before)
	}
	if got := folders(list()); !slices.Equal(got, c.moves) {
		o.Errorf("%q can be moved, want %q", got, c.moves)
	}
	if now, err := careOf(o, service).Folders("Novels & Plays"); err != nil || (c.stays != "") != slices.ContainsFunc(now.Left, func(one bookcare.FixSkip) bool { return string(one.Why) == c.stays }) {
		o.Errorf("%+v %v, want %q", now.Left, err, c.stays)
	}
}

func folders(form url.Values) (out []string) {
	for _, value := range form["buch"] {
		_, folder, _ := strings.Cut(value, ":")
		out = append(out, folder)
	}
	return out
}

// What only a run sees is told after it: in the box by book and reason, the advice
// in the list, until the owner has followed it.
func TestAdviceLate(t *testing.T) {
	for name, c := range map[string]struct {
		short string
		advice
	}{
		"mixed, two books": {short: "Die Dateien nennen verschiedene Alben", advice: advice{files: map[string]string{"Ann/x/1.mp3": "Fog|Ann", "Ann/x/2.mp3": "Sea|Ann"},
			says: []string{"lege jedes in einen eigenen, neuen Ordner"}, do: func(o tidy) { o.move("Ann/x/2.mp3", "Ann/new/2.mp3") }, moves: []string{"Ann/new", "Ann/x"}}},
		"mixed, one book": {short: "Die Dateien nennen verschiedene Alben", advice: advice{files: map[string]string{"Ann/x/1.mp3": "One|Ann", "Ann/x/2.mp3": "Two|Ann"},
			says: []string{"dasselbe Album und denselben Künstler"}, do: func(o tidy) { o.file("Ann/x/1.mp3", "Fog|Ann"); o.file("Ann/x/2.mp3", "Fog|Ann") }, moves: []string{"Ann/x"}}},
		"link": {short: "Eine Datei ist eine Verknüpfung", advice: advice{files: map[string]string{"Ann/x/1.mp3": "Fog|Ann", "../map.pdf": "a map", "Ann/x/map.pdf": "->../map.pdf"},
			says: []string{"nimm nur die Verknüpfung heraus"}, do: func(o tidy) { o.must(os.Remove(o.at("Ann/x/map.pdf"))); o.file("Ann/x/map.pdf", "a map") }, moves: []string{"Ann/x"}}},
	} {
		t.Run(name, func(t *testing.T) {
			server, service, begin, root := fixing(t, nil)
			begin()
			o := tidy{t, root, t.TempDir()}
			for _, file := range slices.Sorted(maps.Keys(c.files)) {
				o.file(file, c.files[file])
			}
			scan := func() {
				_, err := service.Scan(t.Context(), "Novels & Plays", func(look func() error) error { return look() })
				o.must(err)
			}
			scan()
			if _, to := postLocation(t, server, fixPage+"/verschieben", picked(folderList(t, server))); strings.Contains(to, "grund") {
				t.Fatal(to)
			}
			careOf(t, service).AwaitFix(t.Context(), "Novels & Plays")
			box, list, _ := strings.Cut(folderList(t, server, c.short, "0 von 1"), `id="liste"`)
			if strings.Contains(box, c.says[0]) || !strings.Contains(box, c.short) || !strings.Contains(list, c.says[0]) {
				t.Error("the advice belongs in the list, the reason in the box")
			}

			c.do(o)
			scan()
			body := folderList(t, server, c.short)
			if got := folders(picked(body)); !slices.Equal(got, c.moves) || strings.Contains(body, c.says[0]) {
				t.Errorf("%q can be moved, want %q, or the old advice is still there", got, c.moves)
			}
		})
	}
}

// A page does not wait for the look: it says so, offers nothing, and has a button
// to look again.
func TestLookPage(t *testing.T) {
	server, service, _, root := fixing(t, nil)
	o := tidy{t, root, t.TempDir()}
	o.file("Ann/Nebel/Audio/1.m4b", "Fog|Ann")
	o.file("Ann/Nebel/cover.jpg", "x")
	if _, err := service.Scan(t.Context(), "Novels & Plays", func(look func() error) error { return look() }); err != nil {
		t.Fatal(err)
	}
	folderList(t, server, "Noch einmal nachsehen", "<code>Ann/Nebel/cover.jpg</code>")

	o.move("Ann/Nebel/cover.jpg", "Ann/Nebel/Audio/cover.jpg")
	if status, to := postLocation(t, server, fixPage+"/nachsehen", url.Values{}); status != 303 || to != fixPage+"?art=book.folder#liste" {
		t.Error(status, to)
	}
	if got := folders(picked(folderList(t, server))); !slices.Equal(got, []string{"Ann/Nebel/Audio"}) {
		t.Errorf("%q", got)
	}
	says(t, server, fixPage+"/nachsehen", `"running":false`)
}

// idle waits until nobody looks around the books: the page does not wait for a look
// that has none to offer.
func idle(t *testing.T, service *books.Service) {
	t.Helper()
	for {
		if running, err := careOf(t, service).Looking("Novels & Plays"); err != nil {
			t.Fatal(err)
		} else if !running {
			return
		}
		time.Sleep(time.Millisecond)
	}
}

// A rule that puts the books of a series into the folder of the one that is called
// like the series: the page names the rule and the tags, and either helps.
func TestAdviceRule(t *testing.T) {
	inSeries := func() *paths.Rules {
		out, err := paths.NewBooks(settings.Paths{Rules: []settings.PathRule{{When: map[string]string{"inseries": "1"}, Path: "$author/$series/$title/$title"}, {Path: "$author/$title/$title"}}})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	for name, do := range map[string]func(o tidy, rules *paths.Rules){
		"the tags": func(o tidy, _ *paths.Rules) { o.file("Ann/x/1.m4b", "Fog|Ann") },
		"the rule": func(_ tidy, rules *paths.Rules) { *rules = *bookRules() },
	} {
		t.Run(name, func(t *testing.T) {
			rules := inSeries()
			server, service, _, root := fixingBy(t, nil, rules)
			o := tidy{t, root, t.TempDir()}
			o.file("Ann/Saga/1.m4b", "Saga|Ann")
			testkit.Audio(t, o.at("Ann/x/1.m4b"), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}, "SERIES": {"Saga"}})
			c := advice{says: []string{"Legt die Pfadregel ein Buch in den Ordner eines anderen", "Ann/Saga/Fog. Im Weg: "}, do: func(o tidy) { idle(t, service); do(o, rules) }, moves: []string{"Ann/x"}}
			c.follow(o, service, func(want ...string) url.Values { return picked(folderList(t, server, want...)) })
		})
	}
}

// Kontor may not look into a folder: with the right to, all goes on. Not for root,
// who needs no right; "unshare -U" makes one who does.
func TestAdviceShut(t *testing.T) {
	server, service, _, root := fixing(t, nil)
	o := tidy{t, root, t.TempDir()}
	o.file("Ann/Nebel/Audio/1.m4b", "Fog|Ann")
	o.file("Ann/Nebel/Text/x.pdf", "x")
	_, err := service.Scan(t.Context(), "Novels & Plays", func(look func() error) error { return look() })
	o.must(err)
	files, shut := o.count(), o.at("Ann/Nebel/Text")
	t.Cleanup(func() { _ = os.Chmod(shut, 0o755) }) // so that the test can be cleared away
	o.must(os.Chmod(shut, 0))
	if _, err := os.ReadDir(shut); err == nil {
		t.Skip("this user opens everything")
	}

	again := func(want ...string) []string {
		if status, _ := postLocation(t, server, fixPage+"/nachsehen", url.Values{}); status != 303 {
			t.Error(status)
		}
		return folders(picked(folderList(t, server, want...)))
	}
	if got := again("Lass sie, wo sie sind", "<code>Ann/Nebel/Text</code>"); got != nil {
		t.Errorf("%q", got)
	}

	// Then what lies in there is told, and that done, the book can be moved.
	o.must(os.Chmod(shut, 0o755))
	if got := again("<code>Ann/Nebel/Text/x.pdf</code>"); got != nil {
		t.Errorf("%q", got)
	}
	o.move("Ann/Nebel/Text", "Ann/Nebel/Audio/Text")
	if got := again(); !slices.Equal(got, []string{"Ann/Nebel/Audio"}) || o.count() != files {
		t.Errorf("%q", got)
	}
}

// The names are not in UTF-8, of the folder or of a file in it: renamed, the book
// can be moved. So it is where only the case of letters was wrong, by way of
// another name.
func TestAdviceNames(t *testing.T) {
	t.Run("folder", func(t *testing.T) {
		server, service, _, root := fixing(t, nil)
		o := tidy{t, root, t.TempDir()}
		o.file("new/1.m4b", "Fog|Ann") // TagLib writes to no other name but in UTF-8
		if err := os.Rename(o.at("new"), o.at("M\xfcller")); err != nil {
			t.Skip("the file system wants UTF-8")
		}
		o.file("Zoe/z/1.m4b", "Zed|Zoe")
		c := advice{says: []string{"Ein Name ist nicht in UTF-8", "Benenne den Ordner oder die Datei um"}, do: func(o tidy) { o.move("M\xfcller", "M\u00fcller") }, moves: []string{"M\u00fcller", "Zoe/z"}}
		c.follow(o, service, func(want ...string) url.Values { return picked(folderList(t, server, want...)) })
	})
	t.Run("case", func(t *testing.T) {
		_, service, _, root := fixing(t, nil)
		o := tidy{t, root, t.TempDir()}
		o.file("ann/Fog/1.m4b", "Fog|Ann")
		o.move("ann", "other")
		o.move("other", "Ann")
		_, err := service.Scan(t.Context(), "Novels & Plays", func(look func() error) error { return look() })
		o.must(err)
		if now, err := careOf(t, service).Folders("Novels & Plays"); err != nil || len(now.Fixes)+len(now.Left) != 0 {
			t.Errorf("%+v %v", now, err)
		}
	})
}
