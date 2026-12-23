package waiting

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// istoria is what the bookmarklet reads of an album, made up.
const istoria = `{"url":"https://vgmdb.net/album/79?x=1","titles":{"en":"Fog Story","ja":"霧の物語","ja-Latn":"Kiri no Monogatari"},
"info":{"Catalog Number":"SSCX-10037","Barcode":"4 517331 100379","Release Date":"Nov 20, 1999","Media Format":"CD + 2 DVD","Label":"N/A","Publisher":"Sea Records","Classification":"Original Soundtrack, Live"},
"lists":[{"language":"English","discs":[["One"]]},{"language":"Japanese","discs":[["一"],["二"]]}]}`

func TestFromVGMdb(t *testing.T) {
	got, err := fromVGMdb(istoria)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, source := range got {
		names = append(names, source.Name()+": "+source.Draft.Title)
		if source.Address != "https://vgmdb.net/album/79" {
			t.Error(source.Address)
		}
	}
	if want := []string{"VGMdb (English): Fog Story", "VGMdb (Japanese): 霧の物語", "VGMdb (Romaji): Kiri no Monogatari"}; !slices.Equal(names, want) {
		t.Errorf("%q", names)
	}
	d := got[1].Draft
	want := []model.DraftDisc{{Format: "CD", Tracks: []model.DraftTrack{{Number: "1", Title: "一"}}}, {Format: "DVD-Video", Tracks: []model.DraftTrack{{Number: "1", Title: "二"}}}, {Format: "DVD-Video"}}
	if !reflect.DeepEqual(d.Discs, want) || d.CatalogNumber != "SSCX-10037" || d.Date != "1999-11-20" || d.Label != "Sea Records" || !slices.Equal(d.Secondary, []string{model.KindSoundtrack, model.KindLive}) {
		t.Errorf("%+v", d)
	}

	for _, bad := range []string{"", "[]", `{"url":"https://vgmdb.net.example.org/album/79","titles":{"en":"x"}}`, `{"url":"https://vgmdb.net/artist/79","titles":{"en":"x"}}`, `{"url":"https://vgmdb.net/album/79"}`} {
		if _, err := fromVGMdb(bad); !errors.Is(err, ErrDraft) {
			t.Errorf("%s: %v", bad, err)
		}
	}
	for text, want := range map[string]string{"Nov 1999": "1999-11", "1999": "1999", "soon": ""} {
		if got := written(text); got != want {
			t.Errorf("%s: %q", text, got)
		}
	}
}

// releases is a Discogs with one release.
type releases struct{ err error }

func (r releases) Release(_ context.Context, id int64) (model.Draft, string, error) {
	return model.Draft{Title: "Fog\n", Artist: "Ann", Country: "JP", Date: "1999-00-00", Barcode: "4 517331 100379", Kind: "album",
		Discs: []model.DraftDisc{{Tracks: []model.DraftTrack{{Number: "A", Title: strings.Repeat("x", 2000)}}}}}, "https://www.discogs.com/release/12", r.err
}

func draftWorld(t *testing.T) *world {
	t.Helper()
	w := newWorld(t)
	if err := w.drafts.Set("Fog", draft(), time.Now()); err != nil {
		t.Fatal(err)
	}
	return w
}

// sourced is a draft with what Discogs and VGMdb say.
func sourced(t *testing.T) *world {
	t.Helper()
	w := draftWorld(t)
	w.UseDiscogs(releases{})
	if err := w.AskDiscogs(fog, " https://www.discogs.com/release/12 "); err != nil {
		t.Fatal(err)
	}
	for w.settled(t).Asking {
		time.Sleep(time.Millisecond)
	}
	if err := w.AddVGMdb(fog, istoria); err != nil {
		t.Fatal(err)
	}
	return w
}

func TestAskDiscogs(t *testing.T) {
	w := draftWorld(t)
	if err := w.AskDiscogs(fog, "https://www.discogs.com/release/12"); !errors.Is(err, ErrNoDiscogs) {
		t.Error(err)
	}
	w.UseDiscogs(releases{})
	if err := w.AskDiscogs(fog, "https://www.discogs.com/master/12"); !errors.Is(err, ErrAddress) {
		t.Error(err)
	}
}

