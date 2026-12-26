package repos_test

import (
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// A name that is no UTF-8 comes back byte for byte.
func TestCheckKeepsNames(t *testing.T) {
	store := repos.NewOriginals(testkit.Database(t))
	file := []model.Measured{{File: model.File{Name: "K\xf6nig.m4b", Size: 1, Changed: time.Unix(1, 2), Touched: time.Unix(3, 4)}, Length: time.Second}}
	if err := store.PutCheck(model.OriginalCheck{Name: "K\xf6", Sources: file, M4B: file}); err != nil {
		t.Fatal(err)
	}

	found, err := store.Checks()
	if err != nil {
		t.Fatal(err)
	}
	for _, got := range [][]model.Measured{found["K\xf6"].Sources, found["K\xf6"].M4B} {
		if len(got) != 1 || got[0].Name != file[0].Name || !got[0].Changed.Equal(file[0].Changed) || got[0].Length != time.Second {
			t.Errorf("%+v", got)
		}
	}
}
