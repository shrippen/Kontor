package web

// What Kontor is doing (A-06): a sign in the header of every page and a page
// behind it. It only reads what the queues and runs hold in memory, and the
// downloads of the database.
//
//	queues ──┐
//	chores ──┤
//	scans ───┼─► work ─► load   (sign: how many run and wait; /stand)
//	downloads┘        └► /laeuft (each with its name and progress)

import (
	"log/slog"
	"net/http"
	"path"
	"strconv"
	"strings"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/jobs"
)

const (
	activityPath = "/laeuft"
	// waitingShown is how many jobs of one queue the page names.
	waitingShown = 5
)

// load is how much Kontor does, and the words of the sign for it.
type load struct {
	Running int    `json:"running"`
	Waiting int    `json:"waiting"`
	Label   string `json:"label"`
}

// Busy says whether anything runs or waits.
func (l load) Busy() bool { return l.Running+l.Waiting > 0 }

// Sum is the number on the sign.
func (l load) Sum() int { return l.Running + l.Waiting }

// work is one thing that runs or waits.
type work struct {
	kind     jobs.Kind
	key      string
	download model.Download // of kindDownload
}

// The work that is no job: it has a kind all the same, for its words. Untyped:
// the report of the diagnosis counts the constants typed as kinds of jobs.
const (
	kindScan     = "scan"
	kindDownload = "download"
	kindChore    = "chore"
)

// doings is all there is to do: what runs, and what waits by queue. The page
// and the API both tell it.
type doings struct {
	running []work
	waiting [][]work
	err     error // the downloads are missing: the page shows the rest
}

// doing collects the work of the queues, scans and downloads.
func (s *server) doing() doings {
	var out doings
	for _, queue := range s.runs.Queues {
		// What an unserved queue holds is not going to run.
		if !queue.Serving() {
			continue
		}
		var waiting []work
		for _, job := range queue.List() {
			one := work{kind: job.Kind, key: job.Key}
			if job.Running {
				out.running = append(out.running, one)
				continue
			}
			waiting = append(waiting, one)
		}
		if len(waiting) > 0 {
			out.waiting = append(out.waiting, waiting)
		}
	}

	if s.library.Progress().Running {
		out.running = append(out.running, work{kind: kindScan})
	}
	for _, name := range s.books.Names() {
		if now, err := s.books.Progress(name); err == nil && now.Running {
			out.running = append(out.running, work{kind: kindScan, key: name})
		}
	}
	if s.chores != nil {
		for _, one := range s.chores() {
			out.running = append(out.running, work{kind: kindChore, key: string(one)})
		}
	}
	s.addDownloads(&out)
	return out
}

// addDownloads adds the downloads that run or are in line.
func (s *server) addDownloads(out *doings) {
	open, err := s.fetch.Active()
	if err != nil {
		slog.Error("activity without downloads", "err", err)
		out.err = err
		return
	}
	var waiting []work
	for _, d := range open {
		one := work{kind: kindDownload, download: d}
		if d.State == model.DownloadRunning {
			out.running = append(out.running, one)
			continue
		}
		waiting = append(waiting, one)
	}
	if len(waiting) > 0 {
		out.waiting = append(out.waiting, waiting)
	}
}

// load counts the work and words it: "Kontor arbeitet: 1 läuft, 3 warten".
func (d doings) load(lang i18n.Lang) load {
	out := load{Running: len(d.running)}
	for _, list := range d.waiting {
		out.Waiting += len(list)
	}
	if !out.Busy() {
		out.Label = i18n.T(lang, "activity.idle")
		return out
	}

	var parts []string
	add := func(n int, key string) {
		if n == 0 {
			return
		}
		if n == 1 {
			key += ".one"
		}
		parts = append(parts, i18n.T(lang, key, number(lang, n)))
	}
	add(out.Running, "activity.runs")
	add(out.Waiting, "activity.waits")
	out.Label = i18n.T(lang, "activity.busy", strings.Join(parts, ", "))
	return out
}

// task is a line of the page: what is done, on what, how far and where more
// of it shows. Total 0: not known.
type task struct {
	What        string // key of its text
	About       string
	Link        string
	Done, Total int
}

// waitList is what waits in one queue; More are not named.
type waitList struct {
	Tasks []task
	More  int
}

type activityData struct {
	Running []task
	Waiting []waitList
	Waits   int // all that wait
}

func (s *server) activityPage(w http.ResponseWriter, r *http.Request) {
	lang := langOf(r)
	now := s.doing()

	var data activityData
	for _, one := range now.running {
		t := s.task(lang, one)
		t.Done, t.Total = s.progressOf(one)
		data.Running = append(data.Running, t)
	}
	for _, list := range now.waiting {
		shown := min(len(list), waitingShown)
		group := waitList{More: len(list) - shown}
		for _, one := range list[:shown] {
			group.Tasks = append(group.Tasks, s.task(lang, one))
		}
		data.Waiting = append(data.Waiting, group)
		data.Waits += len(list)
	}
	s.render(w, r, "laeuft", "activity.title", data)
}

