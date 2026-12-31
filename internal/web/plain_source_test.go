package web

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"kontor/internal/i18n"
)

// neverShown are errors no page says by their words, by package or by package
// and function (or variable), each with why.
var neverShown = map[string]string{
	"cmd/kontor": "command line and start",
	"testkit":    "help for tests",

	// Drivers whose words no page gets.
	"drivers/beets":          "kontor beets",
	"drivers/lyrics":         "log: the source is left alone (lyrics.go, Run.Each)",
	"drivers/notify":         "log: a message that did not go",
	"drivers/oidc":           "the sign-in page says its own text (services/auth.ErrProvider)",
	"drivers/ticketmaster":   "log: the page of the concerts says which source failed and how",
	"drivers/ffmpeg.ErrBusy": "the player's request answers 503 (web/listen.go)",

	// Settings but those the pages of the rules read and save.
	"settings.Settings.check":             "start: kontor.yaml is refused",
	"settings.Settings.checkNavidrome":    "start",
	"settings.Settings.checkLibraries":    "start",
	"settings.checkReport":                "start",
	"settings.checkSources":               "start",
	"settings.checkAgain":                 "start",
	"settings.checkFolders":               "start",
	"settings.errAddress":                 "start",
	"settings.errLogin":                   "start",
	"settings.Settings.checkDatabaseCopy": "start; later only logged (cmd/kontor/mirror.go)",
	"settings.Settings.CheckCopy":         "start; later only logged (cmd/kontor/mirror.go)",
	"settings.Settings.checkBackup":       "start",
	"settings.Settings.apart":             "start",
	"settings.errSlow":                    "start and the log",
	"settings.resolved":                   "start and the log",
	"settings.Hours.UnmarshalText":        "start: not part of the rules",
	"settings.clock":                      "start: not part of the rules",
	"settings.MusicBrainz.check":          "start",
	"settings.errMusicBrainzURL":          "start",
	"settings.errWholePace":               "start",
	"settings.errPublicPace":              "start",
	"settings.errOIDCWhole":               "start",
	"settings.errOIDCIssuer":              "start",
	"settings.errOIDCURL":                 "start",
	"settings.PreferRelease.check":        "start",
	"settings.errProxy":                   "start",
	"settings.Proxy.UnmarshalText":        "start",
	"settings.ErrOutdated":                "the page of the rules says rules.edited (errors.Is)",
	"settings.Degrees.UnmarshalYAML":      "start",
	"settings.Concerts.check":             "start",

	// The database: copies are made in the log, restored by command.
	"db.ErrUnmarked": "log (cmd/kontor/mirror.go)",
	"db.Mirror":      "log (cmd/kontor/mirror.go)",
	"db.notedMarks":  "log (cmd/kontor/mirror.go)",
	"db.migrate":     "start",
	"db.ErrDamaged":  "kontor restore",
	"db.sound":       "kontor restore",

	"crypto.ErrWeak": "the page of the plugins says it by a state (fetch.KeyWeak)",

	// The page picks its own text by errors.Is.
	"services/auth.errShort":      "kontor password",
	"services/auth.ErrWrong":      "sign-in page (web/signin.go)",
	"services/auth.ErrNoPassword": "sign-in page (web/signin.go)",
	"services/auth.ErrThrottled":  "sign-in page (web/signin.go, oidc.go)",
	"services/auth.ErrNoProvider": "answered as no such page (web/oidc.go)",
	"services/auth.ErrAttempt":    "sign-in page (web/oidc.go)",
	"services/auth.ErrNotAllowed": "sign-in page (web/oidc.go)",
	"services/auth.ErrProvider":   "sign-in page (web/oidc.go)",
	"services/inbox.ErrNoName":    "upload (web/upload.go, uploadWhy)",
	"services/inbox.ErrBadName":   "upload (web/upload.go, uploadWhy)",
	"services/inbox.ErrNoMusic":   "upload (web/upload.go, uploadWhy)",
	"services/inbox.ErrOneZIP":    "upload (web/upload.go, uploadWhy)",
	"services/inbox.ErrNoRoom":    "upload (web/upload.go, uploadWhy)",
	"files/unzip.ErrDamaged":      "upload (web/upload.go, uploadWhy)",
	"files/unzip.ErrLocked":       "upload (web/upload.go, uploadWhy)",
	"files/unzip.ErrTooBig":       "upload (web/upload.go, uploadWhy)",
	"services/books.ErrSeen":      "form of the book (web/bookform.go)",
	"services/library.ErrNoEntry": "page of the comparison (web/compare.go)",
	"services/library.ErrUnread":  "page of the edit (web/edit.go)",
	"services/library.ErrRules":   "the pages of the rules say rules.wrong and its cause",
	"services/jobs.ErrCounting":   "pages of rules, spellings and runs say they still read",
	"repos.ErrReport":             "page of an album's origin (services/history/origin.go)",

	// Caught inside, or only logged.
	"services/albumcare.errInPlace": "caught: counted as unchanged",
	"services/library.errLater":     "caught by measureEach",
	"services/library.errUnfit":     "caught in compare.go",
	"services/library.errScanning":  "log (refresh.go)",
	"services/prepare.errResting":   "log, the import goes on without a cover",
	"services/volumes.errNoBooks":   "caught: the series is skipped",
	"services/books.errHeld":        "caught by the automatic import",
	"services/jobs.ErrLater":        "caught: the job waits",
	"services/jobs.errUnknown":      "log, the job is dropped",
	"files/apply.Writer.takeOver":   "log (folders.go)",
	"files/apply.Writer.setMode":    "log (folders.go)",

	// Adopting is a command.
	"services/change.Libraries.look": "kontor adopt",
	"services/change.Service.apart":  "kontor adopt",
	"services/change.sight.away":     "kontor adopt",
	"services/change.stillOpen":      "kontor adopt",

	// Faults of the program that cannot happen while it runs as built.
	"services/change.errForeign":     "each change goes to the service of its library (Libraries.Of)",
	"services/albumcare.errNoTasker": "cmd/kontor registers each kind of task",

	// Words the source does not spell out.
	"web.server.oidcStart": "net/http's Forbidden, said in TestPlainPages",
	"web.errNoMethod":      "net/http's words, said in TestPlainPages",
	"web.refuseForm":       "one of the constants of form.go, said in TestPlainPages",
}

