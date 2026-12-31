package repos

import (
	"strings"

	"kontor/internal/model"
)

// hitBy is the SQL, and its arguments, that says whether a filter fits a change
// c of batched; u is the change an undo takes back. "1" fits all.
func hitBy(f model.ChangeFilter) (string, []any) {
	var all []string
	var args []any
	add := func(where string, of ...any) {
		all = append(all, "("+where+")")
		args = append(args, of...)
	}

	// Not LIKE: it would read % and _ as patterns, and fold ASCII only.
	if f.Text != "" {
		add(`instr(folded(c.title || char(10) || c.folder || char(10) || c.replaces
			|| coalesce(char(10) || u.title || char(10) || u.folder || char(10) || u.replaces, '')), ?) > 0`,
			strings.ToLower(f.Text))
	}
	if f.Sort != "" {
		where, of := sortedAs(f.Sort)
		add(where, of...)
	}
	switch f.Stand {
	case model.StandFailed:
		add("c.state IN (?, ?)", model.StateFailed, model.StateStuck)
	case model.StandUndone:
		add("c.state = ?", model.StateUndone)
	}

	if len(all) == 0 {
		return "1", nil
	}
	return strings.Join(all, " AND "), args
}

// sortedAs is change.DeedOf in SQL, coarser. An undo is what it takes back.
func sortedAs(sort model.ChangeSort) (string, []any) {
	const (
		kind = "coalesce(u.kind, c.kind)"
		of   = "coalesce(u.id, c.id)" // whose steps tell
		// shelve: its first step tells where the folder went.
		trashed = "EXISTS (SELECT 1 FROM steps s WHERE s.change_id = " + of + " AND s.seq = 0 AND s.to_root = ?)"
		// edit: of lyrics alone if it writes them and no other tag. The other
		// tag is asked first: of most edits the first step answers.
		written = "EXISTS (SELECT 1 FROM steps s, json_each(s.after) j WHERE s.change_id = " + of + " AND j.key "
		other   = written + "<> ?)"
		lyrics  = written + "= ?)"
	)
	switch sort {
	case model.SortStore:
		return kind + " = ?", []any{model.ChangeImport}
	case model.SortPictures:
		return kind + " = ?", []any{model.ChangePicture}
	case model.SortMove:
		return kind + " = ?", []any{model.ChangeMove}
	case model.SortRemoved:
		return kind + " = ? OR " + kind + " = ? AND " + trashed, []any{model.ChangeRemove, model.ChangeShelve, model.RootTrash}
	case model.SortInbox:
		return kind + " = ? AND NOT " + trashed, []any{model.ChangeShelve, model.RootTrash}
	case model.SortLyrics:
		// The only texts of the music are lyrics, those of books are not.
		return kind + " = ? AND c.library = ? OR " + kind + " = ? AND NOT " + other + " AND " + lyrics,
			[]any{model.ChangeText, model.MusicLibrary, model.ChangeEdit, model.TagLyrics, model.TagLyrics}
	case model.SortTags:
		return kind + " = ? AND c.library <> ? OR " + kind + " = ? AND (" + other + " OR NOT " + lyrics + ")",
			[]any{model.ChangeText, model.MusicLibrary, model.ChangeEdit, model.TagLyrics, model.TagLyrics}
	}
	return "1", nil
}
