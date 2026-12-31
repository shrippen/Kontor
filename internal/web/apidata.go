package web

import (
	"encoding/json"
	"net/http"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/history"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
)

// What the API answers. Its names are a promise: not those of the model, which
// may change. openapi.yaml lists them; a test holds both together.

type apiAlbum struct {
	Folder  string    `json:"folder"`
	Artist  string    `json:"artist"`
	Title   string    `json:"title"`
	Year    int       `json:"year"`
	Tracks  int       `json:"tracks"`
	Codec   string    `json:"codec"`
	Seconds int       `json:"seconds"`
	Release string    `json:"release_id"`
	Added   time.Time `json:"added,omitzero"`
}

type apiTrack struct {
	File    string     `json:"file"`
	Disc    int        `json:"disc"`
	Track   int        `json:"track"`
	Title   string     `json:"title"`
	Artist  string     `json:"artist"`
	Seconds int        `json:"seconds"`
	Codec   string     `json:"codec"`
	Bitrate int        `json:"bitrate"`
	Tags    model.Tags `json:"tags"`
	Problem string     `json:"problem"`
}

type apiAlbumFull struct {
	Folder   string     `json:"folder"`
	Artist   string     `json:"artist"`
	Title    string     `json:"title"`
	Year     int        `json:"year"`
	Original int        `json:"original_year"`
	Type     string     `json:"type"`
	Label    string     `json:"label"`
	Country  string     `json:"country"`
	Genre    string     `json:"genre"`
	Release  string     `json:"release_id"`
	Codec    string     `json:"codec"`
	Seconds  int        `json:"seconds"`
	Expected int        `json:"expected_tracks"`
	Tracks   []apiTrack `json:"tracks"`
}

type apiRelease struct {
	ID     string `json:"release_id"`
	Artist string `json:"artist"`
	Title  string `json:"title"`
	Year   int    `json:"year"`
	Tracks int    `json:"tracks"`
}

type apiFolder struct {
	Folder    string       `json:"folder"`
	Match     int          `json:"match_percent"`
	Sure      bool         `json:"sure"`
	Import    string       `json:"import"`
	Preview   int64        `json:"preview"`
	Queued    bool         `json:"queued"`
	Computing bool         `json:"computing"`
	Searching bool         `json:"searching"`
	Problem   string       `json:"problem"`
	Warnings  []string     `json:"warnings"`
	Searched  time.Time    `json:"searched,omitzero"`
	Next      time.Time    `json:"next_search,omitzero"`
	Retry     time.Time    `json:"next_preview,omitzero"`
	Releases  []apiRelease `json:"releases"`
}

type apiRun struct {
	Total  int `json:"total"`
	Done   int `json:"done"`
	Undone int `json:"undone"`
	Failed int `json:"failed"`
}

type apiChange struct {
	ID      int64     `json:"id"`
	Library string    `json:"library"`
	Kind    string    `json:"kind"`
	Title   string    `json:"title"`
	Folder  string    `json:"folder"`
	State   string    `json:"state"`
	Note    string    `json:"note"`
	Undoes  int64     `json:"undoes"`
	Created time.Time `json:"created"`
	Ended   time.Time `json:"ended,omitzero"`
	Run     *apiRun   `json:"run,omitempty"`
}

type apiJob struct {
	Kind    string `json:"kind"`
	Key     string `json:"key"`
	Running bool   `json:"running"`
}

type apiScan struct {
	Library string `json:"library"`
	Read    int    `json:"read"`
	Total   int    `json:"total"`
}

type apiDownload struct {
	ID      int64 `json:"id"`
	Running bool  `json:"running"`
	Done    int   `json:"done"`
	Total   int   `json:"total"`
}

type apiJobs struct {
	Jobs      []apiJob      `json:"jobs"`
	Scans     []apiScan     `json:"scans"`
	Downloads []apiDownload `json:"downloads"`
	Chores    []string      `json:"chores"`
}

type apiNewsItem struct {
	Group     string   `json:"release_group_id"`
	Title     string   `json:"title"`
	Type      string   `json:"type"`
	Secondary []string `json:"secondary_types"`
	Date      string   `json:"date"`
	Artists   []string `json:"artists"`
	State     string   `json:"state"`
	Download  string   `json:"download"`
}

// The states of a piece of news.
const (
	newsOut       = "new"
	newsAnnounced = "announced"
)

// seconds cuts a length to whole seconds.
func seconds(length time.Duration) int { return int(length / time.Second) }

func (s *server) apiAlbums(w http.ResponseWriter, r *http.Request) {
	cards, err := s.Library.Cards()
	if err != nil {
		apiFail(w, err)
		return
	}
	var out []apiAlbum
	for _, c := range library.Find(cards, library.Query{Text: r.URL.Query().Get("q")}) {
		out = append(out, apiAlbum{Folder: c.Folder, Artist: c.Artist, Title: c.Title, Year: c.Year, Tracks: c.Tracks,
			Codec: c.Codec, Seconds: seconds(c.Length), Release: c.ReleaseID, Added: c.Added})
	}
	apiPage(w, r, out)
}

func (s *server) apiAlbum(w http.ResponseWriter, r *http.Request) {
	entry, err := s.Library.Album(folderOf(r))
	if err != nil {
		apiFail(w, err)
		return
	}
	a := entry.Album
	out := apiAlbumFull{Folder: a.Folder, Artist: a.Artist, Title: a.Title, Year: a.Year, Original: a.OriginalYear, Type: a.Type,
		Label: a.Label, Country: a.Country, Genre: a.Genre, Release: a.ReleaseID, Codec: a.Codec, Seconds: seconds(a.Length),
		Expected: a.Expected, Tracks: []apiTrack{}}
	for _, t := range entry.Tracks {
		tags := t.Tags
		if tags == nil {
			tags = model.Tags{}
		}
		out.Tracks = append(out.Tracks, apiTrack{File: t.Name, Disc: t.Disc, Track: t.Number, Title: t.Title, Artist: t.Artist,
			Seconds: seconds(t.Length), Codec: t.Audio.Codec, Bitrate: t.Audio.Bitrate, Tags: tags, Problem: t.Problem})
	}
	apiAnswer(w, http.StatusOK, out)
}

