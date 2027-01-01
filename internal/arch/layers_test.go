package arch

import (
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

const module = "kontor/"

// base may be used by every block.
var base = []string{"internal/model", "internal/settings", "internal/i18n"}

// allowed lists what each block may use besides base; "x/..." stands for
// all packages below x. A block that is missing here fails the test.
var allowed = map[string][]string{
	"cmd/kontor": {"internal/..."},

	"internal/web": {"internal/services/..."},

	"internal/services/jobs":    {},
	"internal/services/rounds":  {"internal/repos"},
	"internal/services/history": {"internal/services/change", "internal/services/jobs", "internal/repos"},

	"internal/services/change": {"internal/repos", "internal/files", "internal/files/scan", "internal/files/apply", "internal/checks", "internal/plan"},
	"internal/services/inbox":  {"internal/services/change", "internal/services/jobs", "internal/services/prepare", "internal/repos", "internal/drivers/musicbrainz", "internal/files", "internal/files/scan", "internal/files/unzip", "internal/files/watch", "internal/match", "internal/plan", "internal/wrkit"},

	// It plans the imports of the inbox, and no other service may use it.
	"internal/services/prepare": {"internal/services/change", "internal/repos", "internal/drivers/musicbrainz", "internal/drivers/ffmpeg", "internal/drivers/keyfinder", "internal/files", "internal/files/scan", "internal/match", "internal/paths", "internal/plan", "internal/wrkit"},

	// Not more than the inbox had, with what is now prepare (owner, 23.12.2026).
	"internal/services/books": {"internal/services/change", "internal/services/jobs", "internal/repos", "internal/drivers/...", "internal/files", "internal/files/scan", "internal/files/watch", "internal/paths", "internal/plan", "internal/wrkit"},

	// The originals of the audiobooks: it uses books, never the other way round.
	"internal/services/originals": {"internal/services/books", "internal/services/change", "internal/services/jobs", "internal/repos", "internal/files", "internal/files/scan", "internal/plan"},

	// The upkeep of the shelves: it uses books and originals, never the other way round.
	"internal/services/bookcare": {"internal/services/books", "internal/services/originals", "internal/services/change", "internal/services/jobs", "internal/files/scan", "internal/plan"},

	// What other services know comes through functions cmd/kontor hands in.
	"internal/services/health": {"internal/repos", "internal/files"},

	// It counts through functions cmd/kontor hands in and uses no other service.
	"internal/services/menu": {"internal/repos"},
	// It changes the settings; rules and restart come from cmd/kontor.
	"internal/services/setup":   {"internal/crypto"},
	"internal/services/auth":    {"internal/repos", "internal/drivers/oidc"},
	"internal/services/library": {"internal/services/change", "internal/services/jobs", "internal/repos", "internal/drivers/...", "internal/files", "internal/files/scan", "internal/checks", "internal/match", "internal/paths", "internal/plan"},

	// The runs over many albums: it uses library, never the other way round.
	"internal/services/albumcare": {"internal/services/library", "internal/services/change", "internal/services/jobs", "internal/repos", "internal/files", "internal/files/scan", "internal/checks", "internal/paths", "internal/plan"},

	"internal/services/lyrics": {"internal/services/change", "internal/services/jobs", "internal/repos", "internal/files", "internal/files/scan", "internal/checks", "internal/match", "internal/plan", "internal/lrc", "internal/wrkit"},

	"internal/services/volumes": {"internal/services/jobs", "internal/services/rounds", "internal/repos", "internal/drivers/...", "internal/checks", "internal/wrkit"},

	// The same as watch, whose tables of discographies it shares.
	"internal/services/discover": {"internal/services/jobs", "internal/services/rounds", "internal/repos", "internal/drivers/...", "internal/checks", "internal/wrkit"},

	"internal/services/concerts": {"internal/services/jobs", "internal/services/rounds", "internal/repos", "internal/drivers/...", "internal/checks", "internal/wrkit"},

	"internal/services/watch": {"internal/services/jobs", "internal/services/rounds", "internal/repos", "internal/drivers/...", "internal/checks"},

	"internal/services/fetch": {"internal/services/change", "internal/repos", "internal/drivers/...", "internal/files", "internal/files/scan", "internal/checks", "internal/crypto", "internal/services/background"},

	// Work beside a caller, ended with the program.
	"internal/services/background": {},

	// The plugins from the owner's Git server.
	"internal/services/supply":  {"internal/repos", "internal/drivers/...", "internal/crypto", "internal/services/background"},
	"internal/services/waiting": {"internal/services/jobs", "internal/repos", "internal/drivers/...", "internal/files", "internal/files/scan", "internal/wrkit"},

	"internal/crypto": {},

	"internal/repos": {"internal/db"},
	"internal/db":    {},

	"internal/files":       {},
	"internal/files/scan":  {"internal/files", "internal/files/audio"},
	"internal/files/audio": {},
	"internal/files/watch": {},
	"internal/files/unzip": {},
	"internal/files/apply": {"internal/files", "internal/files/audio", "internal/files/scan"},

	"internal/drivers/beets":        {},
	"internal/drivers/musicbrainz":  {"internal/drivers/outside", "internal/wrkit"},
	"internal/drivers/lyrics":       {},
	"internal/drivers/notify":       {},
	"internal/drivers/ffmpeg":       {"internal/drivers/program"},
	"internal/drivers/navidrome":    {"internal/drivers/outside"},
	"internal/drivers/plugin":       {},
	"internal/drivers/keyfinder":    {"internal/drivers/program"},
	"internal/drivers/lastfm":       {"internal/drivers/outside"},
	"internal/drivers/listenbrainz": {"internal/drivers/outside"},
	"internal/drivers/ticketmaster": {"internal/drivers/outside", "internal/wrkit"},
	"internal/drivers/deezer":       {"internal/drivers/outside", "internal/wrkit"},
	"internal/drivers/fpcalc":       {"internal/drivers/program"},
	"internal/drivers/acoustid":     {"internal/drivers/outside"},
	"internal/drivers/discogs":      {"internal/drivers/outside"},
	"internal/drivers/forge":        {"internal/drivers/outside"},
	"internal/drivers/audnexus":     {"internal/drivers/outside"},
	"internal/drivers/audible":      {"internal/drivers/outside"},
	"internal/drivers/coverart":     {"internal/drivers/outside"},
	"internal/drivers/rsync":        {"internal/drivers/program"},
	"internal/drivers/oidc":         {},
	"internal/drivers/outside":      {},
	"internal/drivers/program":      {},

	"internal/checks": {"internal/wrkit"},
	"internal/match":  {"internal/wrkit", "internal/lrc"},
	"internal/lrc":    {},
	"internal/paths":  {"internal/wrkit"},
	"internal/plan":   {"internal/wrkit"},
	"internal/wrkit":  {},

	"internal/model":    {},
	"internal/i18n":     {},
	"internal/settings": {},
	"internal/arch":     {},
	"internal/testkit":  {"internal/..."},
}

// pure blocks do no I/O.
var pure = []string{"internal/checks", "internal/lrc", "internal/match", "internal/paths", "internal/plan", "internal/wrkit", "internal/model"}

var impure = []string{"os", "io", "net", "net/http", "database/sql", "log/slog"}

// musicLibs are for these blocks only.
var (
	musicLibs = []string{"go.senan.xyz/wrtag", "go.senan.xyz/taglib"}
	musicUser = []string{"internal/wrkit", "internal/files/", "internal/drivers/", "internal/testkit"}
)

func TestLayers(t *testing.T) {
	seen := map[string]bool{}
	for _, root := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join("..", "..", root), func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			block := strings.TrimPrefix(filepath.ToSlash(filepath.Dir(path)), "../../")
			seen[block] = true

			file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			for _, imp := range file.Imports {
				name, _ := strconv.Unquote(imp.Path.Value)
				if why := breach(block, name); why != "" {
					t.Errorf("%s imports %s: %s", path, name, why)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	for block := range seen {
		if _, ok := allowed[block]; !ok {
			t.Errorf("%s is not in the list of blocks", block)
		}
	}
	for block := range allowed {
		if !seen[block] {
			t.Errorf("%s is in the list but has no code", block)
		}
	}
}

// breach says what is wrong with an import, or nothing.
func breach(block, name string) string {
	own, isOwn := strings.CutPrefix(name, module)
	if isOwn {
		return ownBreach(block, own)
	}

	if slices.Contains(pure, block) && slices.Contains(impure, name) {
		return "this block is pure"
	}
	for _, lib := range musicLibs {
		if !strings.HasPrefix(name, lib) {
			continue
		}
		if !slices.ContainsFunc(musicUser, func(user string) bool { return strings.HasPrefix(block+"/", strings.TrimSuffix(user, "/")+"/") }) {
			return "only wrkit, files, drivers and testkit know wrtag"
		}
	}
	return ""
}

func ownBreach(block, own string) string {
	if own == "internal/testkit" {
		return "testkit is for tests"
	}
	for _, rule := range append(slices.Clone(base), allowed[block]...) {
		below, isTree := strings.CutSuffix(rule, "...")
		if own == rule || (isTree && strings.HasPrefix(own, below)) {
			return ""
		}
	}
	return "not below this block"
}

// The test itself must notice a breach.
func TestBreach(t *testing.T) {
	for _, c := range []struct{ block, name string }{
		{"internal/web", "kontor/internal/repos"},
		{"internal/services/inbox", "kontor/internal/files/apply"},
		{"internal/plan", "os"},
		{"internal/services/inbox", "go.senan.xyz/wrtag"},
		{"cmd/kontor", "kontor/internal/testkit"},
	} {
		if breach(c.block, c.name) == "" {
			t.Errorf("%s may import %s", c.block, c.name)
		}
	}
}

// anew runs Kontor itself again, which is to have its secrets.
const anew = "cmd/kontor/again.go"

// starters may start a program: program keeps the secrets of the environment
// back, plugin has a sandbox, testkit is for tests.
var starters = []string{"internal/drivers/program", "internal/drivers/plugin", "internal/testkit"}

var waysToStart = []string{"exec.Command", "exec.Cmd{", "os.StartProcess", "syscall.ForkExec", "syscall.StartProcess", "syscall.Exec", "unix.Exec"}

// Whatever starts a program past them would hand it every key Kontor holds.
func TestProgramsGetNoSecrets(t *testing.T) {
	root := filepath.Join("..", "..")
	for _, top := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			block, err := filepath.Rel(root, filepath.Dir(path))
			if err != nil || slices.Contains(starters, filepath.ToSlash(block)) {
				return err
			}
			if file, _ := filepath.Rel(root, path); filepath.ToSlash(file) == anew {
				return nil
			}
			text, err := os.ReadFile(path)
			for _, way := range waysToStart {
				if strings.Contains(string(text), way) {
					t.Errorf("%s starts a program itself (%s), not through drivers/program", path, way)
				}
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
