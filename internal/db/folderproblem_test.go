package db

import (
	"path/filepath"
	"testing"

	"kontor/internal/model"
)

// Problems stored as one sentence get their kind, and read as before: the API
// and a preview that waits for its retry know them by these words.
func TestOpenOldProblems(t *testing.T) {
	const (
		namesake = "import: another album took this folder meanwhile; a new preview adds what tells them apart"
		latin    = "Pr\xe9lude/01 \xfc.flac" // a file name need not be UTF-8
	)
	cases := map[string]model.FolderProblem{
		"":                                    {},
		"no audio files":                      {Kind: model.ProblemOther, Text: "no audio files"},
		"importing: odd":                      {Kind: model.ProblemOther, Text: "importing: odd"},
		"tags: move: them":                    {Kind: model.ProblemOther, Text: "tags: move: them"},
		"import: no space: Ünder":             {Kind: model.ProblemImport, Text: "no space: Ünder"},
		"preview: " + latin:                   {Kind: model.ProblemPreview, Text: latin},
		"move: a: b":                          {Kind: model.ProblemMove, Text: "a: b"},
		"delete: gone":                        {Kind: model.ProblemDelete, Text: "gone"},
		"split: the target exists":            {Kind: model.ProblemSplit, Text: "the target exists"},
		namesake:                              {Kind: model.ProblemNamesake},
		"the tags name no album or no artist": {Kind: model.ProblemNameless},

		"no ordinary file: " + latin:                {Kind: model.ProblemOdd, File: latin},
		"no right to look into preview/Ü: x":        {Kind: model.ProblemShut, File: "preview/Ü: x"},
		"the preview is out of date: CD1/" + latin:  {Kind: model.ProblemOutdated, File: "CD1/" + latin},
		"a tag would be lost: \xfc.m4a/MOOD/X:2":    {Kind: model.ProblemUnfit, File: "\xfc.m4a", Text: "MOOD/X:2"},
		"keeps its ending: mp4+hidden/CD1/" + latin: {Kind: model.ProblemEnding, File: "CD1/" + latin, Text: "mp4+hidden"},

		"import: these files stayed behind, the library has them already":              {Kind: model.ProblemLeft},
		"import: these files stayed behind, you left them out of the album":            {Kind: model.ProblemLeftOut},
		"import: these files stayed behind, you left them out or the library has them": {Kind: model.ProblemLeftJoin},
	}

	path := filepath.Join(t.TempDir(), "kontor.db")
	old := openAt(t, path, "0089_folder_problem.sql")
	for words := range cases {
		if _, err := old.Exec(`INSERT INTO matches (folder, changed, files, bytes, searched, candidates, problem)
			VALUES (?, 0, 1, 1, 0, 'null', ?)`, words, words); err != nil {
			t.Fatal(err)
		}
	}
	old.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	rows, err := d.Query("SELECT folder, problem_kind, problem_file, problem FROM matches")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	read := 0
	for rows.Next() {
		var words string
		var got model.FolderProblem
		if err := rows.Scan(&words, &got.Kind, &got.File, &got.Text); err != nil {
			t.Fatal(err)
		}
		read++
		if got != cases[words] {
			t.Errorf("%q: %#v, want %#v", words, got, cases[words])
		}
		if got.String() != words {
			t.Errorf("%q reads %q", words, got)
		}
	}
	if err := rows.Err(); err != nil || read != len(cases) {
		t.Errorf("%d rows read, %v", read, err)
	}
}
