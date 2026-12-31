package web

import (
	"encoding/json"
	"net/url"

	"kontor/internal/model"
	"kontor/internal/services/library"
)

// sounds is what player.js needs to play a page's tracks one after the other.
// Any source of tracks can make one: the page puts JSON in data-queue of its
// "play all" button and the place in it on each row's button.
type sounds struct {
	JSON string
	At   []int // per track its place in the queue, -1: it cannot be played
}

type queued struct {
	Title  string `json:"title"`
	Source string `json:"src"`
	// Seconds is the length; a converted track does not tell its own.
	Seconds   float64 `json:"length"`
	Converted bool    `json:"converted"`
	// Artist and Cover are those of this track where they are not, or not
	// only, the queue's: copies of a title, folders of the inbox.
	Artist string `json:"artist,omitempty"`
	Cover  string `json:"cover,omitempty"`
	// Group names versions of one title: switching among them keeps the
	// place. Version is the one this is.
	Group   string `json:"group,omitempty"`
	Version string `json:"version,omitempty"`
	// Chapters of a file of a book; the bar names the one heard.
	Chapters []chapterAt `json:"chapters,omitempty"`
}

type chapterAt struct {
	At    float64 `json:"at"` // seconds in the file
	Title string  `json:"title"`
}

type playing struct {
	// Key tells the queues of a page and the bar apart; "" for Link.
	Key    string   `json:"key,omitempty"`
	Title  string   `json:"album"`
	Artist string   `json:"artist"`
	Link   string   `json:"link"`
	Cover  string   `json:"cover"`
	Tracks []queued `json:"tracks"`
}

// soundOf is a track of any source; base is the address of its tone without
// file.
func soundOf(path string, query url.Values, track model.TrackRow) queued {
	title := track.Title
	if title == "" {
		title = track.Name
	}
	query.Set(fileParam, track.Name)
	return queued{Title: title, Artist: track.Artist, Source: path + "?" + query.Encode(), Seconds: track.Length.Seconds(), Converted: !library.PlaysAsItIs(track)}
}

// JSON is what data-queue holds; "" without tracks.
func (p playing) json() string {
	if len(p.Tracks) == 0 {
		return ""
	}
	out, err := json.Marshal(p)
	if err != nil {
		panic(err) // only strings and numbers
	}
	return string(out)
}

// soundsOf leaves out the tracks that cannot be read.
func soundsOf(entry model.Entry) sounds {
	folder := entry.Album.Folder
	list := playing{Title: entry.Album.Title, Artist: entry.Album.Artist, Link: albumPath(folder), Cover: coverPath(folder)}
	at := make([]int, len(entry.Tracks))
	for i, track := range entry.Tracks {
		at[i] = -1
		if track.Problem != "" {
			continue
		}
		at[i] = len(list.Tracks)
		list.Tracks = append(list.Tracks, soundOf(musicTonePath, url.Values{folderParam: {folder}}, track))
	}
	return sounds{JSON: list.json(), At: at}
}
