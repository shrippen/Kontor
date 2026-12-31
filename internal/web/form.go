package web

import (
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
)

// The answers to a form that is not taken. Fixed, as the error of reading one
// can name addresses of the connection, e.g. "read tcp 10.0.0.2:8080->...".
const (
	formIncomplete = "the form did not arrive whole"
	formTooLarge   = "the form is too large"
	formUnreadable = "the form cannot be read"
	formMultipart  = "a multipart form is not taken here"
)

// changeField names the number of a change, in a form or in the address of
// what its preview shows.
const changeField = "change"

// readForm reads the URL-encoded form of a request, at most limit bytes. Else
// it answers itself and returns false: PostFormValue would read the fields of
// such a form as empty, also those of a multipart one.
func readForm(w http.ResponseWriter, r *http.Request, limit int64) bool {
	if kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); kind == "multipart/form-data" {
		refuse(w, r, http.StatusUnsupportedMediaType, errors.New(formMultipart))
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	if err := r.ParseForm(); err != nil {
		refuseForm(w, r, err)
		return false
	}
	return true
}

// refuseForm answers a form whose reading failed with err: too large, cut off
// (e.g. by the deadline of its body) or garbled.
func refuseForm(w http.ResponseWriter, r *http.Request, err error) {
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		refuse(w, r, http.StatusRequestEntityTooLarge, errors.New(formTooLarge))
		return
	}

	text := formUnreadable
	if _, ok := errors.AsType[net.Error](err); ok || errors.Is(err, io.ErrUnexpectedEOF) {
		text = formIncomplete
	}
	refuse(w, r, http.StatusBadRequest, errors.New(text))
}

// refuseUpload answers an upload whose reading failed with err: one over its
// limit goes to the page that says so, any other failure is refused.
func refuseUpload(w http.ResponseWriter, r *http.Request, body io.Reader, to string, err error) {
	if _, big := errors.AsType[*http.MaxBytesError](err); !big {
		refuseForm(w, r, err)
		return
	}

	// The browser reads no answer before it has sent everything.
	_, _ = io.Copy(io.Discard, body)
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// goOn leads to a page after a form.
func (s *server) goOn(w http.ResponseWriter, r *http.Request, back string, err error) {
	if err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}
