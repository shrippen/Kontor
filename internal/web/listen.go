package web

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"kontor/internal/services/library"
)

// musicTonePath answers with the sound of a track of the music:
// ?ordner=<folder>&datei=<file>, plus "um=1" to convert it and "ab=<seconds>"
// to start a converted one there.
const musicTonePath = "/ton/musik"

const (
	folderParam  = "ordner"
	fileParam    = "datei"
	convertParam = "um"
	fromParam    = "ab"
	// toneCache lets only the owner's browser keep a track, and ask each time
	// whether it is still the file: a change to its tags rewrites it.
	toneCache = "private, no-cache"
	// retrySeconds is when another try may work.
	retrySeconds = "5"
)

func (s *server) toneRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+musicTonePath, s.toneOf(func(q url.Values, how library.Listening) (library.Tone, error) {
		return s.Library.Listen(q.Get(folderParam), q.Get(fileParam), how)
	}))
	s.hearRoutes(mux)
}

// toneOf answers with the tone a source finds for the query.
func (s *server) toneOf(source func(url.Values, library.Listening) (library.Tone, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		how := library.AsItIs
		if q.Get(convertParam) != "" {
			how = library.Converted
		}
		tone, err := source(q, how)
		if err != nil {
			s.failTone(w, r, err)
			return
		}
		s.playTone(w, r, tone)
	}
}

// playTone answers with a tone of any source: a file with ranges, or what is
// converted as it is made.
func (s *server) playTone(w http.ResponseWriter, r *http.Request, tone library.Tone) {
	h := w.Header()
	h.Set("Content-Type", tone.Type)
	h.Set("Cache-Control", toneCache)
	if tone.File != nil {
		defer tone.File.Close()
		http.ServeContent(w, r, tone.Name, tone.Changed, tone.File)
		return
	}

	// The length of what is converted is not known: no ranges, "ab" seeks.
	h.Set("Accept-Ranges", "none")
	h.Set("Cache-Control", "no-store")
	if r.Method == http.MethodHead {
		if err := tone.Free(); err != nil {
			s.failTone(w, r, err)
		}
		return
	}
	from := startAt(r.URL.Query().Get(fromParam), tone.Length)
	out := &written{ResponseWriter: w}
	err := tone.Convert(r.Context(), from, out)
	if err == nil || r.Context().Err() != nil {
		return
	}
	if !out.any {
		s.failTone(w, r, err)
		return
	}
	slog.Warn("converting broke off", "file", tone.Name, "err", err)
}

// startAt reads "ab": seconds within the track, else its start.
func startAt(seconds string, length time.Duration) time.Duration {
	n, err := strconv.ParseFloat(strings.TrimSpace(seconds), 64)
	if err != nil || !(n > 0) || n >= length.Seconds() {
		return 0
	}
	return time.Duration(n * float64(time.Second))
}

// written notes that something of an answer went out.
type written struct {
	http.ResponseWriter
	any bool
}

func (w *written) Write(p []byte) (int, error) {
	w.any = true
	return w.ResponseWriter.Write(p)
}

// failTone answers why there is no sound: 503 while it may work later.
func (s *server) failTone(w http.ResponseWriter, r *http.Request, err error) {
	w.Header().Del("Cache-Control")
	w.Header().Del("Accept-Ranges")
	if errors.Is(err, library.ErrNoSlot) || errors.Is(err, library.ErrSlow) {
		w.Header().Set("Retry-After", retrySeconds)
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	s.fail(w, r, err)
}