// arrivesFrom is how the errors of a package begin when a page gets them.
var arrivesFrom = map[string]string{
	"drivers/acoustid":     "acoustid: ",
	"drivers/audible":      `audible search "x" "y": `,
	"drivers/audnexus":     `audnexus book "x": `,
	"drivers/coverart":     `cover "x": `,
	"drivers/deezer":       "deezer search: ",
	"drivers/discogs":      "discogs release 1: ",
	"drivers/lastfm":       "last.fm x: ",
	"drivers/listenbrainz": "listenbrainz: ",
	"drivers/navidrome":    "navidrome ping: ",
	"drivers/plugin":       "plugin x search: ",
}

// arrivesAs are errors a page only gets wrapped, by their words.
var arrivesAs = map[string]string{
	"%d audio streams":                                "the m4b is wrong: 2 audio streams",
	"%s long, the files %s":                           "the m4b is wrong: 1h long, the files 2h",
	"%d chapters, not %d":                             "the m4b is wrong: 1 chapters, not 2",
	"chapter § starts at §":                           "the m4b is wrong: chapter 1 starts at 0",
	"no list of releases":                             "the answer of MusicBrainz cannot be read: no list of releases",
	"too little room":                                 "too little room for work: 1 MB free, 2 MB needed",
	"the library has this folder already":             "the library has this folder already: Fog",
	"this release is in the library already":          "this release is in the library already: Fog",
	"an album of this name is in the library already": "an album of this name is in the library already: Fog",
	"this library was not adopted under its name yet": `library "x": this library was not adopted under its name yet; if its folder is right, run once: kontor adopt "x"`,
	"cannot tell which file is which track":           "cannot tell which file is which track: 1 files, 2 tracks",
	"number of tracks differs":                        "number of tracks differs: folder 1, release 2",
	"tracks lack":                                     "tracks lack: 1 of 2",
}

// declaredError is an error as the source makes it.
type declaredError struct {
	pkg, in string // "services/change", "Apply"
	at      token.Position
	words   string // the literal, "§" for what the source does not spell out
}

var formatVerb = regexp.MustCompile(`%[#+\- 0-9.*]*[a-zA-Z%]`)

// hull says that an error only wraps: its cause brings the sentence.
//
//	"apply change %d: %w"   context before the cause
//	"%w: %s is gone"        detail after a cause
//	"change %d: %w: %q"     both
//	"%s: %s"                no words of its own
func (d declaredError) hull() bool {
	if strings.HasPrefix(d.words, "%w") || strings.HasSuffix(d.words, "%w") || strings.Contains(d.words, ": %w: ") {
		return true
	}
	return d.words == "%s: %s"
}

// sample is the words as the program would fill them.
func (d declaredError) sample() string {
	return formatVerb.ReplaceAllStringFunc(d.words, func(verb string) string {
		switch verb[len(verb)-1] {
		case 'q':
			return `"x"`
		case 'd':
			return "1"
		case '%':
			return "%"
		}
		return "x"
	})
}

// makes are the calls that make an error.
var makes = []string{"errors.New", "fmt.Errorf", "model.NotFound", "model.BadInput", "model.Unavailable"}

// madeIn are the errors the calls below node make; consts are the strings of
// their package.
func madeIn(files *token.FileSet, node ast.Node, consts map[string]string) []declaredError {
	var made []declaredError
	ast.Inspect(node, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if pkg, ok := selector.X.(*ast.Ident); !ok || !slices.Contains(makes, pkg.Name+"."+selector.Sel.Name) {
			return true
		}
		made = append(made, declaredError{at: files.Position(call.Pos()), words: spelled(call.Args[0], consts)})
		return true
	})
	return made
}

