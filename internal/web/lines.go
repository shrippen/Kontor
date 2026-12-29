package web

import (
	"path"
	"strconv"
	"strings"
	"time"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/services/history"
)

// historyRow is a line of the history with what the catalogue has of its album
// or book today.
type historyRow struct {
	history.Line
	Face  model.Face
	Cover string      // address of the small cover
	Back  int         // changes of its run that can be taken back at once, or 0
	First *historyRow // the Cause of the line, or nil
}

// previewGap is from how long before its end a preview is worth naming.
const previewGap = time.Minute

// Previewed is when the preview of a change was made, if well before it ended,
// else zero.
func (r historyRow) Previewed() time.Time {
	if r.When().Sub(r.Created) <= previewGap {
		return time.Time{}
	}
	return r.Created
}

// historyDay is the lines of one day.
type historyDay struct {
	Date time.Time
	Rows []historyRow
}

// said is a text that depends on the language, for a place inside another one.
type said interface{ in(lang i18n.Lang) string }

// Busy marks what of a line is at work, for the page to wait for: "r7", or ""
// for nothing. An interrupted change is not.
func (r historyRow) Busy() string {
	atWork := r.Told() == model.StateRunning || r.Told() == model.StateReverting
	if r.Run != nil {
		atWork = r.Run.Busy > 0
	}
	if !atWork {
		return ""
	}
	return "r" + strconv.FormatInt(r.ID, 10)
}

// Reset is the key of what is said where tags go back to what they were, ""
// where they do not; asked is the question before.
func (r historyRow) Reset(asked bool) string {
	switch {
	case r.Deed != change.DeedTags:
		return ""
	case asked:
		return "history.reset"
	case r.Kind == model.ChangeUndo && r.State == model.StateApplied, r.State == model.StateUndone:
		return "history.reset.done"
	}
	return ""
}

// awaits says whether a line changes by itself.
func (r historyRow) awaits() bool { return r.Run == nil && r.Waiting || r.Busy() != "" }

// Row is the line itself, for a page that holds more than it.
func (r historyRow) Row() historyRow { return r }

// Called is the name of the album or book.
func (r historyRow) Called() string {
	title := r.Title
	if r.Library == model.MusicLibrary && (r.Deed == change.DeedStore || r.Deed == change.DeedJoin) {
		title = tagTitle(r.Change)
	}
	for _, name := range []string{r.Name, r.Face.Title, title} {
		if name != "" {
			return name
		}
	}
	return path.Base(r.Folder)
}

// tagTitle is the title of an import, "" where it is only the folder it came
// in, as "ann_fog_WEB": so were those titled that have no album, and older ones.
func tagTitle(c model.Change) string {
	for _, step := range c.Steps {
		// An undo takes the files back to the inbox, so there they are To.
		for _, place := range []model.Place{step.From, step.To} {
			_, in, _ := strings.Cut(place.Rel, "/") // "auto/ann_fog_WEB/CD1/1.flac"
			folder, _, _ := strings.Cut(in, "/")
			if place.Root == model.RootInbox && folder == c.Title {
				return ""
			}
		}
	}
	return c.Title
}

// By is whose album or book it is, or "".
func (r historyRow) By() string {
	if r.Line.By != "" {
		return r.Line.By
	}
	return r.Face.By
}

// headline says what a change did, as "Fog eingelagert". What is not over, or
// did not come about, is told as the wish it was: "Fog einlagern".
func (r historyRow) headline(lang i18n.Lang) string {
	// What was taken back had come about: it is told as done, beside its pill.
	if r.State != model.StateApplied && r.State != model.StateUndone {
		return r.in(lang)
	}
	if r.Kind == model.ChangeUndo && r.Deed != change.DeedUndo {
		return i18n.T(lang, "deed.done.undo", r.wish(lang))
	}
	return r.told(lang, "deed.done.")
}

// in is the change as a wish: "Fog einlagern".
func (r historyRow) in(lang i18n.Lang) string {
	if r.Kind == model.ChangeUndo && r.Deed != change.DeedUndo {
		return i18n.T(lang, "deed.wish.undo", r.wish(lang))
	}
	return r.wish(lang)
}

// wish is in, for an undo the one of the change it takes back.
func (r historyRow) wish(lang i18n.Lang) string { return r.told(lang, "deed.wish.") }

