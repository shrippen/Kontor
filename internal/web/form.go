package web

import "net/http"

// readForm reads the form of a request, at most limit bytes. One that does not
// arrive whole, e.g. cut off by the deadline of its body, is answered with that
// error, and false: PostFormValue would read its fields as empty.
func readForm(w http.ResponseWriter, r *http.Request, limit int64) bool {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return false
	}
	return true
}
