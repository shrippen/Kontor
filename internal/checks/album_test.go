package checks

import (
	"testing"
	"time"

	"kontor/internal/model"
)

func track(name, codec string, tags model.Tags) model.Track {
	return model.Track{Place: model.Place{Root: model.RootLibrary, Rel: "A/B/" + name}, Length: time.Minute,
		Audio: model.Audio{Codec: codec}, Tags: tags}
}

func TestEntry(t *testing.T) {
	entry := Entry(model.Folder{
		Place: model.Place{Root: model.RootLibrary, Rel: "A/B"},
		Tracks: []model.Track{
			{Place: model.Place{Rel: "A/B/0.mp3"}, Problem: "broken"},
			track("1.flac", "flac", model.Tags{"ALBUM": {"B"}, "ALBUMARTIST": {"A"}, "YEAR": {"2001"}, "ORIGINALDATE": {"1999-02"},
				"TRACKNUMBER": {"1/12"}, "TITLE": {"x"}, "LYRICS": {"[00:12.30] la\n[00:14.00] la"}, "RELEASETYPE": {"album", "live"}}),
			track("2.mp3", "mpeg", model.Tags{"TRACKNUMBER": {"1"}, "TRACKTOTAL": {"10"}, "DISCNUMBER": {"2/2"}, "LYRICS": {"la la"}, "ACOUSTID_FINGERPRINT": {"AQAD"}}),
		},
		Others: []model.File{{Name: "Cover.PNG"}},
	})

	want := model.Album{Folder: "A/B", Artist: "A", Title: "B", Year: 2001, OriginalYear: 1999, Type: "album; live",
		Codec: model.CodecMixed, Cover: model.CoverFile, Length: 2 * time.Minute, Tracks: 3, Expected: 22, Lyrics: 2, Synced: 1, Problems: 1}
	if entry.Album != want {
		t.Errorf("got %+v\nwant %+v", entry.Album, want)
	}
	for _, row := range entry.Tracks {
		if _, kept := row.Tags["ACOUSTID_FINGERPRINT"]; kept {
			t.Errorf("%s: the fingerprint is in the catalogue", row.Name)
		}
		if _, kept := row.Tags["LYRICS"]; !kept && row.Name != "0.mp3" {
			t.Errorf("%s: the lyrics are not in the catalogue", row.Name)
		}
	}
	first, second := entry.Tracks[1], entry.Tracks[2]
	if first.Name != "1.flac" || first.Number != 1 || first.Lyrics != model.LyricsSynced || second.Disc != 2 || second.Lyrics != model.LyricsPlain {
		t.Errorf("tracks %+v %+v", first, second)
	}
}

func TestExpected(t *testing.T) {
	one := func(disc, number, total string) model.Track {
		return track("x", "flac", model.Tags{"DISCNUMBER": {disc}, "TRACKNUMBER": {number}, "TRACKTOTAL": {total}})
	}
	for name, c := range map[string]struct {
		tracks []model.Track
		want   int
	}{
		"two discs":       {[]model.Track{one("1", "1", "12"), one("1", "2", "12"), one("2", "1", "10")}, 22},
		"total in number": {[]model.Track{one("1", "3/9", "")}, 9},
		"one disc silent": {[]model.Track{one("1", "1", "12"), one("2", "1", "")}, 0},
		"nothing":         {nil, 0},
	} {
		if got := expected(c.tracks); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
}

func TestCover(t *testing.T) {
	for want, folder := range map[model.CoverKind]model.Folder{
		model.CoverFile:     {Others: []model.File{{Name: "a.txt"}, {Name: "cover.jpg"}}, Tracks: []model.Track{{Pictures: 1}}},
		model.CoverEmbedded: {Others: []model.File{{Name: "back.jpg"}}, Tracks: []model.Track{{}, {Pictures: 1}}},
		model.CoverNone:     {Others: []model.File{{Name: "cover.txt"}}, Tracks: []model.Track{{}}},
	} {
		if got := cover(folder); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// Lyrics that only say "instrumental" (21,700 tracks in the real library)
// are no lyrics.
func TestLyricsKind(t *testing.T) {
	for text, want := range map[string]model.LyricsKind{
		"":                            model.LyricsNone,
		"la la":                       model.LyricsPlain,
		"[00:01.00]la la":             model.LyricsSynced,
		"[Instrumental]":              model.LyricsInstrumental,
		" INSTRUMENTAL ":              model.LyricsInstrumental,
		"(instrumental)":              model.LyricsInstrumental,
		"[00:00.00][Instrumental]":    model.LyricsInstrumental,
		"♫ [Instrumental] ♫":          model.LyricsInstrumental,
		"Instrumental break, then la": model.LyricsPlain,
	} {
		if got := lyrics(model.Tags{model.TagLyrics: {text}}); got != want {
			t.Errorf("%q: %d, want %d", text, got, want)
		}
	}
}

// Every name Navidrome takes for a cover is one, in any case; the best is the
// one shown (A-15).
func TestCoverNames(t *testing.T) {
	for want, names := range map[string][]string{
		"Folder.JPG": {"back.jpg", "Folder.JPG"},
		"cover.png":  {"front.jpg", "folder.jpg", "cover.png"},
		"Front.webp": {"Front.webp"},
		"":           {"disc1.jpg", "artist.jpg"},
	} {
		var files []model.File
		for _, name := range names {
			files = append(files, model.File{Name: name})
		}
		if got := coverName(files); got != want {
			t.Errorf("%q: %q, want %q", names, got, want)
		}
	}
}
