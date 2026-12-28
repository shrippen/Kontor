package web_test

import (
	"context"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/albumcare"
	"kontor/internal/testkit"
)

// sharp finds every file cut as by an encoder.
type sharp struct{}

func (sharp) Cutoff(context.Context, string, int, time.Duration) (model.Cutoff, error) {
	return model.Cutoff{Hz: 19500, Drop: 80, Rest: -80}, nil
}

// The maintenance names the album with its evidence; it can be hidden and
// brought back (Z-10).
func TestFakePages(t *testing.T) {
	w := doubleAlbums(t)
	w.lib.UseSpectrum(sharp{})
	if _, err := w.lib.MeasureCutoffs(context.Background()); err != nil {
		t.Fatal(err)
	}
	const page = "/wartung?art=fake"
	_, body := get(t, w.server, page, "de")
	inOrder(t, body, "Vermutlich aus MP3 oder AAC", "Bo/Sea", "2 von 2 Titeln enden scharf bei 19,5 kHz", "Ausblenden")
	if strings.Contains(body, "Cy/Sea") || strings.Contains(body, "ausgeblendet") {
		t.Error("an MP3 is named, or something is hidden")
	}
	if _, body = get(t, w.server, page, "en"); !strings.Contains(body, "2 of 2 titles end sharply at 19.5 kHz") {
		t.Error("no English")
	}

	if status, _ := postLocation(t, w.server, "/wartung/umgewandelt/ausblenden", url.Values{"folder": {"Bo/Sea"}}); status != http.StatusSeeOther {
		t.Fatal(status)
	}
	// All of them hidden: the way back stays, and names what was hidden.
	const told = "Ein Album bei „Vermutlich aus MP3 oder AAC“ ausgeblendet"
	_, body = get(t, w.server, page, "de")
	if strings.Contains(body, "enden scharf") || !strings.Contains(body, told) {
		t.Error("still listed, or not told as hidden")
	}

	if status, _ := postLocation(t, w.server, "/wartung/umgewandelt/einblenden", nil); status != http.StatusSeeOther {
		t.Fatal(status)
	}
	if _, body = get(t, w.server, page, "de"); !strings.Contains(body, "enden scharf") {
		t.Error("not back")
	}
}

// The hidden ones are told at their own finding only.
func TestFakePagesOther(t *testing.T) {
	w := doubleAlbums(t)
	w.lib.UseSpectrum(sharp{})
	for _, folder := range []string{"Ann/Deck", "Bo/Sea"} {
		testkit.Audio(t, filepath.Join(w.dir, folder, "extra.flac"), model.Tags{"ALBUM": {folder}})
	}
	if _, err := w.lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := w.lib.MeasureCutoffs(context.Background()); err != nil {
		t.Fatal(err)
	}
	if status, _ := postLocation(t, w.server, "/wartung/umgewandelt/ausblenden", url.Values{"folder": {"Bo/Sea"}}); status != http.StatusSeeOther {
		t.Fatal(status)
	}
	if _, body := get(t, w.server, "/wartung?art=fake", "de"); !strings.Contains(body, "ausgeblendet") {
		t.Error("not told at its finding")
	}
	if _, body := get(t, w.server, "/wartung?art=noid", "de"); strings.Contains(body, "ausgeblendet") {
		t.Error("told at another finding")
	}
}

// The comparison of two double albums says which one is suspected, and
// proposes nothing against the lossy one (Z-10).
func TestFakeTwicePage(t *testing.T) {
	w := doubleAlbums(t)
	w.lib.UseSpectrum(sharp{})
	if _, err := w.lib.MeasureCutoffs(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, at := postLocation(t, w.server, "/wartung/doppelte/alben", nil); at != "/durchgang" {
		t.Fatal(at)
	}
	preview := w.stage(t, albumcare.StagePlanned)
	inOrder(t, preview, "Keines ist klar besser", "<small>Vermutlich aus MP3 oder AAC</small>")
	if strings.Count(preview, "Vermutlich aus MP3 oder AAC") != 1 || strings.Contains(preview, "Vorschlag") {
		t.Error("the other album is suspected too, or one is proposed")
	}
}
