package web

import (
	"errors"
	"log/slog"
	"net/http"

	"kontor/internal/services/auth"
)

// The sign-in at an OpenID Connect provider: the start, and where the provider
// sends the browser back to (settings.OIDC.Return).
const (
	oidcPath       = signInPath + "/oidc"
	oidcReturnPath = oidcPath + "/zurueck"
)

// The cookie that ties a sign-in under way to its browser; "__Host-" over
// HTTPS, as for the session.
const (
	oidcCookie     = "kontor_oidc"
	oidcHostCookie = "__Host-" + oidcCookie
)

// The texts of the sign-in page on what became of it.
const (
	oidcStale   = "signin.oidc.stale"
	oidcRefused = "signin.oidc.refused"
	oidcFailed  = "signin.oidc.failed"

	oidcThrottled = "signin.oidc.throttled"
)

func oidcName(r *http.Request) string {
	if secure(r) {
		return oidcHostCookie
	}
	return oidcCookie
}

// oidcStart sends the browser to the provider. It is a link, not a form: the
// Content-Security-Policy keeps forms from being led elsewhere.
func (s *server) oidcStart(w http.ResponseWriter, r *http.Request) {
	in, err := s.signedIn(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if in {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}

	// A picture or frame on another site must not use up the owner's tries.
	if dest := r.Header.Get("Sec-Fetch-Dest"); dest != "" && dest != "document" {
		refuse(w, r, http.StatusForbidden, errors.New(http.StatusText(http.StatusForbidden)))
		return
	}
	if !s.auth.MayBegin(s.sender(r)) {
		s.oidcProblem(w, r, auth.ErrThrottled)
		return
	}

	address, value, err := s.auth.BeginOIDC(r.Context())
	if err != nil {
		s.oidcProblem(w, r, err)
		return
	}
	// Lax: the way back from the provider is a navigation from another site.
	http.SetCookie(w, &http.Cookie{Name: oidcName(r), Value: value, Path: "/", MaxAge: int(auth.AttemptLasting.Seconds()),
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: secure(r)})
	http.Redirect(w, r, address, http.StatusSeeOther)
}

// oidcReturn takes what the provider sent back and signs in.
func (s *server) oidcReturn(w http.ResponseWriter, r *http.Request) {
	var value string
	if cookie, err := r.Cookie(oidcName(r)); err == nil {
		value = cookie.Value
	}
	http.SetCookie(w, &http.Cookie{Name: oidcName(r), Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: secure(r)})

	q := r.URL.Query()
	if q.Has("error") {
		s.oidcProblem(w, r, s.auth.DenyOIDC(value, q.Get("state"), q.Get("error")))
		return
	}
	token, err := s.auth.FinishOIDC(r.Context(), value, q.Get("state"), q.Get("code"))
	if err != nil {
		s.oidcProblem(w, r, err)
		return
	}
	s.auth.Arrived(s.sender(r))
	enter(w, r, token)
}

// oidcProblem says on the sign-in page why the provider led nowhere.
func (s *server) oidcProblem(w http.ResponseWriter, r *http.Request, err error) {
	var status int
	var text string
	switch {
	case errors.Is(err, auth.ErrNoProvider):
		notFound(w, r)
		return
	case errors.Is(err, auth.ErrAttempt):
		status, text = http.StatusBadRequest, oidcStale
	case errors.Is(err, auth.ErrThrottled):
		status, text = http.StatusTooManyRequests, oidcThrottled
	case errors.Is(err, auth.ErrNotAllowed):
		status, text = http.StatusForbidden, oidcRefused
	case errors.Is(err, auth.ErrProvider):
		slog.Warn("sign-in at the provider", "err", err)
		status, text = http.StatusBadGateway, oidcFailed
	default:
		s.fail(w, r, err)
		return
	}

	has, err := s.auth.HasPassword()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.showSignIn(w, r, status, signInData{NoPassword: !has, Problem: text})
}
