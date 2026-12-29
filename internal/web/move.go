package web

import (
	"errors"
	"net/http"
	"path"

	"kontor/internal/model"
	"kontor/internal/services/albumcare"
)

// Moving albums by the path rules (S-03). Every way to it sends a form to one
// address; the preview, the run and taking it back are those of the many
// albums (many.go).
const (
	movePath     = "/umzug"
	moveContinue = "/umzug/weiter"
	moveDrop     = "/umzug/verwerfen"

	moveAlbum  = "album" // the folder of an album, repeated
	movePicked = "wahl"  // the picked albums
	moveAll    = "alle"  // every album the rules want elsewhere
	moveKind   = "art"   // all albums of a kind of the maintenance
)

// moveKinds are the findings of the maintenance a move puts right.
var moveKinds = map[model.HintKind]bool{model.HintCase: true, model.HintFolder: true, model.HintRule: true}

// askMove queues the preview of the move the form names.
func (s *server) askMove(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, editLimit) {
		return
	}
	kind := model.HintKind(r.PostForm.Get(moveKind))
	var err error
	switch {
	case kind != "" && !moveKinds[kind]:
		refuse(w, r, http.StatusBadRequest, errors.New("no such kind"))
		return
	// Not following a special rule may be on purpose: each is ticked by hand.
	case kind != "" && kind != model.HintRule:
		err = s.albumCare.AskMoveKind(kind)
	case r.PostForm.Has(movePicked):
		err = s.albumCare.AskMovePicked()
	case r.PostForm.Has(moveAll):
		err = s.albumCare.AskMoveAll()
	default:
		err = s.albumCare.AskMove(r.PostForm[moveAlbum])
	}
	s.toMany(w, r, err)
}

func (s *server) continueMove(w http.ResponseWriter, r *http.Request) {
	s.toMany(w, r, s.albumCare.AskContinue())
}

func (s *server) dropMove(w http.ResponseWriter, r *http.Request) {
	s.toMany(w, r, s.albumCare.DropUnfinished())
}

func (s *server) moveRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST "+movePath, s.askMove)
	mux.HandleFunc("POST "+moveContinue, s.continueMove)
	mux.HandleFunc("POST "+moveDrop, s.dropMove)
	s.endingRoutes(mux) // renaming too
}

// movedFile is a file of the preview: its names below the old and new folder.
type movedFile struct{ From, To string }

// movedAlbum is an album of the preview as the page lists it.
type movedAlbum struct {
	albumcare.AlbumMove
	Renames bool // only names of files change
	Lines   []movedFile
}

func movedAlbums(moves []albumcare.AlbumMove) []movedAlbum {
	out := make([]movedAlbum, 0, len(moves))
	for _, move := range moves {
		one := movedAlbum{AlbumMove: move, Renames: path.Clean(move.To) == path.Clean(move.Folder)}
		for _, f := range move.Files {
			one.Lines = append(one.Lines, movedFile{From: f.From, To: f.To})
		}
		out = append(out, one)
	}
	return out
}