// spelled is a string as the source spells it.
func spelled(expr ast.Expr, consts map[string]string) string {
	switch e := expr.(type) {
	case *ast.BasicLit:
		words, _ := strconv.Unquote(e.Value)
		return words
	case *ast.BinaryExpr:
		return spelled(e.X, consts) + spelled(e.Y, consts)
	case *ast.CallExpr: // fmt.Sprintf inside a model error
		if selector, ok := e.Fun.(*ast.SelectorExpr); ok && selector.Sel.Name == "Sprintf" {
			return spelled(e.Args[0], consts)
		}
	case *ast.Ident:
		if words, ok := consts[e.Name]; ok {
			return words
		}
	}
	return "§"
}

// nameOfDecl is the name of the function or the variable a declaration makes.
func nameOfDecl(node ast.Node) string {
	switch n := node.(type) {
	case *ast.FuncDecl:
		if n.Recv == nil {
			return n.Name.Name
		}
		of := n.Recv.List[0].Type
		if pointer, ok := of.(*ast.StarExpr); ok {
			of = pointer.X
		}
		if receiver, ok := of.(*ast.Ident); ok {
			return receiver.Name + "." + n.Name.Name
		}
		return n.Name.Name
	case *ast.ValueSpec:
		return n.Names[0].Name
	}
	return ""
}

// parsePackage is the Go files of a folder but the tests, and its constants.
func parsePackage(t *testing.T, files *token.FileSet, dir string) ([]*ast.File, map[string]string) {
	t.Helper()
	names, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	var parsed []*ast.File
	consts := map[string]string{}
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(files, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		parsed = append(parsed, file)
		for _, decl := range file.Decls {
			addConsts(consts, decl)
		}
	}
	return parsed, consts
}

func addConsts(consts map[string]string, decl ast.Decl) {
	general, ok := decl.(*ast.GenDecl)
	if !ok || general.Tok != token.CONST {
		return
	}
	for _, spec := range general.Specs {
		value := spec.(*ast.ValueSpec)
		for i, expr := range value.Values {
			if words := spelled(expr, consts); !strings.Contains(words, "§") {
				consts[value.Names[i].Name] = words
			}
		}
	}
}

// declarations are all errors the program makes.
func declarations(t *testing.T) []declaredError {
	t.Helper()
	var dirs []string
	for _, root := range []string{"..", "../../cmd"} {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err == nil && entry.IsDir() {
				dirs = append(dirs, path)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	var all []declaredError
	files := token.NewFileSet()
	for _, dir := range dirs {
		parsed, consts := parsePackage(t, files, dir)
		pkg := strings.TrimPrefix(strings.TrimPrefix(filepath.ToSlash(dir), "../../"), "../")
		for _, file := range parsed {
			all = append(all, ofFile(files, file, pkg, consts)...)
		}
	}
	return all
}

// ofFile are the errors of one file, each with where it is made.
func ofFile(files *token.FileSet, file *ast.File, pkg string, consts map[string]string) []declaredError {
	var all []declaredError
	for _, decl := range file.Decls {
		nodes := []ast.Node{decl}
		if general, ok := decl.(*ast.GenDecl); ok {
			nodes = nodes[:0]
			for _, spec := range general.Specs {
				nodes = append(nodes, spec)
			}
		}
		for _, node := range nodes {
			for _, made := range madeIn(files, node, consts) {
				made.pkg, made.in = pkg, nameOfDecl(node)
				all = append(all, made)
			}
		}
	}
	return all
}

// excused is the entry of neverShown an error falls under, or "".
func (d declaredError) excused() string {
	if _, ok := neverShown[d.pkg+"."+d.in]; ok {
		return d.pkg + "." + d.in
	}
	for pkg := d.pkg; pkg != "."; pkg = filepath.Dir(pkg) {
		if _, ok := neverShown[pkg]; ok {
			return pkg
		}
	}
	return ""
}

// Every error the program makes has its sentence, is only a hull around one,
// or is named as never shown.
func TestPlainKinds(t *testing.T) {
	all := declarations(t)
	if len(all) < 600 {
		t.Fatalf("%d errors seen", len(all))
	}

	used := map[string]bool{}
	for _, made := range all {
		if made.hull() {
			continue
		}
		text := made.sample()
		if before, ok := arrivesFrom[made.pkg]; ok {
			text, used[made.pkg] = before+text, true
		}
		if wrapped, ok := arrivesAs[made.words]; ok {
			text, used[made.words] = wrapped, true
		}
		if plainErr(i18n.German, errors.New(text)).Known() {
			continue
		}
		if entry := made.excused(); entry != "" {
			used[entry] = true
			continue
		}
		t.Errorf("%s (%s.%s): no sentence for %q", made.at, made.pkg, made.in, made.words)
	}

	for entry := range neverShown {
		if !used[entry] {
			t.Errorf("neverShown[%q] excuses nothing", entry)
		}
	}
	for pkg := range arrivesFrom {
		if !used[pkg] {
			t.Errorf("arrivesFrom[%q] is of no error", pkg)
		}
	}
	for words := range arrivesAs {
		if !used[words] {
			t.Errorf("arrivesAs[%q] is of no error", words)
		}
	}
}
