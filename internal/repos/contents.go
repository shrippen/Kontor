package repos

import (
	"database/sql"

	"kontor/internal/model"
)

// supersede frees what older previews would write once the owner has a newer
// one (id) of the same: for an import of the same files in the inbox, for
// pictures of the same folder. Pages offer the newest only; the older ones are
// refused, see change.ErrSuperseded. A try of Kontor's own takes no one's
// place. When a change is over, a trigger frees it (migration 0081).
func (r *Changes) supersede(tx *sql.Tx, id int64, change model.Change) error {
	if change.State != model.StatePlanned || change.Origin != model.OriginOwner {
		return nil
	}

	var older string
	args := []any{id, r.library, change.Kind, model.StatePlanned}
	switch change.Kind {
	case model.ChangeImport:
		// From the few steps of this one: CROSS JOIN and + keep it from reading
		// all of the inbox.
		older = "id IN (SELECT o.change_id FROM steps n CROSS JOIN steps o ON o.from_root = n.from_root AND o.from_rel = n.from_rel WHERE n.change_id = ?1 AND +n.from_root = ?5)"
		args = append(args, model.RootInbox)
	case model.ChangePicture:
		older = "folder = ?5"
		args = append(args, change.Folder)
	case model.ChangeEdit:
		// A book that gets a cover with its fields; of the music, tags are small.
		if r.library == model.MusicLibrary {
			return nil
		}
		older = "folder = ?5"
		args = append(args, change.Folder)
	default: // texts and tags are small
		return nil
	}
	_, err := tx.Exec("DELETE FROM contents WHERE change_id IN (SELECT id FROM changes WHERE id < ?1 AND library = ?2 AND kind = ?3 AND state = ?4 AND "+older+")", args...)
	return err
}
