package web

import (
	"errors"
	"net/http"
	"strings"

	"kontor/internal/services/auth"
)

// cookieName holds the sign-in token.
const cookieName = "kontor_session"

// signInPath shows and takes the password.
const signInPath = "/anmelden"

// open are the paths that need no sign-in.
var open = []string{HealthPath, "/static/", signInPath}

// guard lets only signed-in requests through to the pages.
func (s *server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, path := range open {
			if r.URL.Path == path || strings.HasSuffix(path, "/") && strings.HasPrefix(r.URL.Path, path) {
				next.ServeHTTP(w, r)
				return
			}
		}

		cookie, _ := r.Cookie(cookieName)
		token := ""
		if cookie != nil {
			token = cookie.Value
		}
		ok, err := s.auth.SignedIn(token)
		if err != nil {
			s.fail(w, err)
			return
		}
		if !ok {
			http.Redirect(w, r, signInPath, http.StatusSeeOther)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// formLimit is more than a password form ever needs.
const formLimit = 4 << 10

type signInData struct {
	Busy       bool
	Wrong      bool
	NoPassword bool
}

func (s *server) signInPage(w http.ResponseWriter, r *http.Request) {
	has, err := s.auth.HasPassword()
	if err != nil {
		s.fail(w, err)
		return
	}
	s.render(w, r, "anmelden", "signin.title", signInData{NoPassword: !has})
}

func (s *server) signIn(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, formLimit)
	token, err := s.auth.SignIn(clientOf(r, s.proxies), r.PostFormValue("passwort"))
	if errors.Is(err, auth.ErrBusy) {
		s.renderAs(w, r, http.StatusTooManyRequests, "anmelden", "signin.title", signInData{Busy: true})
		return
	}
	if errors.Is(err, auth.ErrWrong) || errors.Is(err, auth.ErrNoPassword) {
		s.renderAs(w, r, http.StatusUnauthorized, "anmelden", "signin.title", signInData{Wrong: errors.Is(err, auth.ErrWrong), NoPassword: errors.Is(err, auth.ErrNoPassword)})
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}

	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: token, Path: "/", MaxAge: int(auth.Lasting.Seconds()),
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: secure(r)})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *server) signOut(w http.ResponseWriter, r *http.Request) {
	if cookie, _ := r.Cookie(cookieName); cookie != nil {
		if err := s.auth.SignOut(cookie.Value); err != nil {
			s.fail(w, err)
			return
		}
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: secure(r)})
	http.Redirect(w, r, signInPath, http.StatusSeeOther)
}

// secure tells whether the browser came over HTTPS, also behind a proxy.
func secure(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}
