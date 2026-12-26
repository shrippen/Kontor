package library_test

import (
	"fmt"
	"path"
	"slices"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/library"
)

// "Björk/Fog" with "ö" as one sign and as two.
const oneSign, twoSigns = "Bj\u00f6rk/Fog", "Bjo\u0308rk/Fog"

// taken runs the comparison with beets over a disk with folders, listed in the
// order given, and returns what differs and what is noted.
func taken(t *testing.T, folders []string, rows string) ([]library.Difference, string) {
	t.Helper()
	w := newWorld(t)
	for i, folder := range folders {
		for _, name := range []string{"1.flac", "2.flac"} {
			// The catalogue lists by artist first.
			w.audio(t, path.Join(folder, name), model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {fmt.Sprint(i)}})
		}
	}
	w.scan(t, library.Result{Albums: len(folders), Read: len(folders)})

	got, err := w.library.FromBeets(beetsWith(t, rows))
	if err != nil {
		t.Fatal(err)
	}
	// Only what these tests are about: not the tags.
	got = slices.DeleteFunc(got, func(d library.Difference) bool { return d.What == "artist" || d.What == "title" || d.What == "year" })
	var notes string
	if err := w.db.QueryRow(`SELECT coalesce((SELECT group_concat(folder || ' ' || added || iif(source = '', '', ' ' || source), ';' ORDER BY folder) FROM album_notes), '') || '|' ||
		coalesce((SELECT group_concat(folder || '/' || name, ';' ORDER BY folder, name) FROM track_notes), '')`).Scan(&notes); err != nil {
		t.Fatal(err)
	}
	return got, notes
}

// beetsItem is a row of beets: track n of an album in a folder.
func beetsItem(id, album int, folder string, n int, sung bool) string {
	out := fmt.Sprintf("INSERT INTO items VALUES (%d, cast('%s/%d.flac' AS BLOB), %d);", id, folder, n, album)
	if sung {
		out += fmt.Sprintf("INSERT INTO item_attributes VALUES (%d, 'lyrics_instrumental', '1');", id)
	}
	return out
}

func beetsAlbum(id, added int) string {
	return fmt.Sprintf("INSERT INTO albums VALUES (%d, %d, '', 'Fog', 0, NULL);", id, added)
}

// One album of beets written both ways is one album, with the marks of all of
// it, whichever row comes first.
func TestFromBeetsBothForms(t *testing.T) {
	for i, folders := range [][2]string{{oneSign, twoSigns}, {twoSigns, oneSign}} {
		// Track 1 and 2 are written one way each, both instrumental.
		sql := beetsAlbum(1, 100) + beetsItem(1, 1, folders[0], 1, true) + beetsItem(2, 1, folders[1], 2, true) +
			"INSERT INTO item_attributes VALUES (2, 'data_source', 'Discogs');"
		got, notes := taken(t, []string{twoSigns}, sql)
		if len(got) != 0 {
			t.Errorf("order %d: %+q", i, got)
		}
		if want := twoSigns + " 100 Discogs|" + twoSigns + "/1.flac;" + twoSigns + "/2.flac"; notes != want {
			t.Errorf("order %d: notes %+q", i, notes)
		}
	}
}

// Of two albums of beets the one written as the disk does keeps its notes; the
// other is told.
func TestFromBeetsTwoForms(t *testing.T) {
	for i, ids := range [][2]int{{1, 2}, {2, 1}} {
		typed, mac := ids[0], ids[1]
		got, notes := taken(t, []string{twoSigns}, beetsAlbum(typed, 100)+beetsAlbum(mac, 200)+
			beetsItem(1, typed, oneSign, 1, false)+beetsItem(2, mac, twoSigns, 2, true))
		want := []library.Difference{
			{Folder: twoSigns, What: "tracks", Beets: "1", Kontor: "2"},
			{Folder: twoSigns, What: "several albums in beets"},
		}
		if !slices.Equal(got, want) {
			t.Errorf("order %d: %+q", i, got)
		}
		if want := twoSigns + " 200|" + twoSigns + "/2.flac"; notes != want {
			t.Errorf("order %d: notes %+q", i, notes)
		}
	}
}

// Which folder of the disk an album of beets is in does not depend on how the
// catalogue lists them.
func TestFromBeetsWhichFolder(t *testing.T) {
	const upper = "BJO\u0308RK/Fog"
	for name, one := range map[string]struct {
		disk  [2]string
		beets string
		in    string // the folder noted
	}{
		"capitals before the form":         {[2]string{oneSign, twoSigns}, "bj\u00f6rk/Fog", oneSign},
		"a small letter with its own sign": {[2]string{"T\u0308/Fog", "Other/Fog"}, "\u1e97/Fog", "T\u0308/Fog"},
		"two that differ in capitals":      {[2]string{"AIR/Fog", "Air/Fog"}, "air/Fog", "Air/Fog"},
		"the form before the capitals":     {[2]string{twoSigns, upper}, oneSign, twoSigns},
		"the form before the capitals too": {[2]string{twoSigns, "BJ\u00d6RK/Fog"}, oneSign, twoSigns},
		// Meant by none: it stays where beets has it.
		"two of another form and case": {[2]string{twoSigns, upper}, "bj\u00f6rk/Fog", "bj\u00f6rk/Fog"},
		"other odd bytes":              {[2]string{"Air\xff/Fog", "Other/Fog"}, "Air\xfe/Fog", "Air\xfe/Fog"},
		"odd bytes, capitals beside":   {[2]string{"Air\xff/Fog", "Other/Fog"}, "Air\xff/FOG", "Air\xff/Fog"},
	} {
		for i := range 2 {
			disk := []string{one.disk[i], one.disk[1-i]}
			got, notes := taken(t, disk, beetsAlbum(1, 100)+beetsItem(1, 1, one.beets, 1, false))
			if notes != one.in+" 100|" {
				t.Errorf("%s, order %d: notes %+q, %+q", name, i, notes, got)
			}
		}
	}
}

// Of two albums of beets written another way than the disk, the one nearer to it
// keeps its notes: another form is nearer than other capitals.
func TestFromBeetsNearer(t *testing.T) {
	for i, ids := range [][2]int{{1, 2}, {2, 1}} {
		form, capitals := ids[0], ids[1]
		got, notes := taken(t, []string{twoSigns}, beetsAlbum(form, 100)+beetsAlbum(capitals, 200)+
			beetsItem(1, form, oneSign, 1, false)+beetsItem(2, capitals, "BJO\u0308RK/Fog", 2, true))
		if want := twoSigns + " 100|"; notes != want {
			t.Errorf("order %d: notes %+q, %+q", i, notes, got)
		}
	}
}

// Other capitals of some rows are still told once the rows are one album.
func TestFromBeetsJoinedCapitals(t *testing.T) {
	const upper = "BJO\u0308RK/Fog"
	for i, folders := range [][2]string{{upper, twoSigns}, {twoSigns, upper}} {
		got, _ := taken(t, []string{twoSigns}, beetsAlbum(1, 100)+
			beetsItem(1, 1, folders[0], 1, false)+beetsItem(2, 1, folders[1], 2, false))
		want := []library.Difference{{Folder: twoSigns, What: "folder", Beets: upper, Kontor: twoSigns}}
		if !slices.Equal(got, want) {
			t.Errorf("order %d: %+q", i, got)
		}
	}
}
