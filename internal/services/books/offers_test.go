package books

import (
	"context"
	"errors"
	"os"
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

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
