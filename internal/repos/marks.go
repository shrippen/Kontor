package repos

import "kontor/internal/model"

// A mark is kept by folder and name, with the size and time of its file. A
// rename outside Kontor leaves both, so the file is told by them:
//
//	"One/1.flac" (900 B, 12:00) marked ─► "Uno/a.flac" (900 B, 12:00) marked too
//
// The old mark stays, for a folder that comes back.

// inheritMark marks a file new to the catalogue if it is a marked one.
const inheritMark = `INSERT OR IGNORE INTO track_notes (folder, name, instrumental, size, changed)
	SELECT ?1, ?2, 1, ?3, ?4
	WHERE NOT EXISTS (SELECT 1 FROM files WHERE folder = ?1 AND name = ?2)
		AND EXISTS (SELECT 1 FROM track_notes WHERE size = ?3 AND changed = ?4 AND instrumental = 1)`

// inheritMarks runs for a scanned album before its old rows go, so that only
// new names are asked. Kontor's own renames are follow's.
func inheritMarks(tx execer, entry model.Entry) error {
	for _, t := range entry.Tracks {
		if _, err := tx.Exec(inheritMark, entry.Album.Folder, t.Name, t.Size, t.Changed.UnixNano()); err != nil {
			return err
		}
	}
	return nil
}

// unmark takes the mark of a track back, and those of files that are gone and
// were the same: they would bring it back at the next rename.
func unmark(tx execer, folder, name string) error {
	if _, err := tx.Exec(`DELETE FROM track_notes
		WHERE (size, changed) = (SELECT size, changed FROM files WHERE folder = ? AND name = ?)
			AND NOT EXISTS (SELECT 1 FROM files f WHERE f.folder = track_notes.folder AND f.name = track_notes.name)`,
		folder, name); err != nil {
		return err
	}
	_, err := tx.Exec("DELETE FROM track_notes WHERE folder = ? AND name = ?", folder, name)
	return err
}
