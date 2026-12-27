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
}

type playing struct {
	Title  string   `json:"album"`
	Artist string   `json:"artist"`
	Link   string   `json:"link"`
	Cover  string   `json:"cover"`
	Tracks []queued `json:"tracks"`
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
		title := track.Title
		if title == "" {
			title = track.Name
		}
		query := url.Values{folderParam: {folder}, fileParam: {track.Name}}
		list.Tracks = append(list.Tracks, queued{Title: title, Source: musicTonePath + "?" + query.Encode(),
			Seconds: track.Length.Seconds(), Converted: !library.PlaysAsItIs(track)})
	}
	if len(list.Tracks) == 0 {
		return sounds{At: at}
	}
	out, err := json.Marshal(list)
	if err != nil {
		panic(err) // only strings and numbers
	}
	return sounds{JSON: string(out), At: at}
}
