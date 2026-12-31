package web

import (
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"kontor/internal/model"
	"kontor/internal/services/books"
	"kontor/internal/services/history"
	"kontor/internal/services/inbox"
	"kontor/internal/services/jobs"
	"kontor/internal/services/prepare"
)

// inboxView is the inbox page's data: the folders, and what the last
// request for many of them did (the query of the redirect; "" before).
type inboxView struct {
	Results    []inbox.Result
	Art        inboxArt
	Held       map[string]heldRow // rows that stay where they are, see heldKey
	Libraries  []string           // of audiobooks; with several a row names its own
	Shut       model.Shut         // whole lanes nobody may look into
	Refused    string             // why nothing can be stored, or ""
	Empty      bool               // the library is empty and not adopted yet
	Stalled    string             // why the inbox cannot be looked through, or ""
	Unlisted   []string           // folders not listed, as their search fails
	Books      []books.Arrival
	Unready    []string // libraries of Books that take nothing in now, and why
	ShutBooks  []shutLibrary
	Asked      bool
	Taken      int
	Skipped    int
	Full       bool     // the queue's limit left some of them out
	Hits       []string // the folders of prepare with a sure release (W-03)
	LeftOut    []string // what the one order for all did not store, and still is here
	QueueLimit int      // how many requests wait at most
	Pick       bool     // folders can be picked: Watch writes
	Gone       string   // why the book of the last request is not there, or ""
	Resting    bool     // nothing is taken in by itself until the owner says so
	Upload     string   // what became of the upload before; "" none
	Limit      int64    // the most bytes one upload may hold
	Stamp      string   // of what the list shows, see inboxStamp

	Head, Body, How template.HTML // the parts that renew themselves, as stamped
}

// inboxPath is the page of the inbox, where its forms lead back to.
const inboxPath = "/eingang"

// musicCoverPath serves the covers of the music in the inbox.
const musicCoverPath = "/eingang/cover"

// musicCoverAt is the address of the cover of a folder of the music in the
// inbox; sum tells a browser that it is another picture.
func musicCoverAt(folder, sum string) string {
	return musicCoverPath + "?" + url.Values{folderField: {folder}, "v": {sum}}.Encode()
}

func (s *server) musicCover(w http.ResponseWriter, r *http.Request) {
	thumb, err := s.Inbox.Cover(r.URL.Query().Get(folderField))
	s.picture(w, r, thumb, err)
}

// planCoverPath serves the cover a preview would write.
const (
	planCoverPath = "/eingang/vorschau-cover"
)

// planCoverAt is its address; sum tells a browser that it is another picture.
func planCoverAt(id int64, sum string) string {
	return planCoverPath + "?" + url.Values{changeField: {strconv.FormatInt(id, 10)}, "v": {sum}}.Encode()
}

// planCover answers from the stored preview: nothing is loaded from elsewhere.
func (s *server) planCover(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.URL.Query().Get(changeField), 10, 64)
	if err != nil {
		notFound(w, r)
		return
	}
	data, err := s.Inbox.PlannedCover(id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if len(data) == 0 {
		notFound(w, r)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(data))
	w.Header().Set("Cache-Control", coverAge)
	w.Write(data)
}

