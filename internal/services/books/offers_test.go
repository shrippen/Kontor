package books

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/services/jobs"
)

// offers looks at the library as it is and tells what a page then shows.
func (w intake) offers(t *testing.T) (fixes []FolderFix, left []FixSkip) {
	t.Helper()
	if err := w.shelves[novels].lookAround(t.Context()); err != nil {
		t.Fatal(err)
	}
	now, err := w.Folders(novels)
	if err != nil || now.Looks || now.Failed != nil {
		t.Fatalf("%+v %v", now, err)
	}
	return now.Fixes, now.Left
}

// told waits for a look and says what the page tells.
func (w intake) told(t *testing.T) string {
	t.Helper()
	for {
		now, err := w.Folders(novels)
		if err != nil {
			t.Fatal(err)
		}
		if now.Looks {
			time.Sleep(time.Millisecond)
			continue
		}
		var out []string
		for _, one := range now.Fixes {
			out = append(out, one.Folder)
		}
		for _, one := range now.Left {
			out = append(out, one.Folder+" "+string(one.Why))
		}
		if now.Failed != nil {
			out = append(out, now.Failed.Error())
		}
		return strings.Join(out, ", ")
	}
}

// A page offers nothing until a look is over, asks for one if there is none or it
// is old, and sees by hand moved files once the owner asks.
func TestLook(t *testing.T) {
	w := sound(t, map[string]audio{"Ann/Nebel/Audio/a.m4b": {"Fog", "Ann"}})
	for range 2 {
		if now, err := w.Folders(novels); err != nil || !now.Looks || len(now.Fixes) > 0 {
			t.Fatalf("offered before a look: %+v %v", now, err)
		}
	}
	go w.in.Looks.Serve(t.Context())
	if got := w.told(t); got != "Ann/Nebel/Audio" {
		t.Error(got)
	}

	write(t, w.annPath("Nebel/cover.jpg"), "late")
	if got := w.told(t); got != "Ann/Nebel/Audio" {
		t.Errorf("a page looked at the disk: %s", got)
	}
	look := func(want string) {
		t.Helper()
		if err := w.Look(novels); err != nil {
			t.Fatal(err)
		}
		if got := w.told(t); got != want {
			t.Errorf("%s, want %s", got, want)
		}
	}
	look("Ann/Nebel/Audio beside")
	must(t, os.Remove(w.annPath("Nebel/cover.jpg")))
	look("Ann/Nebel/Audio")
	write(t, w.annPath("Fog/.DS_Store"), "in the way")
	w.shelves[novels].seen.at = time.Now().Add(-2 * lookFresh)
	if got := w.told(t); got != "Ann/Nebel/Audio full" {
		t.Errorf("an old look: %s", got)
	}
	must(t, os.Remove(w.annPath("Fog/.DS_Store")))
	w.rescan(t)
	if got := w.told(t); got != "Ann/Nebel/Audio" {
		t.Errorf("after a scan: %s", got)
	}
}

// Where Kontor cannot look, the page says why, and tries again when asked.
func TestLookFails(t *testing.T) {
	w := sound(t, map[string]audio{"Ann/x/a.m4b": {"Fog", "Ann"}})
	away := errors.New("no disk")
	go w.in.Looks.Serve(t.Context())
	if err := w.in.Looks.Add(jobs.Job{Kind: askLook, Key: novels, Run: func(context.Context) error { return away }}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if got := w.told(t); got != "no disk" {
			t.Error(got)
		}
	}
	if err := w.Look(novels); err != nil {
		t.Fatal(err)
	}
	if got := w.told(t); got != "Ann/x" {
		t.Error(got)
	}
}

