package web_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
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
	_, body = get(t, w.server, page, "de")
	if strings.Contains(body, "enden scharf") || !strings.Contains(body, "Ein Album ausgeblendet") {
		t.Error("still listed, or not told as hidden")
	}

	if status, _ := postLocation(t, w.server, "/wartung/umgewandelt/einblenden", nil); status != http.StatusSeeOther {
		t.Fatal(status)
	}
	if _, body = get(t, w.server, page, "de"); !strings.Contains(body, "enden scharf") {
		t.Error("not back")
	}
}
