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
	"kontor/internal/testkit"
)

type printed struct{}

func (printed) Print(_ context.Context, file string) (string, time.Duration, error) {
	return filepath.ToSlash(file), time.Minute, nil
}

// tide hears another song in each file Tide of Bo.
type tide struct{}

func (tide) Identify(_ context.Context, print string, _ time.Duration) ([]model.SoundHit, error) {
	if !strings.HasSuffix(print, "Bo/Sea/Tide.flac") {
		return nil, nil
	}
	rec := model.SoundRecording{ID: "0b6a0000-0000-0000-0000-000000000001", Title: "Open Water", Artists: []string{"Di"}, Length: time.Minute}
	return []model.SoundHit{{Score: 0.99, Recordings: []model.SoundRecording{rec}}}, nil
}

// concert hears every file of Bo as a live recording of its own name.
type concert struct{}

func (concert) Identify(_ context.Context, print string, _ time.Duration) ([]model.SoundHit, error) {
	if !strings.HasSuffix(print, "Bo/Sea/Tide.flac") {
		return nil, nil
	}
	rec := model.SoundRecording{ID: "0b6a0000-0000-0000-0000-000000000002", Title: "Tide", Groups: [][]string{{model.KindLive}}}
	return []model.SoundHit{{Score: 0.99, Recordings: []model.SoundRecording{rec}}}, nil
}

// A live recording of the tagged title is named as such, in both languages.
func TestSoundPagesLive(t *testing.T) {
	w := doubleAlbums(t)
	testkit.Audio(t, filepath.Join(w.dir, "Bo/Sea/Tide.flac"), model.Tags{"ALBUM": {"Sea"}, "ALBUMARTIST": {"Bo"}, "TITLE": {"Tide"},
		model.TagRecordingID: {"0b6a0000-0000-0000-0000-000000000003"}})
	if _, err := w.lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.lib.UseSound(printed{}, concert{})
	if _, err := w.lib.CheckTags(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	for lang, want := range map[string]string{"de": "klingt nach einer Live-Aufnahme", "en": "sounds like a live recording"} {
		_, body := get(t, w.server, "/wartung?art=sound", lang)
		inOrder(t, body, "Bo/Sea", "Tide", want)
	}
}

// The maintenance names what the tags say and what is heard, leads to the
// comparison, and the album can be hidden and brought back (#290). Switched
// off, there is no finding.
func TestSoundPages(t *testing.T) {
	w := doubleAlbums(t)
	const page = "/wartung?art=sound"
	if _, body := get(t, w.server, "/wartung", "de"); strings.Contains(body, "art=sound") {
		t.Error("listed while off")
	}

	w.lib.UseSound(printed{}, tide{})
	if _, err := w.lib.CheckTags(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	_, body := get(t, w.server, page, "de")
	inOrder(t, body, "Klingt nach einer anderen Aufnahme", "In den Tags", "Gehört", "Bo/Sea", "Tide", "Di – Open Water", `href="/abgleich/Bo/Sea"`, "Ausblenden")
	_, body = get(t, w.server, page, "en")
	inOrder(t, body, "Sounds like another recording", "In the tags", "Heard", "Di – Open Water")

	if status, _ := postLocation(t, w.server, "/wartung/klang/ausblenden", url.Values{"folder": {"Bo/Sea"}}); status != http.StatusSeeOther {
		t.Fatal(status)
	}
	_, body = get(t, w.server, page, "de")
	if strings.Contains(body, "Open Water") || !strings.Contains(body, "Ein Album bei „Klingt nach einer anderen Aufnahme“ ausgeblendet") {
		t.Error("still listed, or not told as hidden")
	}
	if status, _ := postLocation(t, w.server, "/wartung/klang/einblenden", nil); status != http.StatusSeeOther {
		t.Fatal(status)
	}
	if _, body = get(t, w.server, page, "de"); !strings.Contains(body, "Open Water") {
		t.Error("not back")
	}
}
