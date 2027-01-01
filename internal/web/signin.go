package web

import (
	"errors"
	"net/http"
	"strings"

	"kontor/internal/services/auth"
)

// The cookie that holds the sign-in token, over HTTP and over HTTPS. A
// browser takes a "__Host-" name only from HTTPS, with Secure, Path=/ and no
// Domain: no HTTP page and no other hostname can plant it.
const (
	cookieName     = "kontor_session"
	hostCookieName = "__Host-" + cookieName
)

// outCookie marks a browser the owner signed out of; static/signedout.js reads
// it. It says nothing else and opens nothing.
const outCookie = "kontor_out"

// signInPath shows and takes the password.
const signInPath = "/anmelden"

// signOutPath ends the sign-in.
const signOutPath = "/abmelden"

// open are the paths that need no sign-in.
var open = []string{HealthPath, "/static/", signInPath, oidcPath, oidcReturnPath,
	apiPrefix, // the API asks for a token itself and knows no cookie
}

// guard lets only signed-in requests through to the pages.
func (s *server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, path := range open {
			if r.URL.Path == path || strings.HasSuffix(path, "/") && strings.HasPrefix(r.URL.Path, path) {
				next.ServeHTTP(w, r)
				return
			}
		}

		ok, err := s.signedIn(r)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if !ok {
			// A sign-in that is over already leaves its pages in the browser too.
			if r.Method == http.MethodPost && r.URL.Path == signOutPath {
				markOut(w, r)
			}
			http.Redirect(w, r, signInPath, http.StatusSeeOther)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// formLimit is more than a password form ever needs.
const formLimit = 4 << 10

type signInData struct {
	Throttled  bool
	Wrong      bool
	NoPassword bool
	Provider   string // the name of the OpenID Connect provider, "" for none
	Nobody     bool   // oidc.allowed is empty
	Problem    string // key of the text on a sign-in at the provider, or ""
}

// showSignIn renders the sign-in page with what it offers of a provider.
func (s *server) showSignIn(w http.ResponseWriter, r *http.Request, status int, data signInData) {
	name, door := s.Auth.Provider()
	data.Provider, data.Nobody = name, door == auth.DoorNobody
	s.renderAs(w, r, status, signInView, "signin.title", data)
}

// unconfirmed is how a page answers a password that did not confirm a change:
// the status and the key of the text. ok is false for any other error.
func unconfirmed(err error) (status int, word string, ok bool) {
	switch {
	case errors.Is(err, auth.ErrWrong):
		return http.StatusUnauthorized, "signin.wrong", true
	case errors.Is(err, auth.ErrThrottled):
		return http.StatusTooManyRequests, "signin.throttled", true
	case errors.Is(err, auth.ErrNoPassword):
		return http.StatusUnauthorized, "signin.none", true
	}
	return 0, "", false
}

// signedIn tells whether the request carries a valid sign-in.
func (s *server) signedIn(r *http.Request) (bool, error) {
	session, err := s.session(r)
	return session != "", err
}

// session is the valid sign-in the request carries, or "".
func (s *server) session(r *http.Request) (string, error) {
	// Any of that name counts: a neighbour can put one of its own first,
	// e.g. a subdomain over HTTP, which must not lock the owner out.
	for _, cookie := range r.CookiesNamed(sessionName(r)) {
		ok, err := s.Auth.SignedIn(cookie.Value)
		if err != nil {
			return "", err
		}
		if ok {
			return cookie.Value, nil
		}
	}
	return "", nil
}

// signInPage sends who is signed in already to the shelf, as the page
// would offer them nothing.
func (s *server) signInPage(w http.ResponseWriter, r *http.Request) {
	in, err := s.signedIn(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if in {
		unmark(w, r)
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}

	has, err := s.Auth.HasPassword()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.showSignIn(w, r, http.StatusOK, signInData{NoPassword: !has})
}

func (s *server) signIn(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	token, err := s.Auth.SignIn(s.sender(r), r.PostFormValue("passwort"))
	if errors.Is(err, auth.ErrThrottled) {
		s.showSignIn(w, r, http.StatusTooManyRequests, signInData{Throttled: true})
		return
	}
	if errors.Is(err, auth.ErrWrong) || errors.Is(err, auth.ErrNoPassword) {
		s.showSignIn(w, r, http.StatusUnauthorized, signInData{Wrong: errors.Is(err, auth.ErrWrong), NoPassword: errors.Is(err, auth.ErrNoPassword)})
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}

	enter(w, r, token)
}

// enter gives the browser its sign-in and leads to the shelf, always there: no
// address of the request says where to.
func enter(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{Name: sessionName(r), Value: token, Path: "/", MaxAge: int(auth.Lasting.Seconds()),
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: secure(r)})
	unmark(w, r)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *server) signOut(w http.ResponseWriter, r *http.Request) {
	names := []string{sessionName(r)}
	// Over HTTPS a plain cookie that is still there goes too.
	if _, err := r.Cookie(cookieName); err == nil && secure(r) {
		names = append(names, cookieName)
	}

	for _, name := range names {
		if err := s.endSession(w, r, name); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	markOut(w, r)
	http.Redirect(w, r, signInPath, http.StatusSeeOther)
}

// markOut leaves the mark of a sign-out, see outCookie.
func markOut(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: outName(r), Value: "1", Path: "/", MaxAge: int(auth.Lasting.Seconds()), SameSite: http.SameSiteLaxMode, Secure: secure(r)})
}

// unmark takes it back from who is signed in.
func unmark(w http.ResponseWriter, r *http.Request) {
	if _, err := r.Cookie(outName(r)); err == nil {
		http.SetCookie(w, &http.Cookie{Name: outName(r), Path: "/", MaxAge: -1, SameSite: http.SameSiteLaxMode, Secure: secure(r)})
	}
}

// endSession ends the sign-in of every cookie with this name and removes it.
func (s *server) endSession(w http.ResponseWriter, r *http.Request, name string) error {
	for _, cookie := range r.CookiesNamed(name) {
		if err := s.Auth.SignOut(cookie.Value); err != nil {
			return err
		}
	}
	http.SetCookie(w, &http.Cookie{Name: name, Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: secure(r)})
	return nil
}

// sessionName is the only cookie that counts for this request. Over HTTPS a
// plain one is ignored, as any service on this hostname could have set it.
func sessionName(r *http.Request) string {
	if secure(r) {
		return hostCookieName
	}
	return cookieName
}

// outName is the name of outCookie for this request, as with the sign-in: the
// two ways in know nothing of each other's sign-out.
func outName(r *http.Request) string {
	if secure(r) {
		return "__Host-" + outCookie
	}
	return outCookie
}

// secure tells whether the browser came over HTTPS, also behind a proxy.
func secure(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}
