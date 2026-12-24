package web

import (
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"kontor/internal/model"
	"kontor/internal/services/history"
)

// tabs of the album page, in order.
var tabs = []string{"titel", "texte", "tags", "dateien", historyTab}

// historyTab lists the changes of the album.
const historyTab = "verlauf"

type tagRow struct{ Name, Value string }

// trackTags are the tags that a track does not share with all others.
type trackTags struct {
	Name   string
	Broken bool // it cannot be read
	Tags   []tagRow
}

// line is a line of lyrics; Time is "" for text without times.
type line struct{ Time, Text string }

// timed splits "[01:23.45]Words" into its time and its words.
var timed = regexp.MustCompile(`^\[(\d+:\d{2})(?:[.:]\d+)?\]\s*(.*)$`)

// art is what the cover template needs.
type art struct{ Folder, Color string }

// shownCover is the ground under a cover while it loads.
const shownCover = "var(--bg1)"

type albumData struct {
	Entry  model.Entry
	Better bool // a better copy can be looked for
	Tab    string
	Tabs   []string
	Track  int    // the track whose lyrics show, from 0
	Artist string // MusicBrainz ID of the album artist, or ""
	Lyrics []line
	Art    art
	Mixed  bool        // a track is by another artist than the album
	Tags   []tagRow    // what all its tracks share
	Own    []trackTags // what is left of each track
	Path   []string    // the folders down to the album
	Files  []string    // its files, tracks first

	History []history.Entry // its changes, on historyTab
}

func (s *server) album(w http.ResponseWriter, r *http.Request) {
	entry, err := s.library.Album(r.PathValue("folder"))
	if err != nil {
		s.fail(w, err)
		return
	}

	params := r.URL.Query()
	data := albumData{Entry: entry, Tab: params.Get("reiter"), Tabs: tabs, Path: strings.Split(entry.Album.Folder, "/")}
	if !slices.Contains(tabs, data.Tab) {
		data.Tab = tabs[0]
	}
	data.Better = s.fetch.CanImprove(entry)
	track, _ := strconv.Atoi(params.Get("titel"))
	if track < 0 || track >= len(entry.Tracks) {
		track = 0
	}
	data.Track, data.Artist = track, albumArtist(entry)

	if len(entry.Tracks) > 0 {
		data.Lyrics = lines(strings.Join(entry.Tracks[track].Tags[model.TagLyrics], "\n"))
	}
	data.Mixed = slices.ContainsFunc(entry.Tracks, func(t model.TrackRow) bool { return t.Artist != "" && t.Artist != entry.Album.Artist })
	data.Tags, data.Own = tagsOf(entry.Tracks)
	data.Art = art{Folder: entry.Album.Folder}
	if thumb, err := s.library.Thumb(entry.Album.Folder); err == nil && len(thumb) > 0 {
		data.Art.Color = shownCover
	}
	for _, t := range entry.Tracks {
		data.Files = append(data.Files, t.Name)
	}
	for _, f := range entry.Others {
		data.Files = append(data.Files, f.Name)
	}
	if data.Tab == historyTab {
		if data.History, err = s.history.Of(entry.Album.Folder); err != nil {
			s.fail(w, err)
			return
		}
	}
	s.render(w, r, "album", entry.Album.Title, data)
}

// tagsOf splits the tags of an album, all but the lyrics, into those all its
// tracks have alike and the rest of each track.
func tagsOf(tracks []model.TrackRow) (shared []tagRow, own []trackTags) {
	times, read := map[tagRow]int{}, 0
	rows := make([][]tagRow, len(tracks))
	for i, track := range tracks {
		if track.Problem != "" {
			continue
		}
		read++
		for _, name := range slices.Sorted(maps.Keys(track.Tags)) {
			if name == model.TagLyrics {
				continue
			}
			row := tagRow{Name: name, Value: strings.Join(track.Tags[name], "; ")}
			rows[i] = append(rows[i], row)
			times[row]++
		}
	}

	alike := func(row tagRow) bool { return times[row] == read }
	for i, track := range tracks {
		if track.Problem != "" {
			own = append(own, trackTags{Name: track.Name, Broken: true})
			continue
		}
		if shared == nil {
			shared = slices.DeleteFunc(slices.Clone(rows[i]), func(row tagRow) bool { return !alike(row) })
		}
		if left := slices.DeleteFunc(rows[i], alike); len(left) > 0 {
			own = append(own, trackTags{Name: fmt.Sprintf("%d · %s", track.Number, track.Title), Tags: left})
		}
	}
	return shared, own
}

// lines splits lyrics into lines, each with its time if it has one.
func lines(text string) []line {
	var out []line
	for _, raw := range strings.Split(strings.TrimSpace(text), "\n") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if m := timed.FindStringSubmatch(raw); m != nil {
			out = append(out, line{Time: m[1], Text: m[2]})
			continue
		}
		out = append(out, line{Text: raw})
	}
	return out
}
