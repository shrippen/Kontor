package repos

import (
	"cmp"
	"path"
	"time"

	"kontor/internal/model"
)

// Happened names what came in and what failed from one time until before
// another, in all libraries, each folder once. An import taken back since is
// not named.
func (r *Changes) Happened(from, to time.Time) (out model.Happened, err error) {
	rows, err := r.db.Query(`SELECT c.library, c.state, c.folder, c.title,
			coalesce(a.artist, b.authors, ''), coalesce(a.title, b.title, '')
		FROM changes c
		LEFT JOIN albums a ON c.library = ?1 AND a.folder = c.folder
		LEFT JOIN books b ON c.library <> ?1 AND b.library = c.library AND b.folder = c.folder
		WHERE c.ended > 0 AND c.ended >= ?2 AND c.ended < ?3 AND (c.state = ?4 OR c.state = ?5 AND c.kind = ?6)
		ORDER BY c.ended, c.id`,
		model.MusicLibrary, from.Unix(), to.Unix(), model.StateFailed, model.StateApplied, model.ChangeImport)
	if err != nil {
		return out, err
	}
	defer rows.Close()

	type one struct {
		library, folder string
		state           model.ChangeState
	}
	seen := map[one]bool{}
	for rows.Next() {
		var key one
		var title, by, name string
		if err := rows.Scan(&key.library, &key.state, &key.folder, &title, &by, &name); err != nil {
			return out, err
		}
		if seen[key] {
			continue
		}
		seen[key] = true

		// Not in the catalogue: the title of the change, which of an inbox
		// folder is its path.
		if title == key.folder {
			title = path.Base(title)
		}
		if name != "" && by != "" {
			name = by + " – " + name
		}
		name = model.OneLine(cmp.Or(name, title))

		switch {
		case key.state == model.StateFailed:
			out.Failed = append(out.Failed, name)
		case key.library == model.MusicLibrary:
			out.Albums = append(out.Albums, name)
		default:
			out.Books = append(out.Books, name)
		}
	}
	return out, rows.Err()
}
