package scan

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"kontor/internal/model"
)

// A link to a file in the same library counts with size and time of that file,
// else a change there is not seen. A target is never gone to before it is known
// to lie in the library: one outside may be away for a while, which must not
// look like a change, or on a drive that hangs.
//
//	B/1.flac ─► ../A/1.flac          followed
//	B/2.flac ─► /mnt/nas/2.flac      counts as itself
//	B/3.flac ─► ../A/nas/3.flac      as well: "nas" is a link

// libraryOf is the folder of the library abs lies in as place, "" for the other
// roots, whose links count as themselves.
func libraryOf(abs string, place model.Place) string {
	if place.Root != model.RootLibrary {
		return ""
	}
	for rel := filepath.Clean(place.Rel); rel != "."; rel = filepath.Dir(rel) {
		abs = filepath.Dir(abs)
	}
	return abs
}

// behind is the file a link leads to, if every step there from the library's
// folder is a real folder. In any doubt there is none.
func behind(library, link string) (fs.FileInfo, bool) {
	// Cleaning "nas/.." by name would miss where the link "nas" leads.
	target, err := os.Readlink(link)
	if err != nil || target != filepath.Clean(target) {
		return nil, false
	}

	// An absolute target that names the library otherwise is not followed.
	var rel string
	if filepath.IsAbs(target) {
		rel, err = filepath.Rel(library, target)
	} else {
		rel, err = filepath.Rel(library, filepath.Dir(link))
		rel = filepath.Join(rel, target) // above the library it starts with ".."
	}
	if err != nil || !filepath.IsLocal(rel) {
		return nil, false
	}

	var info fs.FileInfo
	at := library
	for _, name := range strings.Split(rel, string(filepath.Separator)) {
		if info != nil && !info.IsDir() {
			return nil, false
		}
		at = filepath.Join(at, name)
		if info, err = os.Lstat(at); err != nil {
			return nil, false
		}
	}
	return info, info.Mode().IsRegular()
}
