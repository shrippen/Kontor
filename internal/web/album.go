package web

import (
	"cmp"
	"fmt"
	"maps"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/history"
)

// tabs of the album page, in order.
var tabs = []string{"titel", "texte", "tags", "dateien", historyTab}

// lyricsTab shows the words of a track.
const lyricsTab = "texte"

// unreadForm names a file of lyrics Kontor shows nothing of, else "".
func unreadForm(file string) string {
	switch strings.ToLower(path.Ext(file)) {
	case model.ExtSRT, model.ExtTTML, ".yaml", ".yml":
		return file
	}
	return ""
}

// historyTab lists the changes of the album.
const historyTab = "verlauf"

type tagRow struct {
	Name, Value string
	Values      int // how many Value are, told when some track has several; else 0
}

// trackTags are the tags that a track does not share with all others.
type trackTags struct {
	Name   string
	Broken bool // it cannot be read
	Tags   []tagRow
}

// line is a line of lyrics; Time and At are "" for text without times. At is
// the time in seconds, as data-cue holds it.
type line struct{ Time, Text, At string }

// timed splits "[01:23.45]Words" into its time and its words.
var timed = regexp.MustCompile(`^\[(\d+):(\d{2})(?:[.:](\d+))?\]\s*(.*)$`)

// wordTimes are the times of words in an .elrc, which a page does not show.
var wordTimes = regexp.MustCompile(`<\d+:\d{2}(?:[.:]\d+)?>`)

// art is what the cover template needs.
type art struct{ Folder, Color string }

// shownCover is the ground under a cover while it loads.
const shownCover = "var(--bg1)"

type albumData struct {
	Entry  model.Entry
	Better bool // a better copy can be looked for
	Loud   bool // its loudness can be recomputed
	Twice  bool // it has the finding and the comparison can be made
	Tab    string
	Tabs   []string
	Track  int    // the track whose lyrics show, from 0
	Heads  []disc // per track the disc that begins with it
	Artist string // MusicBrainz ID of the album artist, or ""
	Lyrics []line
	Unread string // the file of lyrics whose kind Kontor does not read
	Art    art
	Mixed  bool        // a track is by another artist than the album
	Tags   []tagRow    // what all its tracks share
	Own    []trackTags // what is left of each track
	Path   []string    // the folders down to the album
	Files  []string    // its files, tracks first

	History  []historyDay // its changes, on historyTab
	ReadOnly bool         // none of them can be taken back now
	Move     bool         // the album can be moved now

	Queue sounds // what player.js plays of the album

	Origin  history.Origin // how it came in
	Sources []sourceRow    // its fields by source
}

// Awaits says whether a change of the album waits or runs.
func (d albumData) Awaits() bool { return historyData{Days: d.History}.Awaits() }

func (s *server) album(w http.ResponseWriter, r *http.Request) {
	entry, err := s.Library.Album(folderOf(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}

	params := r.URL.Query()
	data := albumData{Entry: entry, Tab: params.Get("reiter"), Tabs: tabs, Path: strings.Split(entry.Album.Folder, "/")}
	if !slices.Contains(tabs, data.Tab) {
		data.Tab = tabs[0]
	}
	data.Better = s.Fetch.CanImprove(entry)
	data.Loud = s.AlbumCare.CanLoud()
	data.Move = s.AlbumCare.CanRun()
	track, _ := strconv.Atoi(params.Get("titel"))
	if track < 0 || track >= len(entry.Tracks) {
		track = 0
	}
	data.Track, data.Artist = track, albumArtist(entry)
	data.Queue = soundsOf(entry)
	data.Heads = discHeads(entry.Tracks)

	if len(entry.Tracks) > 0 && data.Tab == lyricsTab {
		draft, err := s.Lyrics.Draft(entry.Album.Folder, entry.Tracks[track].Name)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		data.Unread = unreadForm(draft.From)
		if data.Unread == "" {
			data.Lyrics = lines(draft.Text)
		}
	}
	data.Mixed = mixed(entry)
	data.Tags, data.Own = tagsOf(entry.Tracks)
	data.Art = art{Folder: entry.Album.Folder}
	if thumb, err := s.Library.Thumb(entry.Album.Folder); err == nil && len(thumb) > 0 {
		data.Art.Color = shownCover
	}
	for _, t := range entry.Tracks {
		data.Files = append(data.Files, t.Name)
	}
	for _, f := range entry.Others {
		data.Files = append(data.Files, f.Name)
	}
	if err = s.pastOf(&data); err != nil {
		s.fail(w, r, err)
		return
	}
	if data.Twice, err = s.twiceHere(entry.Album.Folder); err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "album", entry.Album.Title, data)
}

// twiceHere says whether the album is offered to be compared with its double.
func (s *server) twiceHere(folder string) (bool, error) {
	if !s.AlbumCare.CanBack() {
		return false, nil
	}
	hints, err := s.Library.Hints()
	return slices.ContainsFunc(hints, func(h model.Hint) bool { return h.Kind == model.HintTwin && h.Card.Folder == folder }), err
}

