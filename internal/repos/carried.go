package repos

import (
	"encoding/json"
	"encoding/json/jsontext"
	"slices"
	"strings"

	"kontor/internal/model"
)

// Carried counts, for every tag, the albums whose first track has it. named
// gives the names that stand for one tag one name, e.g. "YEAR" and "DATE".
// The tags are read token by token: SQLite's json_each took 200 ms for 7,000
// albums, decoding each into a map 100 ms, this takes 30.
func (r *Albums) Carried(named func(string) string) ([]model.Carried, error) {
	rows, err := r.db.Query(`SELECT a.folder, g.tags FROM albums a
		JOIN tracks t ON t.id = (SELECT min(id) FROM tracks WHERE folder = a.folder AND problem = '')
		JOIN track_tags g ON g.track_id = t.id ORDER BY a.folder`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	found := map[string]*model.Carried{}
	var tokens jsontext.Decoder
	for rows.Next() {
		var folder, tags string
		if err := rows.Scan(&folder, &tags); err != nil {
			return nil, err
		}
		tokens.Reset(strings.NewReader(tags))
		if err := countTags(&tokens, folder, named, found); err != nil {
			return nil, err
		}
	}

	out := make([]model.Carried, 0, len(found))
	for _, tag := range found {
		out = append(out, *tag)
	}
	slices.SortFunc(out, func(a, b model.Carried) int { return strings.Compare(a.Name, b.Name) })
	return out, rows.Err()
}

// countTags adds the tags of one album, an object of name and values, to
// found, each tag once; the first album that has a tag gives its example.
func countTags(tokens *jsontext.Decoder, folder string, named func(string) string, found map[string]*model.Carried) error {
	if _, err := tokens.ReadToken(); err != nil {
		return err
	}
	seen := map[string]bool{}
	for tokens.PeekKind() == '"' {
		token, err := tokens.ReadToken()
		if err != nil {
			return err
		}
		name := named(token.String())
		values, err := tokens.ReadValue()
		if err != nil {
			return err
		}
		if string(values) == "[]" || string(values) == "null" || seen[name] {
			continue
		}
		seen[name] = true

		if tag := found[name]; tag != nil {
			tag.Albums++
			continue
		}
		tag := &model.Carried{Name: name, Albums: 1, Folder: folder}
		if err := json.Unmarshal(values, &tag.Example); err != nil {
			return err
		}
		found[name] = tag
	}
	return nil
}