// apiInbox lists the folders of the music in the inbox and how they stand.
func (s *server) apiInbox(w http.ResponseWriter, r *http.Request) {
	results, err := s.Inbox.Results()
	if err != nil {
		apiFail(w, err)
		return
	}
	out := make([]apiFolder, len(results))
	for i, found := range results {
		out[i] = inboxOf(found)
	}
	apiPage(w, r, out)
}

func inboxOf(r inbox.Result) apiFolder {
	out := apiFolder{Folder: r.Folder, Match: r.Percent, Sure: r.Sure, Import: string(r.Import), Preview: r.PlanID, Queued: r.Queued,
		Computing: r.Computing, Searching: r.Searching, Problem: r.Problem.String(), Warnings: warningsOf(r), Searched: r.Searched, Next: r.Next, Releases: []apiRelease{}}
	if r.Retry != nil {
		out.Retry = r.Retry.At
	}
	for _, c := range r.Candidates {
		out.Releases = append(out.Releases, apiRelease{ID: c.ReleaseID, Artist: c.Artist, Title: c.Title, Year: c.Year, Tracks: c.Tracks})
	}
	return out
}

// apiSearch is the button "search now" of the inbox:
// {"folders": ["auto/Fog"]}, as apiInbox names them.
func (s *server) apiSearch(w http.ResponseWriter, r *http.Request) {
	var asked struct {
		Folders []string `json:"folders"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, manyLimit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&asked); err != nil || len(asked.Folders) == 0 {
		apiError(w, http.StatusBadRequest, `need a body such as {"folders": ["auto/Fog"]}`)
		return
	}
	taken, skipped, err := s.Inbox.AskSearches(asked.Folders)
	if err != nil {
		apiFail(w, err)
		return
	}
	apiAnswer(w, http.StatusAccepted, struct {
		Taken   int `json:"taken"`
		Skipped int `json:"skipped"`
	}{taken, skipped})
}

// apiHistory pages as the history does: a run is one line, and its pages
// have the size of the service's.
func (s *server) apiHistory(w http.ResponseWriter, r *http.Request) {
	page, _, ok := paging(w, r)
	if !ok {
		return
	}
	lines, more, err := s.History.Page(page)
	if err != nil {
		apiFail(w, err)
		return
	}
	out := make([]apiChange, len(lines))
	for i, line := range lines {
		out[i] = changeOf(line)
	}
	apiAnswer(w, http.StatusOK, apiList{Items: out, Page: page, More: more})
}

func changeOf(line history.Line) apiChange {
	c := line.Change
	out := apiChange{ID: c.ID, Library: c.Library, Kind: string(c.Kind), Title: c.Title, Folder: c.Folder, State: string(c.Told()),
		Note: c.Note, Undoes: c.Undoes, Created: c.Created, Ended: c.Ended}
	if run := line.Run; run != nil {
		out.Run = &apiRun{Total: run.Total, Done: run.Done, Undone: run.Undone, Failed: run.Failed}
	}
	return out
}

// apiJobs tells what runs or waits, as the page of the activity does.
func (s *server) apiJobs(w http.ResponseWriter, _ *http.Request) {
	now := s.doing()
	if now.err != nil {
		apiFail(w, now.err)
		return
	}

	out := apiJobs{Jobs: []apiJob{}, Scans: []apiScan{}, Downloads: []apiDownload{}, Chores: []string{}}
	for _, one := range now.running {
		s.addWork(&out, one, true)
	}
	for _, list := range now.waiting {
		for _, one := range list {
			s.addWork(&out, one, false)
		}
	}
	apiAnswer(w, http.StatusOK, out)
}

// addWork puts one piece of work into its list of the answer.
func (s *server) addWork(out *apiJobs, one work, running bool) {
	switch one.kind {
	case kindScan:
		read, total := s.scanProgress(one.key)
		out.Scans = append(out.Scans, apiScan{Library: one.key, Read: read, Total: total})
	case kindDownload:
		d := one.download
		out.Downloads = append(out.Downloads, apiDownload{ID: d.ID, Running: running, Done: d.Done, Total: d.Total})
	case kindChore:
		out.Chores = append(out.Chores, one.key)
	default:
		out.Jobs = append(out.Jobs, apiJob{Kind: string(one.kind), Key: one.key, Running: running})
	}
}

func (s *server) apiNews(w http.ResponseWriter, r *http.Request) {
	found, err := s.Artists.Overview()
	if err != nil {
		apiFail(w, err)
		return
	}
	var out []apiNewsItem
	add := func(state string, list []model.News) {
		for _, n := range list {
			out = append(out, apiNewsItem{Group: n.Group.ID, Title: n.Group.Title, Type: n.Group.Type, Secondary: append([]string{}, n.Group.Secondary...),
				Date: n.Group.FirstDate, Artists: append([]string{}, n.Artists...), State: state, Download: string(n.Got)})
		}
	}
	add(newsOut, found.Fresh)
	add(newsAnnounced, found.Announced)
	apiPage(w, r, out)
}

// apiScan has the libraries read again, as the server does by itself every
// scan_every.
func (s *server) apiScan(w http.ResponseWriter, _ *http.Request) {
	s.Runs.Rescan()
	apiAnswer(w, http.StatusAccepted, struct {
		Started bool `json:"started"`
	}{true})
}