// What the sources share is one option, and what does not fit the files is
// none.
func TestChoices(t *testing.T) {
	w := sourced(t)
	page := w.settled(t)
	options := map[Field][]Option{}
	for _, choice := range page.Choices {
		options[choice.Field] = choice.Options
	}
	vgmdb := []string{"VGMdb (English)", "VGMdb (Japanese)", "VGMdb (Romaji)"}
	if want := []Option{{Lines: []string{""}}, {Sources: append([]string{"Discogs"}, vgmdb...), Lines: []string{"4517331100379"}}}; !reflect.DeepEqual(options["barcode"], want) {
		t.Errorf("barcode %+v", options["barcode"])
	}
	// The files have one disc with one track: of VGMdb only the list with one
	// fits, which says what the draft does; its three discs do not.
	if len(options["tracks"]) != 2 || !slices.Equal(options["tracks"][0].Sources, vgmdb[:1]) || len(options["tracks"][1].Lines[0]) != maxText || options["formats"] != nil || options["artist"] != nil {
		t.Errorf("tracks %+v, formats %+v, artist %+v", options["tracks"], options["formats"], options["artist"])
	}

}

// The owner takes each field from the source they like.
func TestTake(t *testing.T) {
	w := sourced(t)
	if err := w.Take(fog, map[Field]string{"title": "VGMdb (Japanese)", "date": "Discogs", "tracks": "Discogs", "secondary": "VGMdb (Romaji)", "label": ""}); err != nil {
		t.Fatal(err)
	}
	page := w.settled(t)
	want := draft()
	want.Title, want.Date, want.Secondary = "霧の物語", "1999", []string{model.KindSoundtrack, model.KindLive}
	want.Discs[0].Tracks[0].Title = strings.Repeat("x", maxText)
	if !reflect.DeepEqual(page.Draft, want) {
		t.Errorf("%+v", page.Draft)
	}

	for field, name := range map[Field]string{"title": "Nobody", "formats": "VGMdb (English)"} {
		if err := w.Take(fog, map[Field]string{field: name}); !errors.Is(err, ErrDraft) {
			t.Errorf("%s from %s: %v", field, name, err)
		}
	}
}

// The form names each page once as a source; a forgotten one is out.
func TestSourcesInForm(t *testing.T) {
	w := draftWorld(t)
	if err := w.AddVGMdb(fog, istoria); err != nil {
		t.Fatal(err)
	}
	count := func() (n int) {
		for _, f := range w.settled(t).Seed("") {
			if strings.HasPrefix(f.Name, "urls.") {
				n++
			}
		}
		return n
	}
	if n := count(); n != 1 {
		t.Error(n)
	}
	if err := w.Forget(fog, "VGMdb"); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 0 {
		t.Error(n)
	}
	if folders, err := w.Drafts(); err != nil || !slices.Equal(folders, []string{fog}) {
		t.Error(folders, err)
	}
}

// The order of the further kinds is no difference, and a page of nonsense
// does not fill the memory.
func TestChoicesSame(t *testing.T) {
	mine := model.Draft{Secondary: []string{"Compilation", "DJ-mix"}}
	theirs := model.Draft{Secondary: []string{"DJ-mix", "Compilation"}}
	if got := choices(mine, []model.DraftSource{{Place: placeDiscogs, Draft: theirs}}); len(got) != 0 {
		t.Errorf("%+v", got)
	}
	many := albumPage{Info: map[string]string{rowMedia: strings.Repeat("99 A+", 50)}}
	if got := len(many.facts().Discs); got != maxDiscs {
		t.Errorf("%d discs", got)
	}
}

// Read anew for another album, the draft forgets the sources of the old one.
func TestSourcesOfStale(t *testing.T) {
	w := sourced(t)
	if err := w.matches.Set(model.Found{Folder: fog, Files: 12, Bytes: 9}); err != nil {
		t.Fatal(err)
	}
	testkit.Album(t, w.folders, fog, ".flac", 2)
	if err := w.AskRead(fog); err != nil {
		t.Fatal(err)
	}
	if page := w.settled(t); len(page.Sources) != 0 {
		t.Errorf("%+v", page.Sources)
	}
}