// inboxPage lists the folders in auto, preview, prepare and bootleg with the releases the
// background search found (E-06, E-07). It reads only what is stored.
func (s *server) inboxPage(w http.ResponseWriter, r *http.Request) {
	view, err := s.inboxStamped(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.Inbox.AskRecheck() // for the next look: the cause may be gone
	s.Books.AskRecheck()
	s.render(w, r, "eingang", "nav.inbox", view)
}

// inboxView is what the query asks to see, from the database and memory.
func (s *server) inboxView(r *http.Request) (view inboxView, err error) {
	results, err := s.Inbox.Results()
	if err != nil {
		return inboxView{}, err
	}
	novels, err := s.Books.Arrivals()
	if err != nil {
		return view, err
	}
	view = inboxView{Results: results, Shut: s.Inbox.Shut(), Books: novels, Unready: s.Books.Refused(), Libraries: s.Books.Names()}
	view.Art = inboxArt(r.URL.Query().Get(artKey))
	if view.Held, err = s.heldOf(r.URL.Query(), results); err != nil {
		return view, err
	}
	if view.Art == artBooks {
		if view.ShutBooks, err = s.shutBooks(); err != nil {
			return view, err
		}
	}
	view.QueueLimit = jobs.Limit
	view.LeftOut = stillLeftOut(results, s.Inbox.LeftOut())
	for _, r := range results {
		if r.Hit() {
			view.Hits = append(view.Hits, r.Folder)
		}
	}
	view.Pick = s.Inbox.Writes()
	view.Refused, view.Empty = s.Inbox.Refused()
	if view.Stalled = s.Inbox.Stalled(); view.Stalled == view.Refused {
		view.Refused = "" // said once is enough
	}
	view.Unlisted, err = s.Inbox.Unlisted(results)
	resting, unknown := s.Inbox.Resting()
	if err := errors.Join(err, unknown); err != nil {
		return view, err
	}
	view.Resting = resting
	view.Gone = goneSaid(r.URL.Query())
	view.Upload = uploadSaid(r)
	view.Limit = uploadLimit
	q := r.URL.Query()
	taken, errTaken := strconv.Atoi(q.Get(takenKey))
	skipped, errSkipped := strconv.Atoi(q.Get(skippedKey))
	if errTaken == nil && errSkipped == nil && taken >= 0 && skipped >= 0 {
		view.Asked, view.Taken, view.Skipped = true, taken, skipped
		view.Full = q.Get(fullKey) != ""
	}
	return view, nil
}

// goneSaid is why the book the query asked about left the list, or "".
func goneSaid(q url.Values) string {
	switch why := q.Get(goneKey); why {
	case goneAway, goneTyped, goneStored:
		return why
	}
	return ""
}

// heldOf are the held rows of the query, those gone with what took them.
func (s *server) heldOf(q url.Values, results []inbox.Result) (map[string]heldRow, error) {
	held := heldRows(q)
	var stored []string // folders in the library
	for folder, row := range held {
		var err error
		if i := slices.IndexFunc(results, func(r inbox.Result) bool { return r.Folder == folder }); i >= 0 {
			if row.anew, err = s.Inbox.Anew(results[i], row.change); err != nil {
				return nil, err
			}
			held[folder] = row
			continue
		}
		var by int64
		if row.left, row.into, by, err = s.Inbox.Left(folder, row.change); err != nil {
			return nil, err
		}
		if row.into != "" {
			stored = append(stored, row.into)
		}
		if row.undo, err = s.undoable(by); err != nil {
			return nil, err
		}
		held[folder] = row
	}

	faces, err := s.Library.Faces(stored)
	if err != nil {
		return nil, err
	}
	for folder, row := range held {
		row.face = faces[row.into]
		held[folder] = row
	}
	return held, nil
}

// undoable is id if that change can be taken back now, else 0.
func (s *server) undoable(id int64) (int64, error) {
	if id == 0 {
		return 0, nil
	}
	entry, err := s.History.Entry(id)
	if err != nil || entry.Action != history.ActionUndo {
		return 0, err
	}
	return id, nil
}

// replaceKey is the field of the form that asks for a preview that also
// replaces the album of the library, and holds its folder as the page
// named it (E-10).
const replaceKey = "replace"

// joinKey is replaceKey for a preview that adds the lacking tracks to the
// album instead.
const joinKey = "join"

// preview queues the plan of one folder as the chosen release, or the one
// named in the text field (E-02, E-07), and shows the page again. Nothing
// waits for disk or network: the background run plans.
func (s *server) preview(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	release := r.PostFormValue("other")
	if strings.TrimSpace(release) == "" {
		release = r.PostFormValue("release")
	}
	mode, old := prepare.PreviewAdd, r.PostFormValue(replaceKey)
	if old != "" {
		mode = prepare.PreviewReplace
	}
	if join := r.PostFormValue(joinKey); join != "" {
		mode, old = prepare.PreviewJoin, join
	}
	s.goOn(w, r, inboxPath, s.Inbox.AskPreview(r.PostFormValue(folderField), release, mode, old))
}

// store queues the import of the plan the page showed (E-02, E-03) and
// shows the page again; the background run imports.
func (s *server) store(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	id, err := strconv.ParseInt(r.PostFormValue(changeField), 10, 64)
	if err != nil {
		refuse(w, r, http.StatusBadRequest, err)
		return
	}
	s.goOn(w, r, inboxPath, s.Inbox.AskStore(r.PostFormValue(folderField), id))
}

// shutLibrary is a library of audiobooks with folders nobody may look into.
type shutLibrary struct {
	Name    string
	Folders int
}

// shutBooks are the libraries of audiobooks that cannot be read in full.
func (s *server) shutBooks() (out []shutLibrary, err error) {
	for _, name := range s.Books.Names() {
		shut, err := s.Books.Shut(name)
		if err != nil {
			return nil, err
		}
		if n := len(shut.Told()); n > 0 {
			out = append(out, shutLibrary{name, n})
		}
	}
	return out, nil
}

// stillLeftOut are the folders the orders for all left out that the button for
// all would still not take.
func stillLeftOut(results []inbox.Result, left []string) (out []string) {
	for _, r := range results {
		if slices.Contains(left, r.Folder) && r.Import != model.StateApplied && !r.Queued && !atOnce(r) {
			out = append(out, r.Folder)
		}
	}
	return out
}

// takenKey and skippedKey carry the count of a request for many folders
// back to the page.
const (
	takenKey   = "angenommen"
	skippedKey = "uebersprungen"
	fullKey    = "voll"
)

// manyLimit is the most a form of many folders may hold: every folder of
// a big inbox with long names, far above the password form's formLimit.
const manyLimit = 1 << 20

// previewAll queues the preview of the chosen folders as their best
// releases (E-11) and shows the page with how many were taken.
func (s *server) previewAll(w http.ResponseWriter, r *http.Request) {
	s.askAll(w, r, func(plans []inbox.Plan) (int, int, error) { return s.Inbox.AskPreviews(foldersOf(plans)) })
}

// searchAll queues a new search of the chosen folders (W-01).
func (s *server) searchAll(w http.ResponseWriter, r *http.Request) {
	s.askAll(w, r, func(plans []inbox.Plan) (int, int, error) { return s.Inbox.AskSearches(foldersOf(plans)) })
}

// endRest lets sure albums and books be taken in by themselves again.
func (s *server) endRest(w http.ResponseWriter, r *http.Request) {
	s.goOn(w, r, inboxPath, s.Inbox.EndRest())
}

// source keeps the page a folder's album comes from, which queues a search
// (W-02), and shows the inbox again.
func (s *server) source(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	s.goOn(w, r, inboxPath, s.Inbox.SetSource(r.PostFormValue(folderField), r.PostFormValue("source")))
}

// confirmField is sent as confirmed by the form of a move or of the trash that
// was shown the owner.
const (
	confirmField = "confirm"
	confirmed    = "1"
)

// moveAll shows what moving the chosen folders to the chosen lane would
// do (A-01); only the form of that page, sent with confirm, queues it
// (E-11) and shows the inbox with how many were taken.
func (s *server) moveAll(w http.ResponseWriter, r *http.Request) {
	s.shelveAll(w, r, shelveForm{
		kind: shelveMove,
		show: func(folders []string) ([]inbox.Shelving, error) {
			return s.Inbox.ShowMoves(folders, r.PostFormValue("lane"))
		},
		ask: func(folders []string) (int, int, error) { return s.Inbox.AskMoves(folders, r.PostFormValue("lane")) },
	})
}

// trashAll is moveAll for the trash.
func (s *server) trashAll(w http.ResponseWriter, r *http.Request) {
	s.shelveAll(w, r, shelveForm{kind: shelveTrash, show: s.Inbox.ShowTrash, ask: s.Inbox.AskTrash})
}

// shelveKind says where chosen folders go.
type shelveKind string

const (
	shelveMove  shelveKind = "move"
	shelveTrash shelveKind = "trash"
)

// shelveForm is what moveAll and trashAll differ in.
type shelveForm struct {
	kind shelveKind
	show func([]string) ([]inbox.Shelving, error)
	ask  func([]string) (int, int, error)
}

// split shows what splitting a folder of several albums would do (E-12);
// only the form of that page, sent with confirm, queues it.
func (s *server) split(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	folder := r.PostFormValue(folderField)
	if r.PostFormValue(confirmField) != confirmed {
		shown, err := s.Inbox.ShowSplit(folder)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		s.render(w, r, "bestaetigen", "nav.inbox", confirmView{question: askSplit(shown), Stays: shown.Stays})
		return
	}
	s.goOn(w, r, inboxPath, s.Inbox.AskSplit(folder, r.PostFormValue("seen")))
}

func (s *server) shelveAll(w http.ResponseWriter, r *http.Request, form shelveForm) {
	picks, plans, broken, ok := chosen(w, r)
	if !ok {
		return
	}
	folders := foldersOf(plans)

	if r.PostFormValue(confirmField) != confirmed {
		rows, err := form.show(folders)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		view := confirmView{question: askShelve(form.kind, rows)}
		view.Fields = fieldsOf("pick", picks)
		if form.kind == shelveMove {
			view.Fields = append(view.Fields, formValue{"lane", r.PostFormValue("lane")})
		}
		s.render(w, r, "bestaetigen", "nav.inbox", view)
		return
	}

	fulls := s.Inbox.Fulls()
	taken, skipped, err := form.ask(folders)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.showTaken(w, r, taken, skipped+broken, fulls)
}

func foldersOf(plans []inbox.Plan) []string {
	folders := make([]string, len(plans))
	for i, p := range plans {
		folders[i] = p.Folder
	}
	return folders
}

// storeAll queues the import of the previews the page showed for the
// chosen folders (E-11) and shows the page with how many were taken.
func (s *server) storeAll(w http.ResponseWriter, r *http.Request) {
	s.askAll(w, r, func(plans []inbox.Plan) (int, int, error) {
		// The form is read by now: the one button for all names itself.
		if r.PostForm.Get(onlyField) == onlyClean {
			return s.Inbox.AskCleanStores(plans)
		}
		return s.Inbox.AskStores(plans)
	})
}

func (s *server) askAll(w http.ResponseWriter, r *http.Request, ask func([]inbox.Plan) (int, int, error)) {
	_, plans, broken, ok := chosen(w, r)
	if !ok {
		return
	}
	fulls := s.Inbox.Fulls()
	taken, skipped, err := ask(plans)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.showTaken(w, r, taken, skipped+broken, fulls)
}

// chosen reads the chosen folders of a form: the values of the check boxes and
// what they mean. If there are none it answers itself; ok is false then.
func chosen(w http.ResponseWriter, r *http.Request) (picks []string, plans []inbox.Plan, broken int, ok bool) {
	if !readForm(w, r, manyLimit) {
		return nil, nil, 0, false
	}
	picks = r.PostForm["pick"]
	if len(picks) == 0 {
		refuse(w, r, http.StatusBadRequest, errNoChoice)
		return nil, nil, 0, false
	}
	plans, broken = parsePicks(picks)
	return picks, plans, broken, true
}

// showTaken goes back to the inbox, which says how many folders were taken,
// and whether the queue's limit left some out, as Fulls grew since before.
func (s *server) showTaken(w http.ResponseWriter, r *http.Request, taken, skipped int, before int64) {
	query := url.Values{takenKey: {strconv.Itoa(taken)}, skippedKey: {strconv.Itoa(skipped)}}
	if s.Inbox.Fulls() != before {
		query.Set(fullKey, "1")
	}
	http.Redirect(w, r, inboxPath+"?"+query.Encode(), http.StatusSeeOther)
}

// parsePicks reads the check boxes' values, "<preview shown>:<folder>",
// and counts the ones that are none.
func parsePicks(picks []string) (plans []inbox.Plan, broken int) {
	for _, pick := range picks {
		number, folder, ok := strings.Cut(pick, ":")
		id, err := strconv.ParseInt(number, 10, 64)
		if !ok || err != nil || id < 0 {
			broken++
			continue
		}
		plans = append(plans, inbox.Plan{Folder: folder, ID: id})
	}
	return plans, broken
}

var errNoChoice = errors.New("no folder chosen")
