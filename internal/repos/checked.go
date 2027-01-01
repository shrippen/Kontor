package repos

import (
	"context"
	"time"

	"kontor/internal/model"
)

// sameFile joins a check with the file it was made of.
const sameFile = "f.folder = c.folder AND f.name = c.name AND f.size = c.size AND f.changed = c.changed"

// Unchecked returns the audio files that were not checked as they are now,
// or could not be read then, or were checked by coarser rules (Z-02), by folder, and forgets the checks of files that are gone.
func (r *Albums) Unchecked(ctx context.Context) ([]model.AlbumFile, error) {
	if err := forgetGone(ctx, r.db, "checked AS c", sameFile); err != nil {
		return nil, err
	}
	return collect(r.db, `SELECT f.folder, f.name, f.size, f.changed FROM tracks t
		JOIN files f ON f.folder = t.folder AND f.name = t.name
		WHERE NOT EXISTS (SELECT 1 FROM checked c WHERE `+sameFile+` AND c.damage <> ? AND c.again = 0) ORDER BY f.folder, f.name`,
		[]any{model.Unread}, func(row scanner) (model.AlbumFile, error) {
			var file model.AlbumFile
			var changed int64
			if err := row.Scan(&file.Folder, &file.Name, &file.Size, &changed); err != nil {
				return file, err
			}
			file.Changed = time.Unix(0, changed)
			return file, nil
		})
}

// SetChecked keeps what the check of a file found.
func (r *Albums) SetChecked(file model.AlbumFile, found model.Damage) error {
	_, err := r.db.Exec("INSERT OR REPLACE INTO checked (folder, name, size, changed, damage) VALUES (?, ?, ?, ?, ?)",
		file.Folder, file.Name, file.Size, file.Changed.UnixNano(), found)
	return err
}

// Damaged returns the files found damaged that are still the same, by
// folder. Those that lack only their last moment are none.
func (r *Albums) Damaged() (map[string][]model.Damaged, error) {
	return r.found("c.damage <> '' AND c.damage <> ?")
}

// Frayed is Damaged for the files that lack only their last moment.
func (r *Albums) Frayed() (map[string][]model.Damaged, error) {
	return r.found("c.damage = ?")
}

// found returns the checks that fit where, whose value is Frayed.
func (r *Albums) found(where string) (map[string][]model.Damaged, error) {
	return grouped(r.db, "SELECT c.folder, c.name, c.damage FROM checked c JOIN files f ON "+sameFile+" WHERE "+where+" ORDER BY c.folder, c.name",
		[]any{model.Frayed}, func(row scanner) (string, model.Damaged, error) {
			var folder string
			var d model.Damaged
			err := row.Scan(&folder, &d.File, &d.What)
			return folder, d, err
		})
}

// Checked counts the audio files that were checked as they are now, and all
// of them.
func (r *Albums) Checked() (done, all int, err error) {
	err = r.db.QueryRow("SELECT (SELECT COUNT(*) FROM checked c JOIN files f ON "+sameFile+"), (SELECT COUNT(*) FROM tracks)").Scan(&done, &all)
	return done, all, err
}
