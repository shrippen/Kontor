package web_test

import (
	"context"
	"crypto/sha256"
	"fmt"
	"math/rand/v2"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/albumcare"
	"kontor/internal/testkit"
)

// byTitle takes the same print of the files of one title, in whatever format
// and folder; "1.flac" of the other albums are all different.
type byTitle struct{}

func (byTitle) Raw(_ context.Context, file string) ([]uint32, time.Duration, error) {
	name := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	if name == "1" {
		name = filepath.Dir(file)
	}
	r := rand.New(rand.NewChaCha8(sha256.Sum256([]byte(name))))
	items := make([]uint32, 200)
	for i := range items {
		items[i] = r.Uint32()
	}
	return items, 30 * time.Second, nil
}

// doubleAlbums are two albums of which one holds all of the other, lossless.
func doubleAlbums(t *testing.T) manyWorld {
	t.Helper()
	w := manyAlbums(t)
	for folder, ext := range map[string]string{"Bo/Sea": ".flac", "Cy/Sea": ".mp3"} {
		for _, name := range []string{"Tide", "Gull"} {
			testkit.Audio(t, filepath.Join(w.dir, folder, name+ext), model.Tags{"ALBUM": {"Sea"}, "ALBUMARTIST": {strings.Split(folder, "/")[0]}, "TITLE": {name}})
		}
	}
	if err := os.WriteFile(filepath.Join(w.dir, "Cy/Sea/notes.txt"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := w.lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.lib.UsePrinter(byTitle{})
	if _, err := w.lib.PrintSound(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := w.lib.FindDoubles(); err != nil {
		t.Fatal(err)
	}
	return w
}

// The page of doubles leads to the albums that are there twice: nothing is
// picked, the pick is asked about once more, and the run is taken back (Z-08).
func TestTwicePages(t *testing.T) {
	w := doubleAlbums(t)
	_, doubles := get(t, w.server, "/wartung/doppelte", "de")
	inOrder(t, doubles, `action="/wartung/doppelte/alben"`, "Doppelte Alben suchen")

	if _, at := postLocation(t, w.server, "/wartung/doppelte/alben", nil); at != "/durchgang" {
		t.Fatal(at)
	}
	preview := w.stage(t, albumcare.StagePlanned)
	inOrder(t, preview, "1 Album liegt ganz in einem anderen.", "Verlustfrei vor verlustbehaftet.", "Geht", "Bleibt", "Cy/Sea", "Bo/Sea",
		"Weitere Dateien", "notes.txt", `name="paar0" value="gehen"`, "Cy/Sea entfernen", `value="tauschen"`, "Beide behalten")
	if strings.Contains(preview, "checked") {
		t.Error("something is picked")
	}

	id := previewID.FindStringSubmatch(preview)
	if id == nil {
		t.Fatal(preview)
	}
	form := url.Values{"change": {id[1]}, "paar0": {"gehen"}}
	_, ask := postBody(t, w.server, "/durchgang/doppelte", form)
	inOrder(t, ask, "Doppelte Alben entfernen?", "1 Album geht in den Papierkorb.", "Cy/Sea", "bleibt: Bo/Sea", `name="paar0" value="gehen"`, "In den Papierkorb legen")
	if _, err := os.Stat(filepath.Join(w.dir, "Cy/Sea/Tide.mp3")); err != nil {
		t.Fatal("the question removed", err)
	}

	form.Set("confirm", "1")
	postLocation(t, w.server, "/durchgang/doppelte", form)
	inOrder(t, w.stage(t, albumcare.StageDone), "Entfernt: 1 von 1", "Alle dieses Durchgangs zurücknehmen (1)")
	if _, err := os.Stat(filepath.Join(w.dir, "Cy/Sea")); !os.IsNotExist(err) {
		t.Fatal("still there", err)
	}
	_, history := get(t, w.server, "/verlauf", "de")
	inOrder(t, history, "als doppelt entfernt")

	postLocation(t, w.server, "/durchgang/zurueck", url.Values{"durchgang": {"1"}, "confirm": {"1"}})
	inOrder(t, w.stage(t, albumcare.StageDone), "Zurückgenommen: 1 von 1")
	if _, err := os.Stat(filepath.Join(w.dir, "Cy/Sea/notes.txt")); err != nil {
		t.Fatal(err)
	}
}

// printed reads the library of a page test and takes the prints.
func (w manyWorld) printed(t *testing.T) {
	t.Helper()
	if _, err := w.lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.lib.UsePrinter(byTitle{})
	if _, err := w.lib.PrintSound(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// The preview and the question name what goes along with the discs, and what
// stays beside them.
func TestTwiceLoosePages(t *testing.T) {
	w := manyAlbums(t)
	for folder, ext := range map[string]string{"Dee/Reef": ".flac", "Eve/Reef/CD": ".mp3", "Fay/Surf": ".flac", "Gil/Surf (Disc ": ".mp3"} {
		for i, name := range []string{"one", "two"} {
			title := path.Base(path.Dir(folder+"/x")) + name
			switch {
			case strings.HasPrefix(folder, "Eve"):
				testkit.Audio(t, filepath.Join(w.dir, folder+strconv.Itoa(i+1), "Reef"+name+ext), model.Tags{"ALBUM": {"Reef"}, "DISCNUMBER": {strconv.Itoa(i + 1)}, "DISCTOTAL": {"2"}})
			case strings.HasPrefix(folder, "Gil"):
				testkit.Audio(t, filepath.Join(w.dir, folder+strconv.Itoa(i+1)+")", "Surf"+name+ext), model.Tags{"ALBUM": {"Surf"}, "DISCNUMBER": {strconv.Itoa(i + 1)}, "DISCTOTAL": {"2"}})
			default:
				testkit.Audio(t, filepath.Join(w.dir, folder, title+ext), model.Tags{"ALBUM": {title}})
			}
		}
	}
	testkit.Audio(t, filepath.Join(w.dir, "Gil/Other/other.mp3"), model.Tags{"ALBUM": {"Other"}})
	for _, name := range []string{"Eve/Reef/info.txt", "Gil/artist.txt"} {
		if err := os.WriteFile(filepath.Join(w.dir, name), []byte("mine"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w.printed(t)
	postLocation(t, w.server, "/wartung/doppelte/alben", nil)
	preview := w.stage(t, albumcare.StagePlanned)
	inOrder(t, preview, "Geht ganz mit", "Eve/Reef", "info.txt")
	inOrder(t, preview, "Bleibt liegen in", "Gil", "artist.txt")

	id := previewID.FindStringSubmatch(preview)
	_, ask := postBody(t, w.server, "/durchgang/doppelte", url.Values{"change": {id[1]}, "paar0": {"gehen"}, "paar1": {"gehen"}})
	inOrder(t, ask, "mit: info.txt")
	inOrder(t, ask, "artist.txt", "bleibt liegen")
}

// Albums without a proposal are listed 50 a page.
func TestTwiceUnsurePages(t *testing.T) {
	w := manyAlbums(t)
	for i := range 51 {
		title := fmt.Sprintf("song%02d", i)
		testkit.Audio(t, filepath.Join(w.dir, "Boot", title, title+".mp3"), model.Tags{"ALBUM": {title}, "RELEASESTATUS": {"bootleg"}})
		testkit.Audio(t, filepath.Join(w.dir, "Copy", title, title+".flac"), model.Tags{"ALBUM": {title}})
	}
	w.printed(t)
	postLocation(t, w.server, "/wartung/doppelte/alben", nil)
	first := w.stage(t, albumcare.StagePlanned)
	_, second := get(t, w.server, "/durchgang?offen=1", "de")
	inOrder(t, first, "Ohne Vorschlag: 51", "Boot/song00")
	if strings.Contains(first, "Boot/song50") || !strings.Contains(first, "offen=1") || !strings.Contains(second, "Boot/song50") {
		t.Error("not paged")
	}
}

// A damaged album that goes with a better title than the one that stays is
// told at its pair.
func TestTwiceBetterPage(t *testing.T) {
	w := doubleAlbums(t)
	w.cut(t, "Bo/Sea", "Tide.flac")
	postLocation(t, w.server, "/wartung/doppelte/alben", nil)
	inOrder(t, w.stage(t, albumcare.StagePlanned), "Das andere ist beschädigt.", "Heile Titel in besserer Fassung gehen mit.")
}

// An album with a title that lacks its last moment is said to at its side, and
// no whole one is proposed to go for it.
func TestTwiceFrayedPage(t *testing.T) {
	w := doubleAlbums(t)
	w.checkedAs(t, "Bo/Sea", "Tide.flac", model.Frayed)
	postLocation(t, w.server, "/wartung/doppelte/alben", nil)
	page := w.stage(t, albumcare.StagePlanned)
	inOrder(t, page, "<small>Bei einem Titel fehlt der letzte Augenblick</small>")
	if strings.Count(page, "fehlt der letzte Augenblick</small>") != 1 {
		t.Error("said of both albums")
	}
}

// cut marks a file as damaged, as the nightly check would.
func (w manyWorld) cut(t *testing.T, folder, name string) {
	t.Helper()
	w.checkedAs(t, folder, name, model.Cut)
}

// checkedAs keeps what the nightly check would have found of a file.
func (w manyWorld) checkedAs(t *testing.T, folder, name string, found model.Damage) {
	t.Helper()
	files, err := w.albums.Unchecked(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if file.Folder == folder && file.Name == name {
			if err := w.albums.SetChecked(file, found); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// An album with the finding "Doppelt" leads from the maintenance and from its
// own page to the comparison, which then shows its pair alone.
func TestTwiceFromFinding(t *testing.T) {
	w := manyAlbums(t)
	for folder, album := range map[string]string{"Bo/Sea": "Sea", "Cy/Sea": "Sea", "Dee/Reef": "Reef", "Eve/Reef": "Reef"} {
		ext, tags := ".flac", model.Tags{"ALBUM": {album}}
		if folder == "Cy/Sea" || folder == "Eve/Reef" {
			ext = ".mp3"
		}
		if album == "Sea" {
			tags["MUSICBRAINZ_ALBUMID"] = []string{groupID(7)}
		}
		for _, name := range []string{"Tide", "Gull"} {
			tags["TITLE"] = []string{album + name}
			testkit.Audio(t, filepath.Join(w.dir, folder, album+name+ext), tags)
		}
	}
	w.printed(t)

	const ask = `action="/wartung/doppelte/alben"`
	_, list := get(t, w.server, "/wartung?art=twin", "de")
	inOrder(t, list, ask, `name="album" value="Cy/Sea"`, "Vergleichen")
	_, album := get(t, w.server, "/album/Cy/Sea", "de")
	inOrder(t, album, ask, `name="album" value="Cy/Sea"`, "Vergleichen")
	if _, other := get(t, w.server, "/album/Dee/Reef", "de"); strings.Contains(other, ask) {
		t.Error("offered for an album without the finding")
	}

	_, at := postLocation(t, w.server, "/wartung/doppelte/alben", url.Values{"album": {"Cy/Sea"}})
	if at != "/durchgang?album=Cy%2FSea" {
		t.Fatal(at)
	}
	w.stage(t, albumcare.StagePlanned)
	_, one := get(t, w.server, at, "de")
	inOrder(t, one, "Nur der Vergleich mit", "Cy/Sea", `href="/durchgang"`, "Geht", "Bleibt", "Cy/Sea entfernen")
	if strings.Contains(one, "Reef") {
		t.Error("the other pair stands there too")
	}
	_, all := get(t, w.server, "/durchgang", "de")
	inOrder(t, all, "Reef")

	_, none := get(t, w.server, "/durchgang?album=Ann%2F%5B2001%5D+Fog", "de")
	inOrder(t, none, "in keinem anderen Album")
	if strings.Contains(none, "Cy/Sea entfernen") {
		t.Error("another album's pair for one without any")
	}
}

// The finding stands at every disc, so the comparison knows an album of which
// none is proposed by each of them.
func TestTwiceFromAnyDisc(t *testing.T) {
	w := manyAlbums(t)
	for _, artist := range []string{"Bo", "Cy"} {
		for disc, titles := range map[string][]string{"1": {"Tide", "Gull"}, "2": {"Foam", "Kelp"}} {
			for _, name := range titles {
				testkit.Audio(t, filepath.Join(w.dir, artist, "Sea", "CD"+disc, name+".flac"), model.Tags{"ALBUM": {"Sea"}, "TITLE": {name},
					"DISCNUMBER": {disc}, "MUSICBRAINZ_ALBUMID": {groupID(7)}, "RELEASESTATUS": {"Bootleg"}})
			}
		}
	}
	w.printed(t)
	postLocation(t, w.server, "/wartung/doppelte/alben", nil)
	w.stage(t, albumcare.StagePlanned)
	_, all := get(t, w.server, "/durchgang", "de")
	inOrder(t, all, `<details class="fold" open><summary>Ohne Vorschlag: 1`)

	for _, folder := range []string{"Bo/Sea/CD1", "Bo/Sea/CD2", "Cy/Sea/CD1", "Cy/Sea/CD2"} {
		_, one := get(t, w.server, "/durchgang?"+url.Values{"album": {folder}}.Encode(), "de")
		inOrder(t, one, "Nur der Vergleich mit", "Ohne Vorschlag: 1", "Bootleg")
	}
}