func (r historyRow) told(lang i18n.Lang, how string) string {
	if r.Deed == change.DeedLane {
		return i18n.T(lang, how+string(r.Deed), r.Called(), laneName(lang, r.Lane))
	}
	return i18n.T(lang, how+string(r.Deed), r.Called())
}

// changeTitle is the headline of the page of a change: "Gescheitert: Fog
// einlagern" where the list has a pill.
func changeTitle(lang i18n.Lang, r historyRow) string {
	if r.State == model.StateApplied {
		return r.headline(lang)
	}
	return i18n.T(lang, "history.title."+string(r.Told()), r.in(lang))
}

// lineTitle is what a line of the history says. A run counts what stands:
// "48 Hörbücher verschoben".
func lineTitle(lang i18n.Lang, r historyRow) string {
	run := r.Run
	if run == nil {
		return r.headline(lang)
	}
	kind := runKind(r.Library, run.Deed)
	switch {
	case run.Back:
		return i18n.T(lang, "history.run.back", i18n.T(lang, "history.run.wish."+kind), number(lang, run.Done))
	case run.Done == 0:
		return i18n.T(lang, "history.run.wish."+kind)
	case run.Done == 1:
		return i18n.T(lang, "history.run.one."+kind)
	}
	return i18n.T(lang, "history.run.done."+kind, number(lang, run.Done))
}

// runKind picks the words for a run.
func runKind(library string, deed change.Deed) string {
	switch {
	case library == model.MusicLibrary && deed == change.DeedMove:
		return "albums" // books "move", albums are "albums"
	case library == model.MusicLibrary && (deed == change.DeedLyrics || deed == change.DeedRemove):
		return string(deed)
	case deed == change.DeedMove, deed == change.DeedText:
		return string(deed)
	case library == model.MusicLibrary && deed == change.DeedTags:
		return string(change.DeedTags)
	}
	return "other"
}

// off is a pill for changes that do not stand.
type off struct {
	State model.ChangeState
	Text  string
}

// lineOffs are the pills of a line: none where all is done.
func lineOffs(lang i18n.Lang, r historyRow) (out []off) {
	if r.Run == nil {
		if r.State != model.StateApplied {
			out = append(out, off{r.Told(), i18n.T(lang, "history.state."+string(r.Told()))})
		}
		return out
	}
	for _, one := range []struct {
		state model.ChangeState
		count int
	}{{model.StateStuck, r.Run.Stuck}, {model.StateFailed, r.Run.Failed}, {model.StateCut, r.Run.Cut}, {model.StateRunning, r.Run.Busy}, {model.StateUndone, r.Run.Undone}} {
		if one.count > 0 {
			out = append(out, off{one.state, many("history.off."+string(one.state), one.count).in(lang)})
		}
	}
	return out
}

// days groups lines, latest first, by the day they ended on.
func days(rows []historyRow) (out []historyDay) {
	for _, r := range rows {
		if last := len(out) - 1; last >= 0 && sameDay(out[last].Date, r.When()) {
			out[last].Rows = append(out[last].Rows, r)
			continue
		}
		out = append(out, historyDay{Date: r.When(), Rows: []historyRow{r}})
	}
	return out
}

func sameDay(a, b time.Time) bool {
	return a.Format(time.DateOnly) == b.Format(time.DateOnly)
}

// dayName names a day as seen from now, in the time zone of now:
//
//	today, yesterday, else 22.12.2026
func dayName(lang i18n.Lang, now, t time.Time) string {
	t = t.In(now.Location())
	switch {
	case sameDay(now, t):
		return i18n.T(lang, "day.today")
	case sameDay(now.AddDate(0, 0, -1), t):
		return i18n.T(lang, "day.yesterday")
	}
	return day(lang, t.Format(time.DateOnly))
}

// rows adds to the lines what the catalogue knows of their albums and books.
func (s *server) rows(lines []history.Line) ([]historyRow, error) {
	folders := map[string][]string{}
	for _, l := range lines {
		if at := homeOf(l.Entry); at != "" {
			folders[l.Library] = append(folders[l.Library], at)
		}
	}
	faces := map[string]map[string]model.Face{}
	for library, list := range folders {
		found, err := s.faces(library, list)
		if err != nil {
			return nil, err
		}
		faces[library] = found
	}

	out := make([]historyRow, 0, len(lines))
	for _, l := range lines {
		row, at := historyRow{Line: l}, homeOf(l.Entry)
		if face := faces[l.Library][at]; at != "" && isOf(face, l.Entry) {
			row.Face, row.Cover = face, coverAt(l.Library, at)
		} else if err := s.inboxFace(&row); err != nil {
			return nil, err
		}
		if l.Run != nil && !l.Run.Back && s.canBack(l.Library) {
			row.Back = l.Run.Done
		}
		out = append(out, row)
	}
	return out, s.firsts(out)
}

