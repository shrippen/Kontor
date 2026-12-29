package scan_test

import (
	"testing"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// A joined audiobook is easily larger than 2 GiB; TagLib in WebAssembly could
// not read past 2^31 (#390).
func TestReadLarge(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Audio(t, folders[model.RootLibrary]+"/A/x.m4b", model.Tags{"TITLE": {"Fog"}})
	testkit.Grow(t, folders[model.RootLibrary]+"/A/x.m4b", 5<<30)

	found, err := scan.Folder(folders, model.Place{Root: model.RootLibrary, Rel: "A"})
	if err != nil || len(found.Tracks) != 1 {
		t.Fatalf("%v %v", found, err)
	}
	if one := found.Tracks[0]; one.Problem != "" || one.Length == 0 || one.Tags["TITLE"][0] != "Fog" {
		t.Errorf("problem %q, length %v, tags %v", one.Problem, one.Length, one.Tags)
	}
}