// pastOf reads what the history tells of the album.
func (s *server) pastOf(data *albumData) (err error) {
	folder := data.Entry.Album.Folder
	if data.Origin, err = s.History.OriginOf(folder); err != nil {
		return err
	}
	data.Sources = bySource(data.Origin.Report)
	if data.Tab != historyTab {
		return nil
	}
	data.ReadOnly = !s.History.Writes()
	data.History, err = s.daysOf(folder)
	return err
}

// mixed says whether a track is by another than the album or, without an
// album artist, than another track.
func mixed(entry model.Entry) bool {
	by := entry.Album.Artist
	return slices.ContainsFunc(entry.Tracks, func(t model.TrackRow) bool {
		by = cmp.Or(by, t.Artist)
		return t.Artist != "" && t.Artist != by
	})
}

// tagsOf splits the tags of an album, all but the lyrics, into those all its
// tracks have alike and the rest of each track.
func tagsOf(tracks []model.TrackRow) (shared []tagRow, own []trackTags) {
	times, read := map[tagRow]int{}, 0
	rows := make([][]tagRow, len(tracks))
	several, discs := severalIn(tracks), false
	for i, track := range tracks {
		discs = discs || track.Disc > 1
		if track.Problem != "" {
			continue
		}
		read++
		for _, name := range slices.Sorted(maps.Keys(track.Tags)) {
			if name == model.TagLyrics {
				continue
			}
			// Two values and one that reads the same differ, as in the preview.
			row := tagRow{Name: name, Value: strings.Join(track.Tags[name], "; ")}
			if several[name] {
				row.Values = len(track.Tags[name])
			}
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
			own = append(own, trackTags{Name: trackName(track, discs), Tags: left})
		}
	}
	return shared, own
}

// severalIn names the tags that have more than one value in some track.
func severalIn(tracks []model.TrackRow) map[string]bool {
	out := map[string]bool{}
	for _, track := range tracks {
		for name, values := range track.Tags {
			out[name] = out[name] || len(values) > 1
		}
	}
	return out
}

// disc is the head above the tracks of a disc.
type disc struct {
	Number int
	Name   string // "" if it has none
}

// discHeads gives each track the disc that begins with it, the others and the
// tracks of an album of one disc none (Number 0). A file without tags, as it
// cannot be read, is of no known disc.
func discHeads(tracks []model.TrackRow) []disc {
	out := make([]disc, len(tracks))
	if !slices.ContainsFunc(tracks, func(t model.TrackRow) bool { return t.Disc > 1 }) {
		return out
	}

	head := &disc{}
	for i, t := range tracks {
		if t.Problem != "" && t.Disc == 0 {
			continue
		}
		if number := max(t.Disc, 1); number != head.Number {
			head = &out[i]
			head.Number = number
		}
		head.Name = cmp.Or(head.Name, strings.Join(t.Tags[model.TagDiscSubtitle], " · "))
	}
	return out
}

// trackName tells a track of an album apart: "3 · Rain", with several discs
// "2.3 · Rain", without a title its file.
func trackName(track model.TrackRow, discs bool) string {
	if track.Title == "" {
		return track.Name
	}
	number := strconv.Itoa(track.Number)
	if discs {
		number = fmt.Sprintf("%d.%s", max(track.Disc, 1), number)
	}
	return number + " · " + track.Title
}

// lines splits lyrics into lines, each with its time if it has one.
func lines(text string) []line {
	var out []line
	for _, raw := range strings.Split(strings.TrimSpace(text), "\n") {
		raw = strings.TrimSpace(wordTimes.ReplaceAllString(raw, ""))
		if raw == "" {
			continue
		}
		if m := timed.FindStringSubmatch(raw); m != nil {
			out = append(out, line{Time: m[1] + ":" + m[2], Text: m[4], At: cueAt(lineTime(m[1], m[2], m[3]))})
			continue
		}
		out = append(out, line{Text: raw})
	}
	return out
}

// lineTime reads the time of a line: minutes, seconds and their fraction.
func lineTime(minutes, seconds, fraction string) time.Duration {
	m, _ := strconv.Atoi(minutes) // digits by the pattern
	s, _ := strconv.ParseFloat(seconds+"."+fraction, 64)
	return time.Duration(m)*time.Minute + time.Duration(s*float64(time.Second))
}

// Words is what the lyrics of the track shown are heard by.
func (d albumData) Words() sungLines {
	at := -1
	if d.Track < len(d.Queue.At) {
		at = d.Queue.At[d.Track]
	}
	return sungLines{Lines: d.Lyrics, At: at}
}

// sungLines are lines of lyrics, and the place of their track in the queue of the
// page; -1: it cannot be played.
type sungLines struct {
	Lines []line
	At    int
}
