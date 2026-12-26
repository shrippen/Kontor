package plugin

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

// preamble reads the request: $line is all of it, say answers with its id.
const preamble = `#!/bin/sh
read -r line
id=$(printf '%s' "$line" | sed 's/.*"id":"\([^"]*\)".*/\1/')
say() { printf '{"id":"%s",%s}\n' "$id" "$1"; }
`

// put writes a plugin folder below dir.
func put(t *testing.T, dir, name, manifestText, script string) {
	t.Helper()
	folder := filepath.Join(dir, name)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	for file, text := range map[string]string{manifest: manifestText, "run": script} {
		if err := os.WriteFile(filepath.Join(folder, file), []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

// fake is a plugin that runs body after reading the request. Its limits are
// short where a test waits for them.
func fake(t *testing.T, body string) Plugin {
	t.Helper()
	dir := t.TempDir()
	put(t, dir, "fake", "command: [./run]\n", preamble+body+"\n")
	found, err := Find(dir)
	if err != nil || len(found) != 1 {
		t.Fatalf("%v %v", found, err)
	}
	found[0].limits.stop = 300 * time.Millisecond
	return found[0]
}

func TestFind(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "good", "command: [./run, -v]\n", "")
	put(t, dir, "system", "command: [/bin/sh, run]\n", "")
	put(t, dir, "outside", "command: [../good/run]\n", "")
	put(t, dir, "around", "command: [a/../../good/run]\n", "")
	put(t, dir, "empty", "command: []\n", "")
	put(t, dir, "typo", "comand: [./run]\n", "")
	if err := os.MkdirAll(filepath.Join(dir, "other"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "file"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	found, err := Find(dir)
	var names []string
	for _, plugin := range found {
		names = append(names, plugin.Name)
	}
	if !reflect.DeepEqual(names, []string{"good", "system"}) {
		t.Errorf("found %v", names)
	}
	for _, name := range []string{"outside", "around", "empty", "typo"} {
		if err == nil || !strings.Contains(err.Error(), "plugin "+name+":") {
			t.Errorf("%s is not named: %v", name, err)
		}
	}
	if found[0].command[0] != filepath.Join(dir, "good", "run") || found[0].limits != defaults {
		t.Errorf("%+v", found[0])
	}

	if found, err := Find(filepath.Join(dir, "nowhere")); found != nil || err != nil {
		t.Errorf("no folder: %v %v", found, err)
	}
}

func TestDescribe(t *testing.T) {
	plugin := fake(t, `echo 'not JSON'
echo '{"id":"other","done":{"protocol":9}}'
say '"news":true'
say '"done":{"name":"example","version":"1.2","protocol":1,"later":1,"capabilities":["auth","search"],"fields":[{"key":"token","label":"Token","secret":true}]}'`)
	got, err := plugin.Describe(context.Background())
	want := Description{Name: "example", Version: "1.2", Capabilities: []Capability{CanAuth, CanSearch},
		Fields: []Field{{Key: "token", Label: "Token", Secret: true}}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v %v", got, err)
	}

	plugin = fake(t, `say '"done":{"name":"new","protocol":2,"fields":"other"}'`)
	if _, err := plugin.Describe(context.Background()); !errors.Is(err, errVersion) {
		t.Errorf("version: %v", err)
	}
}

func TestAuth(t *testing.T) {
	plugin := fake(t, `case "$line" in *'"cmd":"auth"'*'"settings":{"client":"abc"}'*) ;; *) exit 1;; esac
say '"prompt":{"url":"https://example.org/link","code":"AB-CD"}'
say '"done":{"session":"opaque"}'`)
	var prompts []Prompt
	session, err := plugin.Auth(context.Background(), Access{Settings: map[string]string{"client": "abc"}},
		func(p Prompt) { prompts = append(prompts, p) })
	if err != nil || session != "opaque" || !reflect.DeepEqual(prompts, []Prompt{{URL: "https://example.org/link", Code: "AB-CD"}}) {
		t.Errorf("%q %v %v", session, prompts, err)
	}

	plugin = fake(t, `say '"done":{}'`)
	if _, err := plugin.Auth(context.Background(), Access{}, func(Prompt) {}); !errors.Is(err, errNoResult) {
		t.Errorf("no session: %v", err)
	}
}

func TestReleases(t *testing.T) {
	hit := `{"ref":"album/1","title":"T","artist":"A","date":"2026-01-02","tracks":12,"quality":"lossless","url":"https://example.org/1","barcode":"123"}`
	want := []Release{{Ref: "album/1", Title: "T", Artist: "A", Date: "2026-01-02", Tracks: 12,
		Quality: "lossless", URL: "https://example.org/1", Barcode: "123"}}

	plugin := fake(t, `case "$line" in *'"cmd":"search"'*'"session":"s"'*'"artist":"A","title":"T","barcode":"123","tracks":12}') ;; *) exit 1;; esac
say '"done":{"releases":[`+hit+`]}'`)
	got, err := plugin.Search(context.Background(), Access{Session: "s"}, Query{Artist: "A", Title: "T", Barcode: "123", Tracks: 12})
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("search: %+v %v", got, err)
	}

	// The last line may lack its newline.
	plugin = fake(t, `case "$line" in *'"cmd":"releases"'*'"artist":"A"}') ;; *) exit 1;; esac
printf '{"id":"%s","done":{"releases":[`+hit+`]}}' "$id"`)
	got, err = plugin.Releases(context.Background(), Access{}, "A")
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("releases: %+v %v", got, err)
	}

	plugin = fake(t, `printf '{"id":"%s","done":{"releases":[{}' "$id"
i=0; while [ $i -lt 1000 ]; do printf ',{}'; i=$((i+1)); done
echo ']}}'`)
	if _, err := plugin.Releases(context.Background(), Access{}, "A"); !errors.Is(err, errTooMany) {
		t.Errorf("1001 hits: %v", err)
	}
}

func TestFetch(t *testing.T) {
	// Each pause is below the limit, all of them together are above it.
	plugin := fake(t, `case "$line" in *'"cmd":"fetch"'*'"ref":"album/1","quality":"lossless","dir":"/staging/41"}') ;; *) exit 1;; esac
for i in 1 2 3; do sleep 0.3; say "\"progress\":{\"done\":$i,\"total\":3}"; done
say '"done":{"files":3,"source_url":"https://example.org/1"}'
exit 1`)
	plugin.limits.silence = 700 * time.Millisecond
	var steps []int
	got, err := plugin.Fetch(context.Background(), Access{}, Order{Ref: "album/1", Quality: "lossless", Dir: "/staging/41"},
		func(done, total int) { steps = append(steps, done*10+total) })
	if err != nil || got != (Download{Files: 3, SourceURL: "https://example.org/1"}) || !reflect.DeepEqual(steps, []int{13, 23, 33}) {
		t.Errorf("%+v %v %v", got, steps, err)
	}
}

// search runs one search, for the tests of what goes wrong.
func search(ctx context.Context, plugin Plugin) error {
	_, err := plugin.Search(ctx, Access{}, Query{})
	return err
}

func TestBroken(t *testing.T) {
	for _, c := range []struct {
		name, body string
		want       error
		text       string
	}{
		{"crash", "echo boom >&2; kill -9 $$", errNoDone, "stderr: boom"},
		{"no done", "exit 0", errNoDone, "plugin fake search"},
		{"only progress", `say '"progress":{}'`, errNoDone, ""},
		{"error line", `say '"error":"not signed in"'`, errPlugin, "not signed in"},
		{"error object", `say '"error":{"code":7}'`, errPlugin, `{"code":7}`},
		{"long line", "head -c 1100000 /dev/zero | tr '\\0' a; echo; sleep 30", errTooLong, ""},
		{"long line without end", "head -c 1100000 /dev/zero | tr '\\0' a; sleep 30", errTooLong, ""},
		{"silent", "sleep 30", errTooSlow, ""},
	} {
		plugin := fake(t, c.body)
		plugin.limits.ask = 2 * time.Second
		err := search(context.Background(), plugin)
		if !errors.Is(err, c.want) || !strings.Contains(err.Error(), c.text) {
			t.Errorf("%s: %v", c.name, err)
		}
	}

	plugin := fake(t, "")
	plugin.command = []string{filepath.Join(plugin.dir, "missing")}
	if err := search(context.Background(), plugin); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing program: %v", err)
	}
}

func TestLimits(t *testing.T) {
	plugin := fake(t, "sleep 30")
	plugin.limits.describe, plugin.limits.ask = 100*time.Millisecond, 100*time.Millisecond
	plugin.limits.auth, plugin.limits.silence = 100*time.Millisecond, 100*time.Millisecond

	ctx := context.Background()
	_, describing := plugin.Describe(ctx)
	_, auth := plugin.Auth(ctx, Access{}, func(Prompt) {})
	_, releases := plugin.Releases(ctx, Access{}, "A")
	_, fetch := plugin.Fetch(ctx, Access{}, Order{}, func(int, int) {})
	for _, err := range []error{describing, auth, releases, search(ctx, plugin), fetch} {
		if !errors.Is(err, errTooSlow) {
			t.Error(err)
		}
	}
}

// gone says whether a process has ended; a zombie nobody reaped yet has.
func gone(pid int) bool {
	stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	return err != nil || strings.Contains(string(stat), ") Z ")
}

// childOf waits for the pid the script wrote down.
func childOf(t *testing.T, plugin Plugin) int {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		text, err := os.ReadFile(filepath.Join(plugin.dir, dataFolder, "child"))
		if pid, bad := strconv.Atoi(strings.TrimSpace(string(text))); err == nil && bad == nil {
			return pid
		}
	}
	t.Error("no child")
	return 0
}

