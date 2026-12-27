package web_test

import (
	"context"
	"crypto/sha256"
	"math/rand/v2"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/library"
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
// picked, the pick is asked about once more, and the run is taken back (Z-06).
func TestTwicePages(t *testing.T) {
	w := doubleAlbums(t)
	_, doubles := get(t, w.server, "/wartung/doppelte", "de")
	inOrder(t, doubles, `action="/wartung/doppelte/alben"`, "Doppelte Alben suchen")

	if _, at := postLocation(t, w.server, "/wartung/doppelte/alben", nil); at != "/durchgang" {
		t.Fatal(at)
	}
	preview := w.stage(t, library.StagePlanned)
	inOrder(t, preview, "1 Album liegt ganz in einem anderen.", "Verlustfrei vor verlustbehaftet.", "Geht", "Bleibt", "Cy/Sea", "Bo/Sea",
		"1 weitere Datei", `name="paar0" value="gehen"`, "Cy/Sea entfernen", `value="tauschen"`, "Beide behalten")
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
	inOrder(t, w.stage(t, library.StageDone), "Entfernt: 1 von 1", "Alle dieses Durchgangs zurücknehmen (1)")
	if _, err := os.Stat(filepath.Join(w.dir, "Cy/Sea")); !os.IsNotExist(err) {
		t.Fatal("still there", err)
	}
	_, history := get(t, w.server, "/verlauf", "de")
	inOrder(t, history, "als doppelt entfernt")

	postLocation(t, w.server, "/durchgang/zurueck", url.Values{"durchgang": {"1"}, "confirm": {"1"}})
	inOrder(t, w.stage(t, library.StageDone), "Zurückgenommen: 1 von 1")
	if _, err := os.Stat(filepath.Join(w.dir, "Cy/Sea/notes.txt")); err != nil {
		t.Fatal(err)
	}
}
