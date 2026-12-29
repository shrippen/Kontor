package repos

import (
	"database/sql"

	"kontor/internal/model"
)

// supersede frees what older previews would write once the owner has a newer
// one (id) of the same: for an import of the same files in the inbox, for
// pictures of the same folder, and for a book any change of its fields or cover.
// Pages offer the newest only; the older ones are
// refused, see change.ErrSuperseded. A try of Kontor's own takes no one's
// place. When a change is over, a trigger frees it (migration 0081).
func (r *Changes) supersede(tx *sql.Tx, id int64, change model.Change) error {
	if change.State != model.StatePlanned || change.Origin != model.OriginOwner {
		return nil
	}

	var older string
	also := change.Kind // a second kind whose previews this one replaces
	var args []any      // from ?6 on
	switch change.Kind {
	case model.ChangeImport:
		// From the few steps of this one: CROSS JOIN and + keep it from reading
		// all of the inbox.
		older = "id IN (SELECT o.change_id FROM steps n CROSS JOIN steps o ON o.from_root = n.from_root AND o.from_rel = n.from_rel WHERE n.change_id = ?1 AND +n.from_root = ?6)"
		args = append(args, model.RootInbox)
	case model.ChangePicture, model.ChangeEdit:
		older = "folder = ?6"
		args = append(args, change.Folder)
		switch {
		case r.library != model.MusicLibrary: // a book's cover comes with or without fields
			also = model.ChangeEdit
			if change.Kind == model.ChangeEdit {
				also = model.ChangePicture
			}
		case change.Kind == model.ChangeEdit: // of the music, tags are small
			return nil
		}
	default: // texts and tags are small
		return nil
	}
	_, err := tx.Exec("DELETE FROM contents WHERE change_id IN (SELECT id FROM changes WHERE id < ?1 AND library = ?2 AND kind IN (?3, ?4) AND state = ?5 AND "+older+")",
		append([]any{id, r.library, change.Kind, also, model.StatePlanned}, args...)...)
	return err
}
