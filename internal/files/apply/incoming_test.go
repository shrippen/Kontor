package apply_test

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

func fog(root model.Root) model.Place { return model.Place{Root: root, Rel: "auto/Fog"} }

// uploads lists the folders in the inbox that are not complete.
func uploads(t *testing.T, folders files.Folders) []string {
	t.Helper()
	left, err := filepath.Glob(filepath.Join(folders[model.RootInbox], ".kontor-upload-*"))
	if err != nil {
		t.Fatal(err)
	}
	return left
}

// The folder shows only once it is complete, all at once.
func TestIncomingLands(t *testing.T) {
	folders := testkit.Folders(t)
	in, err := apply.New(folders, apply.Writable).Receive()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"01.flac", "CD2/01.flac"} {
		if err := in.File(name, strings.NewReader("sound of "+name)); err != nil {
			t.Fatal(err)
		}
	}
	there := filepath.Join(folders[model.RootInbox], "auto/Fog")
	if _, err := os.Stat(there); err == nil {
		t.Error("the folder shows before it is complete")
	}

	if err := in.Land(fog(model.RootInbox)); err != nil {
		t.Fatal(err)
	}
	if err := in.Drop(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"01.flac", "CD2/01.flac"} {
		if got, err := os.ReadFile(filepath.Join(there, name)); err != nil || string(got) != "sound of "+name {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
	if info, err := os.Stat(there); err != nil || info.Mode().Perm()&0o055 != 0o055 {
		t.Errorf("mode %v %v: others cannot read it", info.Mode(), err)
	}
	if left := uploads(t, folders); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

// Nothing lands outside the inbox or on another folder, and what broke off
// leaves nothing.
func TestIncomingRefuses(t *testing.T) {
	folders := testkit.Folders(t)
	taken := filepath.Join(folders[model.RootInbox], "auto/Fog")
	if err := os.MkdirAll(taken, 0o755); err != nil {
		t.Fatal(err)
	}
	broken := io.MultiReader(strings.NewReader("half"), iotest.ErrReader(io.ErrUnexpectedEOF))

	for name, c := range map[string]struct {
		do   func(in *apply.Incoming) error
		want error
	}{
		"taken":      {func(in *apply.Incoming) error { return in.Land(fog(model.RootInbox)) }, apply.ErrExists},
		"library":    {func(in *apply.Incoming) error { return in.Land(fog(model.RootLibrary)) }, files.ErrOutside},
		"up":         {func(in *apply.Incoming) error { return in.File("../01.flac", strings.NewReader("x")) }, files.ErrOutside},
		"absolute":   {func(in *apply.Incoming) error { return in.File("/01.flac", strings.NewReader("x")) }, files.ErrOutside},
		"land up":    {func(in *apply.Incoming) error { return in.Land(model.Place{Root: model.RootInbox, Rel: "../Fog"}) }, files.ErrOutside},
		"broken off": {func(in *apply.Incoming) error { return in.File("02.flac", broken) }, io.ErrUnexpectedEOF},
		"twice": {func(in *apply.Incoming) error {
			return errors.Join(in.File("02.flac", strings.NewReader("a")), in.File("02.flac", strings.NewReader("b")))
		}, apply.ErrExists},
	} {
		in, err := apply.New(folders, apply.Writable).Receive()
		if err != nil {
			t.Fatal(err)
		}
		if err := c.do(in); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
		if err := in.Drop(); err != nil {
			t.Fatal(err)
		}
		if left := uploads(t, folders); len(left) != 0 {
			t.Errorf("%s left behind: %v", name, left)
		}
	}

	if _, err := apply.New(folders, apply.ReadOnly).Receive(); !errors.Is(err, apply.ErrReadOnly) {
		t.Errorf("read-only: %v", err)
	}
	if inside, err := os.ReadDir(taken); err != nil || len(inside) != 0 {
		t.Errorf("the folder there was altered: %v %v", inside, err)
	}
}

// What a crash left goes with the next upload; one still running stays.
func TestIncomingSweeps(t *testing.T) {
	folders := testkit.Folders(t)
	crashed := filepath.Join(folders[model.RootInbox], ".kontor-upload-1")
	if err := os.MkdirAll(filepath.Join(crashed, "CD1"), 0o700); err != nil {
		t.Fatal(err)
	}
	w := apply.New(folders, apply.Writable)
	first, err := w.Receive()
	if err != nil {
		t.Fatal(err)
	}
	defer first.Drop()
	second, err := w.Receive()
	if err != nil {
		t.Fatal(err)
	}
	defer second.Drop()

	if _, err := os.Stat(crashed); err == nil {
		t.Error("the one a crash left is still there")
	}
	if left := uploads(t, folders); len(left) != 2 {
		t.Errorf("running: %v, want two", left)
	}
	if err := first.File("01.flac", strings.NewReader("x")); err != nil {
		t.Errorf("the first one is gone: %v", err)
	}
}
