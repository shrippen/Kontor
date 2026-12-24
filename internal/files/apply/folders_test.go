package apply_test

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

const accessACL = "system.posix_acl_access"

// acl is one as the disk keeps it: rwx for the owner and a user, r-x for the
// group, nothing for others. The mode shows "rwx" for the group: that is the mask.
func acl() []byte {
	const nobody = 0xffffffff
	out := binary.LittleEndian.AppendUint32(nil, 2)
	for _, entry := range []struct {
		tag, perm uint16
		id        uint32
	}{{1, 7, nobody}, {2, 7, 1234}, {4, 5, nobody}, {0x10, 7, nobody}, {0x20, 0, nobody}} {
		out = binary.LittleEndian.AppendUint16(out, entry.tag)
		out = binary.LittleEndian.AppendUint16(out, entry.perm)
		out = binary.LittleEndian.AppendUint32(out, entry.id)
	}
	return out
}

// Nobody may do more in the new folder of a book than in the old one, at no
// moment: not the group of Kontor in place of the other, nor the group whose
// right an ACL held back.
func TestFolderNeverOpener(t *testing.T) {
	for name, c := range map[string]struct {
		mode    os.FileMode
		foreign bool // the group cannot be given
		acl     bool // the old folder has one
		handed  bool // the new one inherits one
		want    os.FileMode
	}{
		"all is given":          {mode: 0o770 | os.ModeSetgid, want: 0o770 | os.ModeSetgid},
		"group kept back":       {mode: 0o770 | os.ModeSetgid, foreign: true, want: 0o700},
		"others may read":       {mode: 0o775 | os.ModeSetgid, foreign: true, want: 0o755},
		"the group may less":    {mode: 0o705, foreign: true, want: 0o700},
		"an ACL":                {mode: 0o770, acl: true, want: 0o700},
		"an ACL from the above": {mode: 0o770, handed: true, want: 0o700},
	} {
		t.Run(name, func(t *testing.T) {
			folders := testkit.Folders(t)
			library := folders[model.RootLibrary]
			old, made := filepath.Join(library, "Ann/a"), filepath.Join(library, "Ann/b")
			testkit.Audio(t, filepath.Join(old, "1.flac"), nil)
			if err := os.Chmod(old, c.mode); err != nil {
				t.Fatal(err)
			}
			for at, attr := range map[string]string{old: accessACL, filepath.Dir(old): "system.posix_acl_default"} {
				if at == old && !c.acl || at != old && !c.handed {
					continue
				}
				if err := unix.Setxattr(at, attr, acl(), 0); err != nil {
					t.Skipf("no ACL here: %v", err)
				}
			}

			w := apply.New(folders, apply.Writable)
			w.HookChown(func(path string, _, _ int) error {
				if info, err := os.Stat(path); err != nil || info.Mode().Perm()&0o077 != 0 {
					t.Errorf("open meanwhile: %v %v", info.Mode(), err)
				}
				if c.foreign {
					return unix.EPERM
				}
				return nil
			})
			step := model.Step{Kind: model.StepMove, From: place(model.RootLibrary, "Ann/a/1.flac"), To: place(model.RootLibrary, "Ann/b/1.flac"), Depth: 1}
			if err := w.Do(step); err != nil {
				t.Fatal(err)
			}
			if info, err := os.Stat(made); err != nil || info.Mode() != c.want|os.ModeDir {
				t.Errorf("%v, want %v, %v", info.Mode(), c.want, err)
			}
		})
	}
}
