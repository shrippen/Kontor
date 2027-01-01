package health

import (
	"strings"
	"testing"
	"time"

	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// Of a program only the word after "version" is told: a build from git names
// none, and the compiler's is not that of the program.
func TestProgramVersion(t *testing.T) {
	for says, want := range map[string]string{
		"ffmpeg version n6.1.1-3 Copyright\nbuilt with gcc 14.2.0":             "6.1.1",
		"ffmpeg version N-117842-g1a2b3c Copyright\nbuilt with gcc 14.2.0":     "present",
		"ffmpeg version 2024-01-01-git-1a2b-full_build\nbuilt with gcc 14.2.0": "present",
		"rsync  version 3.2.7  protocol version 31":                            "3.2.7",
		"fpcalc version 1.5.1 (FFmpeg Lavc60.3.100 Lavf60.3.100 SwR4.10.100)":  "1.5.1",
		"nothing of the kind\nversion 1.2":                                     "present",
	} {
		got := toldPrograms([]Program{{Name: "ffmpeg", State: ProgramPresent, Says: says}})["ffmpeg"]
		if got != want {
			t.Errorf("%q: %q, want %q", says, got, want)
		}
	}
}

// A book whose folder is gone waits no more.
func TestDiagnosisSkipsGoneBooks(t *testing.T) {
	d := testkit.Database(t)
	if _, err := d.Exec(`INSERT INTO waiting_books (folder, library, entry, problem, gone) VALUES
		('auto/x/here', 'x', '{}', '', 0), ('auto/x/gone', 'x', '{}', '', 1)`); err != nil {
		t.Fatal(err)
	}
	got, err := repos.NewHealth(d).Waiting()
	if err != nil || len(got) != 1 {
		t.Errorf("%v %v, want only auto/x/here", got, err)
	}
}

// A change cut short counts as not over, so it is listed as such.
func TestDiagnosisTellsInterrupted(t *testing.T) {
	service := secretWorld(t)
	if _, err := service.parts.Store.Schema(); err != nil {
		t.Fatal(err)
	}
	d := testkit.Database(t)
	if _, err := d.Exec(`INSERT INTO changes (kind, title, folder, state, note, created)
		VALUES ('import', 't', 'f', 'running', 'interrupted', 0)`); err != nil {
		t.Fatal(err)
	}
	service.parts.Store = repos.NewHealth(d)
	text, err := service.Diagnose()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), "state: interrupted") {
		t.Errorf("not listed:\n%s", text)
	}
}

// A failed change is told with the time it failed, not that of its preview: one
// previewed long ago and failed now is recent.
func TestDiagnosisTellsFailedWhen(t *testing.T) {
	service := secretWorld(t)
	d := testkit.Database(t)
	failed := time.Now().Truncate(time.Hour)
	if _, err := d.Exec(`INSERT INTO changes (kind, title, folder, state, note, created, ended)
		VALUES ('import', 't', 'f', 'failed', '', 0, ?)`, failed.Unix()); err != nil {
		t.Fatal(err)
	}
	service.parts.Store = repos.NewHealth(d)
	text, err := service.Diagnose()
	if err != nil {
		t.Fatal(err)
	}
	if want := `last: "` + hour(failed) + `"`; !strings.Contains(string(text), want) {
		t.Errorf("no %q:\n%s", want, text)
	}
}

// Only folders of a library say which one.
func TestDiagnosisFolderLibrary(t *testing.T) {
	w := newWorld(t)
	for _, kind := range []PlaceKind{KindLibrary, KindTrash, KindInbox, KindBackup, KindConfig, KindCopy} {
		got := w.diagFolders([]Place{{Kind: kind}})[0].Library
		if want := kind == KindLibrary || kind == KindTrash; (got != "") != want {
			t.Errorf("%s: library %q", kind, got)
		}
	}
}
