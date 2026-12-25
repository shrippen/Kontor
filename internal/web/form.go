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

// readForm reads the URL-encoded form of a request, at most limit bytes. Else
// it answers itself and returns false: PostFormValue would read the fields of
// such a form as empty, also those of a multipart one.
func readForm(w http.ResponseWriter, r *http.Request, limit int64) bool {
	if kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); kind == "multipart/form-data" {
		http.Error(w, formMultipart, http.StatusUnsupportedMediaType)
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	if err := r.ParseForm(); err != nil {
		refuseForm(w, err)
		return false
	}
	return true
}

// refuseForm answers a form whose reading failed with err: too large, cut off
// (e.g. by the deadline of its body) or garbled.
func refuseForm(w http.ResponseWriter, err error) {
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		http.Error(w, formTooLarge, http.StatusRequestEntityTooLarge)
		return
	}

	text := formUnreadable
	if _, ok := errors.AsType[net.Error](err); ok || errors.Is(err, io.ErrUnexpectedEOF) {
		text = formIncomplete
	}
	http.Error(w, text, http.StatusBadRequest)
}