// inboxFace gives a row the cover of the inbox folder its files are back in,
// as after an import was taken back.
func (s *server) inboxFace(row *historyRow) error {
	folder := backIn(row.Entry)
	if folder == "" {
		return nil
	}
	color, sum, err := s.inbox.CoverOf(folder)
	if err != nil || color == "" {
		return err
	}
	row.Face.Color, row.Cover = color, musicCoverAt(folder, sum)
	return nil
}

// backIn is the inbox folder, "lane/folder", of an album of the music that
// is not in the library after all; else "".
func backIn(e history.Entry) string {
	undone := e.State == model.StateUndone && e.Kind != model.ChangeUndo
	undoes := e.State == model.StateApplied && e.Kind == model.ChangeUndo
	if !undone && !undoes || e.Library != model.MusicLibrary || e.Deed != change.DeedStore {
		return ""
	}
	for _, step := range e.Steps {
		// An undo takes the files back to the inbox, so there they are To.
		for _, place := range []model.Place{step.From, step.To} {
			parts := strings.Split(place.Rel, "/")
			if place.Root == model.RootInbox && len(parts) > 2 {
				return parts[0] + "/" + parts[1]
			}
		}
	}
	return ""
}

// firsts gives the lines the rows of their causes, all read at once.
func (s *server) firsts(rows []historyRow) error {
	var causes []history.Line
	for _, r := range rows {
		if r.Cause != nil {
			causes = append(causes, history.Line{Entry: *r.Cause})
		}
	}
	if len(causes) == 0 {
		return nil
	}
	found, err := s.rows(causes)
	if err != nil {
		return err
	}
	for i := range rows {
		if rows[i].Cause != nil {
			rows[i].First, found = &found[0], found[1:]
		}
	}
	return nil
}

// canBack says whether a run of a library can be taken back now.
func (s *server) canBack(library string) bool {
	if library == model.MusicLibrary {
		return s.albumCare.CanBack()
	}
	return s.care.CanBack(library)
}

// homeOf is the folder of the library the album or book of a change is in, as
// far as the change tells; "" where it is in none or that is not sure.
//
//	Ann/x ─► Ann/Fog  applied: Ann/Fog, failed: Ann/x, stuck: ""
func homeOf(e history.Entry) string {
	stands, gone := e.State == model.StateApplied, e.State == model.StateUndone || e.State == model.StateFailed || e.State == model.StatePlanned
	if e.Kind == model.ChangeUndo { // one that failed left all as the change had made it
		stands, gone = gone, stands
	}
	switch e.Deed {
	case change.DeedRemove:
		if gone {
			return e.Folder
		}
	case change.DeedTags, change.DeedLyrics, change.DeedText, change.DeedJoin, change.DeedCover, change.DeedCoverNew:
		return e.Folder
	case change.DeedStore:
		if stands {
			return e.Folder
		}
	case change.DeedMove:
		if stands {
			return e.Folder
		}
		if gone {
			return e.Replaces
		}
	}
	return ""
}

// isOf says whether what the catalogue has in the folder of a change is what the
// change was about: another may have come there since.
func isOf(face model.Face, e history.Entry) bool {
	if e.Name == "" && e.Library == model.MusicLibrary && (e.Deed == change.DeedStore || e.Deed == change.DeedJoin) {
		return true // the change names only the folder it came in
	}
	return face.Title != "" && (face.Title == e.Name || face.Title == e.Title || face.Title+" – "+face.By == e.Title)
}

func (s *server) faces(library string, folders []string) (map[string]model.Face, error) {
	if library == model.MusicLibrary {
		return s.library.Faces(folders)
	}
	return s.books.Faces(library, folders)
}

// coverAt is the address of the small cover of an album, or of a book of library.
func coverAt(library, folder string) string {
	if library == model.MusicLibrary {
		return coverPath(folder)
	}
	return thumbPath(library, folder)
}
