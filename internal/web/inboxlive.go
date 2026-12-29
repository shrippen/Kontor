package web

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"html/template"
	"net/http"
	"regexp"
	"strings"

	"kontor/internal/i18n"
)

// The list of the inbox renews itself (A-06): inbox.js asks for the stamp and
// fetches the page once it differs.
const (
	inboxStandPath = "/eingang/stand"
	stampBytes     = 8
)

// inboxStamped is the view with the stamp of the parts that renew themselves.
// It is of what they show, so it changes only when the list would look
// different.
func (s *server) inboxStamped(r *http.Request) (inboxView, error) {
	data, err := s.inboxView(r)
	if err != nil {
		return data, err
	}
	shut, err := s.shutIn("")
	if err != nil {
		return data, err
	}
	frame := view{Lang: i18n.Pick(r.Header.Get("Accept-Language")), Data: data, Scan: s.library.Progress(), Shut: shut.Told()}

	for name, into := range map[string]*template.HTML{"inbox-head": &data.Head, "inbox-list": &data.Body, "inbox-how": &data.How} {
		var out strings.Builder
		if err := s.pages["eingang"].ExecuteTemplate(&out, name, frame); err != nil {
			return data, err
		}
		*into = template.HTML(out.String()) // our own template, escaped there
	}
	data.Stamp = stampOf(string(data.Head + data.Body + data.How))
	return data, nil
}

// timeWords are what a time of the list reads, which changes with the day.
var timeWords = regexp.MustCompile(`(<time [^>]*>)[^<]*`)

// stampOf names what the parts of the list show.
func stampOf(parts string) string {
	sum := sha256.Sum256([]byte(timeWords.ReplaceAllString(parts, "$1")))
	return hex.EncodeToString(sum[:stampBytes])
}

// inboxStand answers the stamp of the list the query asks to see.
func (s *server) inboxStand(w http.ResponseWriter, r *http.Request) {
	data, err := s.inboxStamped(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(struct {
		Stamp string `json:"stamp"`
	}{data.Stamp})
}