// What keeps Kontor from telling what lies at the place of one book leaves that
// one out, in the list and in a run alike, and no other.
func TestLookOneBook(t *testing.T) {
	for name, c := range map[string]struct {
		spoil func(w intake, away string) error // Ann/Fog is where the book belongs
		want  string
	}{
		"author is a link away":   {func(w intake, away string) error { return os.Symlink(away, w.annPath("")) }, "way Ann"},
		"author is a link inside": {func(w intake, _ string) error { return os.Symlink("Cid", w.annPath("")) }, "way Ann"},
		"author is a dead link":   {func(w intake, _ string) error { return os.Symlink("nowhere", w.annPath("")) }, "way Ann"},
		"author is a file":        {func(w intake, _ string) error { return os.WriteFile(w.annPath(""), nil, 0o644) }, "way Ann"},
		"place is a link": {func(w intake, away string) error {
			return errors.Join(os.Mkdir(w.annPath(""), 0o755), os.Symlink(away, w.annPath("Fog")))
		}, "way Ann/Fog"},
		"place is a file": {func(w intake, _ string) error {
			return errors.Join(os.Mkdir(w.annPath(""), 0o755), os.WriteFile(w.annPath("Fog"), nil, 0o644))
		}, "way Ann/Fog"},
		"a link in the place": {func(w intake, away string) error {
			return errors.Join(os.MkdirAll(w.annPath("Fog"), 0o755), os.Symlink(away, w.annPath("Fog/x")))
		}, "full Ann/Fog/x"},
		"hidden files in it": {func(w intake, _ string) error {
			return errors.Join(os.MkdirAll(w.annPath("Fog/@eaDir"), 0o755), os.WriteFile(w.annPath("Fog/@eaDir/x"), nil, 0o644), os.WriteFile(w.annPath("Fog/.DS_Store"), nil, 0o644))
		}, "full Ann/Fog/.DS_Store Ann/Fog/@eaDir/x"},
		"empty folders in it":     {func(w intake, _ string) error { return os.MkdirAll(w.annPath("Fog/CD1"), 0o755) }, ""},
		"the book is gone":        {func(w intake, _ string) error { return os.RemoveAll(filepath.Join(w.library(), "x")) }, "changed "},
		"author cannot be opened": {func(w intake, _ string) error { return os.Mkdir(w.annPath(""), 0) }, "shut Ann"},
		"place cannot be opened": {func(w intake, _ string) error {
			return errors.Join(os.Mkdir(w.annPath(""), 0o755), os.Mkdir(w.annPath("Fog"), 0))
		}, "shut Ann/Fog"},
		"something in it is shut": {func(w intake, _ string) error {
			return errors.Join(os.MkdirAll(w.annPath("Fog"), 0o755), os.Mkdir(w.annPath("Fog/in"), 0))
		}, "shut Ann/Fog/in"},
		"shut beside the book": {func(w intake, _ string) error { return os.Mkdir(filepath.Join(w.library(), "x/in"), 0) }, "shut x/in"},
	} {
		t.Run(name, func(t *testing.T) {
			if strings.HasPrefix(c.want, "shut") && os.Geteuid() == 0 && !unprivileged() {
				t.Skip("root opens everything")
			}
			w := sound(t, map[string]audio{"x/deep/a.m4b": {"Fog", "Ann"}, "y/a.m4b": {"Sea", "Bob"}, "Cid/Old/a.m4b": {"Old", "Cid"}})
			picks, _, _ := w.moves(t)
			must(t, c.spoil(w, t.TempDir()))
			t.Cleanup(func() {
				for _, shut := range []string{w.annPath(""), w.annPath("Fog"), w.annPath("Fog/in"), filepath.Join(w.library(), "x/in")} {
					_ = os.Chmod(shut, 0o755)
				}
			})

			tell := func(list []FixSkip) (out []string) {
				for _, one := range list {
					out = append(out, one.Folder+" "+string(one.Why)+" "+strings.Join(one.Files, " "))
				}
				return out
			}
			want := []string{"x/deep " + c.want}
			if c.want == "" {
				want = nil
			}
			if fixes, left := w.offers(t); !slices.Equal(tell(left), want) || !slices.ContainsFunc(fixes, func(fix FolderFix) bool { return fix.Folder == "y" }) {
				t.Errorf("the list leaves out %q, want %q, of %d", tell(left), want, len(fixes)+len(left))
			}
			must(t, w.AskFolders(novels, picks))
			w.AwaitFix(t.Context(), novels)
			if now, err := w.Fixing(novels); err != nil || !slices.Equal(tell(now.Skipped), want) || now.Done != 2-len(want) {
				t.Errorf("the run leaves out %q, want %q %v", tell(now.Skipped), want, err)
			}
		})
	}
}

// unprivileged says whether folders can be shut even for this user, as in a user
// namespace: unshare -U.
func unprivileged() bool {
	dir, err := os.MkdirTemp("", "shut")
	if err != nil || os.Chmod(dir, 0) != nil {
		return false
	}
	_, err = os.ReadDir(dir)
	return errors.Join(err, os.Remove(dir)) != nil && err != nil
}

// The library itself cannot be read: then nothing is known of any book.
func TestLookNoLibrary(t *testing.T) {
	w := sound(t, map[string]audio{"x/a.m4b": {"Fog", "Ann"}})
	must(t, os.Rename(w.library(), w.library()+"-away"))
	if err := w.shelves[novels].lookAround(t.Context()); err == nil {
		t.Error("no library, and no error")
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
