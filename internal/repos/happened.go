package repos

import (
	"cmp"
	"path"
	"time"

	"kontor/internal/model"
)

// What a folder came to in a time, for the report.
type cameAs int

const (
	cameNothing cameAs = iota // taken back, or failed
	cameNew
	cameCompleted // got its lacking tracks
	cameReplaced  // took the place of one that was there
)

// outcome is the last one of a folder; folders of different libraries are
// different ones.
type outcome struct {
	name   string
	as     cameAs
	failed bool // the last try did, whatever came of one before
}

// shelf is a folder and what was done there: a change that failed after an
// import leaves that as it is.
type shelf struct {
	library, folder string
	imported        bool
}

// Happened names what came in and what failed from one time until before
// another, in all libraries, the imports of a folder once by what came of them last. One
// taken back since is not named.
func (r *Changes) Happened(from, to time.Time) (out model.Happened, err error) {
	var order []shelf
	last := map[shelf]outcome{}
	err = eachRow(r.db, `SELECT c.library, c.kind = ?7, c.state, c.folder, c.title, c.replaces, c.joins,
			coalesce(a.artist, b.authors, ''), coalesce(a.title, b.title, '')
		FROM changes c
		LEFT JOIN albums a ON c.library = ?1 AND a.folder = c.folder
		LEFT JOIN books b ON c.library <> ?1 AND b.library = c.library AND b.folder = c.folder
		WHERE c.ended > 0 AND c.ended >= ?2 AND c.ended < ?3 AND (c.state = ?4 OR c.state IN (?5, ?6) AND c.kind = ?7)
		ORDER BY c.ended, c.id`,
		[]any{model.MusicLibrary, from.Unix(), to.Unix(), model.StateFailed, model.StateApplied, model.StateUndone, model.ChangeImport}, func(row scanner) error {
			var at shelf
			var state model.ChangeState
			var title, replaces, joins, by, name string
			if err := row.Scan(&at.library, &at.imported, &state, &at.folder, &title, &replaces, &joins, &by, &name); err != nil {
				return err
			}

			now, seen := last[at]
			now.failed = state == model.StateFailed
			// One that failed or was taken back leaves what another brought; what
			// is new stays new though completed or replaced since.
			if as := cameOf(state, replaces, joins); as != cameNothing && now.as != cameNew {
				now.as = as
			}
			if !seen {
				order = append(order, at)
			}

			// Not in the catalogue: the title of the change, which of an inbox
			// folder is its path.
			if title == at.folder {
				title = path.Base(title)
			}
			// An album is named as the title of its import is (model.Album).
			switch {
			case name == "":
			case at.library == model.MusicLibrary:
				name = model.Album{Title: name, Artist: by}.HistoryName()
			case by != "":
				name = by + " – " + name
			}
			now.name = model.OneLine(cmp.Or(name, title))
			last[at] = now
			return nil
		})
	if err != nil {
		return out, err
	}
	for _, at := range order {
		list(&out, at.library, last[at])
	}
	return out, nil
}

// cameOf is what an import, or a change that failed, brought.
func cameOf(state model.ChangeState, replaces, joins string) cameAs {
	switch {
	case state != model.StateApplied:
		return cameNothing
	case joins != "":
		return cameCompleted
	case replaces != "":
		return cameReplaced
	}
	return cameNew
}

// list adds an outcome to the names of its kind.
func list(out *model.Happened, library string, one outcome) {
	if one.failed {
		out.Failed = append(out.Failed, one.name)
	}
	to := &out.Albums
	switch {
	case one.as == cameNothing:
		return
	case library != model.MusicLibrary:
		to = &out.Books
	case one.as == cameCompleted:
		to = &out.Completed
	case one.as == cameReplaced:
		to = &out.Replaced
	}
	*to = append(*to, one.name)
}
