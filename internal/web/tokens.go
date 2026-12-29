package web

import (
	"net/http"
	"strconv"

	"kontor/internal/model"
)

// tokensPath makes and revokes the tokens of the HTTP API (A-13).
const tokensPath = "/wartung/zugang"

// writesField is the box that lets a new token write.
const writesField = "schreiben"

func rightOf(ticked string) model.TokenRight {
	if ticked == "" {
		return model.TokenReads
	}
	return model.TokenWrites
}

type tokensData struct {
	Tokens []model.Token
	Secret string // of the token just made, told this once
}

func (s *server) tokensPage(w http.ResponseWriter, r *http.Request) {
	s.showTokens(w, r, "")
}

func (s *server) showTokens(w http.ResponseWriter, r *http.Request, secret string) {
	tokens, err := s.Auth.Tokens()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	s.render(w, r, "zugang", "api.title", tokensData{Tokens: tokens, Secret: secret})
}

// newToken answers with the page itself, not a redirect: the secret is in no
// address and no database.
func (s *server) newToken(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	session, err := s.session(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if session == "" { // signed out since the request began
		http.Redirect(w, r, signInPath, http.StatusSeeOther)
		return
	}
	secret, err := s.Auth.NewToken(r.PostFormValue("name"), rightOf(r.PostFormValue(writesField)), session)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.showTokens(w, r, secret)
}

func (s *server) revokeToken(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	id, err := strconv.ParseInt(r.PostFormValue("id"), 10, 64)
	if err != nil {
		refuse(w, r, http.StatusBadRequest, err)
		return
	}
	if err := s.Auth.RevokeToken(id); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, tokensPath, http.StatusSeeOther)
}