// ended waits for a process to be gone.
func ended(t *testing.T, pid int) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !gone(pid); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("process %d still runs", pid)
		}
	}
}

// Cancelling ends the whole group, also what ignores SIGTERM.
func TestCancel(t *testing.T) {
	for name, body := range map[string]string{
		"obedient":        `sleep 30 & echo $! > "$HOME/child"; wait`,
		"stubborn":        `trap '' TERM; sleep 30 & echo $! > "$HOME/child"; wait`,
		"stubborn child":  `(trap '' TERM; exec sleep 30) & echo $! > "$HOME/child"; wait`,
		"detached output": `(trap '' TERM; exec sleep 30 >/dev/null 2>&1) & echo $! > "$HOME/child"; wait`,
	} {
		t.Run(name, func(t *testing.T) {
			plugin := fake(t, body)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			result := make(chan error, 1)
			go func() { result <- search(ctx, plugin) }()

			pid := childOf(t, plugin)
			cancel()
			select {
			case err := <-result:
				if !errors.Is(err, context.Canceled) {
					t.Error(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("hangs")
			}
			ended(t, pid)
		})
	}
}

// Neither a child that holds the output open nor a plugin that stays after
// done holds Kontor up, and nothing of it is left.
func TestLingering(t *testing.T) {
	for name, body := range map[string]string{
		"child keeps output": `sleep 30 & echo $! > "$HOME/child"; say '"done":{}'`,
		"stays after done":   `say '"done":{}'; echo $$ > "$HOME/child"; exec sleep 30`,
		"silent child":       `sleep 30 >/dev/null 2>&1 & echo $! > "$HOME/child"; say '"done":{}'`,
	} {
		t.Run(name, func(t *testing.T) {
			plugin := fake(t, body)
			start := time.Now()
			if err := search(context.Background(), plugin); err != nil {
				t.Error(err)
			}
			if time.Since(start) > 5*time.Second {
				t.Error("hung")
			}
			ended(t, childOf(t, plugin))
		})
	}

	plugin := fake(t, `sleep 30 & echo $! > "$HOME/child"`)
	if err := search(context.Background(), plugin); !errors.Is(err, errNoDone) {
		t.Error(err)
	}
}

func TestSecrets(t *testing.T) {
	access := Access{Session: `tok"en-123`, Settings: map[string]string{"password": "hunter22", "empty": ""}}

	// The request itself on stderr, then more than is kept.
	plugin := fake(t, `echo "$line" >&2; echo 'plain tok"en-123 hunter22' >&2
say '"error":"wrong password hunter22"'`)
	_, err := plugin.Search(context.Background(), access, Query{})
	if err == nil || strings.Contains(err.Error(), "hunter22") || strings.Contains(err.Error(), "en-123") ||
		!strings.Contains(err.Error(), "plain *** ***") || !strings.Contains(err.Error(), "wrong password ***") {
		t.Errorf("%v", err)
	}

	// A secret across the cut must not leave its end behind.
	plugin = fake(t, `printf 'start hunter22' >&2; head -c 4092 /dev/zero | tr '\0' a >&2`)
	_, err = plugin.Search(context.Background(), access, Query{})
	if err == nil || strings.Contains(err.Error(), "er22") || strings.Contains(err.Error(), "start") || len(err.Error()) > maxErrors+200 {
		t.Errorf("%v", err)
	}
}

// A long secret written again and again: hiding makes the text shorter, and
// the end of a cut one must not move into what is shown.
func TestSecretsRepeated(t *testing.T) {
	var secret strings.Builder
	for i := range 300 {
		fmt.Fprintf(&secret, "%05d", i*7919%100000)
	}
	plugin := fake(t, `for i in 1 2 3 4 5; do echo "$line" >&2; done; exit 1`)
	_, err := plugin.Search(context.Background(), Access{Session: secret.String()}, Query{})
	for at := 0; at+20 <= secret.Len(); at += 5 {
		if part := secret.String()[at : at+20]; strings.Contains(err.Error(), part) {
			t.Fatalf("%q of the secret at %d is left in %v", part, at, err)
		}
	}
}

// As Python writes it in JSON, and in an answer that does not fit.
func TestSecretsElsewhere(t *testing.T) {
	access := Access{Session: "98765432109876543210", Settings: map[string]string{"password": "pässwörd😀"}}
	plugin := fake(t, `printf '%s\n' 'login p\u00e4ssw\u00f6rd\ud83d\ude00' >&2; exit 1`)
	if _, err := plugin.Search(context.Background(), access, Query{}); err == nil || !strings.Contains(err.Error(), "login ***") {
		t.Errorf("escaped: %v", err)
	}
	for value, line := range map[string]string{"pä&ss": `p\u00e4&ss`, `a&b"c`: `a&b\"c`, "a<b\tc": `a\u003cb\tc`, `a'b"c`: `a\'b"c`} {
		// Not echo: some shells read "\t". Not in quotes: one holds a "'".
		plugin = fake(t, "cat >&2 <<'END'\nlogin "+line+"\nEND\nexit 1")
		if _, err := plugin.Search(context.Background(), Access{Settings: map[string]string{"password": value}}, Query{}); err == nil || !strings.Contains(err.Error(), "login ***") {
			t.Errorf("%s: %v", value, err)
		}
	}
	plugin = fake(t, `say '"done":{"releases":[{"tracks":98765432109876543210}]}'`)
	if _, err := plugin.Search(context.Background(), access, Query{}); err == nil || strings.Contains(err.Error(), access.Session) {
		t.Errorf("unfit: %v", err)
	}
}

// What the plugin describes as no secret stays readable, and so do Kontor's
// own words.
func TestOpenSettings(t *testing.T) {
	access := Access{Settings: map[string]string{"threads": "1", "pin": "e"}, Open: []string{"threads"}}
	plugin := fake(t, `echo 'thread 1' >&2; exit 1`)
	_, err := plugin.Search(context.Background(), access, Query{})
	if err == nil || !strings.Contains(err.Error(), "ended without done: exit status 1; stderr: thr***ad 1") {
		t.Errorf("%v", err)
	}
}

// Plugins that always write every field.
func TestNull(t *testing.T) {
	plugin := fake(t, `say '"progress":{"done":1,"total":5},"done":null,"error":null'; say '"error":null,"done":{"files":5}'`)
	got, err := plugin.Fetch(context.Background(), Access{}, Order{}, func(int, int) {})
	if err != nil || got.Files != 5 {
		t.Errorf("%+v %v", got, err)
	}

	plugin = fake(t, `say '"progress":null'; say '"done":{"files":1}'`)
	if _, err := plugin.Fetch(context.Background(), Access{}, Order{}, func(done, total int) { t.Errorf("progress %d/%d", done, total) }); err != nil {
		t.Error(err)
	}
	plugin = fake(t, `say '"prompt":null'; say '"done":{"session":"s"}'`)
	if _, err := plugin.Auth(context.Background(), Access{}, func(p Prompt) { t.Errorf("prompt %+v", p) }); err != nil {
		t.Error(err)
	}
}

// A field counts as secret unless the plugin says it is not.
func TestFieldSecret(t *testing.T) {
	plugin := fake(t, `say '"done":{"name":"x","protocol":1,"fields":[{"key":"password"},{"key":"pin","secret":null},{"key":"id","secret":false}]}'`)
	got, err := plugin.Describe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if f := got.Fields; len(f) != 3 || !f[0].Secret || !f[1].Secret || f[2].Secret {
		t.Errorf("%+v", f)
	}
}

// A line that is too long is no answer, although it is good JSON: neither
// when it comes nor as the last line afterwards.
func TestLongAnswer(t *testing.T) {
	line := `{"id":"1","x":"` + strings.Repeat("a", maxLine) + `","done":{}}`
	for _, end := range []string{"\n", ""} {
		var why error
		r := &reader{id: "1", alive: func() {}, ended: func() {}, fail: func(err error) { why = err }}
		if _, err := r.Write([]byte(line + end)); !errors.Is(err, errTooLong) || !errors.Is(why, errTooLong) {
			t.Errorf("ending %q: %v, %v", end, err, why)
		}
		if r.read(r.rest); r.last != nil {
			t.Errorf("ending %q: taken for an answer", end)
		}
	}
}

// The plugin sees nothing of Kontor's environment, and no secret outside the
// request.
func TestSurroundings(t *testing.T) {
	t.Setenv("KONTOR_CONFIG", "/config")
	t.Setenv("KONTOR_NAVIDROME_PASSWORD", "secret")
	t.Setenv("LANG", "de_DE.UTF-8")

	plugin := fake(t, `env > "$HOME/seen"; echo "$*" >> "$HOME/seen"; pwd > "$HOME/folder"; say '"done":{}'`)
	if _, err := plugin.Search(context.Background(), Access{Session: "s3ss10n"}, Query{}); err != nil {
		t.Fatal(err)
	}

	seen, err := os.ReadFile(filepath.Join(plugin.dir, dataFolder, "seen"))
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(plugin.dir, dataFolder)
	for _, want := range []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "LANG=de_DE.UTF-8"} {
		if !strings.Contains(string(seen), want+"\n") {
			t.Errorf("%s is missing in %s", want, seen)
		}
	}
	if strings.Contains(string(seen), "KONTOR_") || strings.Contains(string(seen), "s3ss10n") {
		t.Errorf("%s", seen)
	}

	folder, err := os.ReadFile(filepath.Join(plugin.dir, dataFolder, "folder"))
	if err != nil || strings.TrimSpace(string(folder)) != plugin.dir {
		t.Errorf("%s %v", folder, err)
	}
	if info, err := os.Stat(home); err != nil || !info.IsDir() {
		t.Error(err)
	}
}

// Of an error only the fixed words are known, never what came along.
func TestKnown(t *testing.T) {
	plugin := fake(t, `echo foreign >&2; exit 1`)
	_, err := plugin.Search(context.Background(), Access{}, Query{})
	if known := Known(err); known != errNoDone || strings.Contains(known.Error(), "foreign") {
		t.Errorf("%v of %v", known, err)
	}
	plugin = fake(t, `say '"error":"ended without done"'`)
	if _, err := plugin.Search(context.Background(), Access{}, Query{}); Known(err) != nil {
		t.Errorf("%v of %v", Known(err), err)
	}
}