// progressOf is how far a running job is, where its run keeps count.
func (s *server) progressOf(one work) (done, total int) {
	count := jobTexts[one.kind].progress
	if count == nil {
		return 0, 0
	}
	return count(s, one)
}

func (s *server) scanning(one work) (done, total int) { return s.scanProgress(one.key) }

func (s *server) downloading(one work) (done, total int) {
	return one.download.Done, one.download.Total
}

func (s *server) measuring(work) (done, total int) {
	run := s.albumCare.LoudStatus()
	return run.Done, run.Total
}

func (s *server) runningMany(work) (done, total int) {
	run := s.albumCare.Many()
	return run.Done, run.Total
}

func (s *server) checking(work) (done, total int) {
	run := s.backup.Checking()
	return run.Read, run.Total
}

func (s *server) retiring(work) (done, total int) {
	run := s.care.Retiring()
	return run.Seen(), run.Total
}

func (s *server) fixing(one work) (done, total int) {
	run, err := s.care.Fixing(one.key)
	if err != nil {
		return 0, 0
	}
	return run.Seen(), run.Total
}

func (s *server) joining(one work) (done, total int) {
	now, err := s.books.Joining(one.key)
	if err != nil {
		return 0, 0
	}
	return now.Read, now.Total
}

func (s *server) scanProgress(library string) (done, total int) {
	if library == "" {
		now := s.library.Progress()
		return now.Read, now.Total
	}
	now, err := s.books.Progress(library)
	if err != nil {
		return 0, 0
	}
	return now.Read, now.Total
}

// task names one piece of work and where to see more of it.
func (s *server) task(lang i18n.Lang, one work) task {
	if one.kind == kindChore {
		chore := model.Chore(one.key)
		out := task{What: "activity.chore." + one.key, Link: choreLinks[chore]}
		// Volumes show on a shelf of audiobooks, which only the settings name.
		if names := s.books.Names(); chore == model.ChoreVolumes && len(names) > 0 {
			out.Link = shelfPath(names[0])
		}
		return out
	}
	out := task{What: "activity.other", Link: "/"}
	if known, ok := jobTexts[one.kind]; ok {
		out.What, out.Link = "activity.job."+known.text, known.link
	}
	switch jobTexts[one.kind].key {
	case keyFolder:
		out.About = baseName(one.key)
	case keyAlbum:
		out.About, out.Link = s.albumName(one.key, out.Link)
	case keyPicture:
		out.About, out.Link = s.picturedName(one.key, out.Link)
	case keyLibrary:
		out.About, out.Link = one.key, carePath(one.key)
	case keyBook:
		library, folder, _ := strings.Cut(one.key, "/")
		out.About, out.Link = baseName(folder), bookEditPath(library, folder)
	case keyChange:
		out.About, out.Link = s.changeName(one.key)
	case keyDownload:
		out.About = strings.TrimPrefix(one.download.Artist+" – "+one.download.Title, " – ")
	case keySeries:
		// The series is a key of its own there, no name.
		library, _, _ := strings.Cut(one.key, "\x00")
		out.About, out.Link = library, shelfPath(library)
	case keyShelf:
		out.About = one.key
		if one.key == "" {
			out.About = i18n.T(lang, "nav.library")
			return out
		}
		out.Link = shelfPath(one.key)
	}
	return out
}

// baseName is the last part of a folder, "" for none.
func baseName(folder string) string {
	if folder == "" {
		return ""
	}
	return path.Base(folder)
}

// albumName is the title of an album of the library and its page; else the
// name of the folder and the link given.
func (s *server) albumName(folder, link string) (about, to string) {
	if folder == "" {
		return "", link
	}
	entry, err := s.library.Album(folder)
	if err != nil {
		return path.Base(folder), link
	}
	if link == lyricsPath {
		return entry.Album.Title, lyricsURL(folder)
	}
	return entry.Album.Title, albumPath(folder)
}

// picturedName is the name of the artist or album pictures are about, and its
// page; no name for an artist who is gone.
func (s *server) picturedName(key, link string) (about, to string) {
	artist, folder, err := s.library.Pictured(key)
	if err != nil {
		return "", link
	}
	if artist.ID != "" {
		return artist.Name, portraitURL(artist.ID)
	}
	return s.albumName(folder, link)
}

// changeName is what a change of the history is called, and its page.
func (s *server) changeName(key string) (about, link string) {
	id, err := strconv.ParseInt(key, 10, 64)
	if err != nil {
		return "", historyPath
	}
	link = historyPath + "/" + key
	entry, err := s.history.Entry(id)
	if err != nil {
		return "", link
	}
	if entry.Title != "" {
		return entry.Title, link
	}
	return baseName(entry.Folder), link
}
