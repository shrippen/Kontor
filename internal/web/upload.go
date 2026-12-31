package web

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"kontor/internal/services/change"
	"kontor/internal/services/inbox"
)

const (
	// uploadPath takes the upload; its body has no deadline for the whole.
	uploadPath = "/eingang/hochladen"
	// uploadLimit is the most one upload may hold: a big box in high
	// resolution, and an end for one that never stops.
	uploadLimit = 50 << 30
	// fieldLimit is the most a text field of the form may hold.
	fieldLimit = 4 << 10
	// uploadKey carries what became of the upload back to the page; the
	// texts are inbox.upload.<value>.
	uploadKey  = "hochgeladen"
	uploadLane = "fach" // the lane it went to, of a done one
	// uploadBook stands for the lane of a book; the text is done.book.
	uploadBook = "book"
	uploadDone = "done"
	uploadBig  = "toobig"
)

// uploadWhy names the page's text for each refusal.
var uploadWhy = []struct {
	err error
	why string
}{
	{inbox.ErrReadOnly, "readonly"},
	{inbox.ErrNoLane, "nolane"},
	{inbox.ErrNoName, "noname"},
	{inbox.ErrBadName, "badname"},
	{inbox.ErrNoMusic, "nomusic"},
	{change.ErrOccupied, "taken"},
	{change.ErrUsed, "used"},
	{inbox.ErrNoRoom, "full"},
	{change.ErrInbox, "away"},
	{inbox.ErrOneZIP, "onezip"},
	{inbox.ErrBadZIP, "badzip"},
	{inbox.ErrLockedZIP, "lockedzip"},
	{inbox.ErrBigZIP, "bigzip"},
}

// upload streams the files of the form into a new folder of the inbox
// (E-15) and shows the page with what became of it. The fields library (of
// audiobooks, "" for music), lane and name come before the files, as in the
// page's form.
func (s *server) upload(w http.ResponseWriter, r *http.Request) {
	// Not read, so a browser without the page's script may show a broken
	// connection instead of the text; the script checks before it sends.
	if r.ContentLength > uploadLimit {
		toInbox(w, r, url.Values{uploadKey: {uploadBig}})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, uploadLimit)
	in, err := readUpload(r)
	if err != nil {
		refuseForm(w, r, err)
		return
	}
	first, err := in.next()
	if err != nil && !errors.Is(err, io.EOF) {
		refuseForm(w, r, err)
		return
	}

	// The first file is read only after the fields before it are known.
	started := false
	next := func() (inbox.Upload, error) {
		if !started {
			started = true
			return first, err
		}
		return in.next()
	}
	to := in.lane
	said := url.Values{uploadKey: {uploadDone}, uploadLane: {in.lane}}
	if in.library != "" {
		to = s.Books.InboxFolder(in.library, in.lane)
		said.Set(uploadLane, uploadBook)
		said.Set(artKey, string(artBooks))
	}
	folder, failed := s.Inbox.Take(to, in.name, next)
	if failed != nil {
		why := whyNot(failed)
		if why == "" {
			slog.Error("upload", "folder", folder, "err", failed)
			why = "broken"
		} else {
			// The page does not name the file, the log does.
			slog.Info("upload refused", "folder", folder, "why", failed)
		}
		said.Set(uploadKey, why)
		said.Del(uploadLane)
		// The browser reads no answer before it has sent everything.
		_, _ = io.Copy(io.Discard, r.Body)
	} else {
		slog.Info("upload done", "folder", folder)
	}
	toInbox(w, r, said)
}

func toInbox(w http.ResponseWriter, r *http.Request, query url.Values) {
	http.Redirect(w, r, inboxPath+"?"+query.Encode(), http.StatusSeeOther)
}

func whyNot(err error) string {
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return uploadBig
	}
	for _, known := range uploadWhy {
		if errors.Is(err, known.err) {
			return known.why
		}
	}
	return ""
}

// uploadForm reads the parts of the form in their order.
type uploadForm struct {
	form *multipart.Reader
	body *tail
	end  []byte // the mark that closes the form
	// The fields before the files.
	library, lane, name string
}

func readUpload(r *http.Request) (*uploadForm, error) {
	_, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil {
		return nil, err
	}
	body := &tail{from: r.Body}
	r.Body = body
	form, err := r.MultipartReader()
	if err != nil {
		return nil, err
	}
	return &uploadForm{form: form, body: body, end: []byte("--" + params["boundary"] + "--")}, nil
}

// tail passes a body on and remembers how it ended.
type tail struct {
	from io.ReadCloser
	last []byte
}

// tailSize holds the mark at the end, at most 74 bytes, and a line end.
const tailSize = 256

func (t *tail) Read(p []byte) (int, error) {
	n, err := t.from.Read(p)
	t.last = append(t.last, p[max(0, n-tailSize):n]...)
	t.last = t.last[max(0, len(t.last)-tailSize):]
	return n, err
}

func (t *tail) Close() error { return t.from.Close() }

// ended returns io.EOF when the form is complete. The multipart reader
// says io.EOF also where the form stops in the head of a file.
func (f *uploadForm) ended() error {
	if _, err := io.Copy(io.Discard, f.body); err != nil {
		return err
	}
	if !bytes.Contains(f.body.last, f.end) {
		return io.ErrUnexpectedEOF
	}
	return io.EOF
}

// next returns the next file and notes the text fields before it. io.EOF
// comes only where the form ends as it should, not where it broke off.
func (f *uploadForm) next() (inbox.Upload, error) {
	for {
		part, err := f.form.NextRawPart()
		if errors.Is(err, io.EOF) {
			return inbox.Upload{}, f.ended()
		}
		if err != nil {
			return inbox.Upload{}, err
		}
		if file, ok := fileOf(part.Header.Get("Content-Disposition")); ok {
			if file == "" {
				continue // a file field left empty
			}
			return inbox.Upload{Path: file, Data: part}, nil
		}

		text, err := io.ReadAll(io.LimitReader(part, fieldLimit))
		if err != nil {
			return inbox.Upload{}, err
		}
		switch part.FormName() {
		case "library":
			f.library = string(text)
		case "lane":
			f.lane = string(text)
		case "name":
			f.name = string(text)
		}
	}
}

// fileOf reads the name of a file as browsers write it: a quote is %22,
// all else, a backslash too, stands for itself. FileName() would drop the
// folders, which tell CD1/01 from CD2/01, and mime takes backslashes out.
func fileOf(disposition string) (string, bool) {
	_, rest, ok := strings.Cut(disposition, `; filename="`)
	if !ok {
		return "", false
	}
	return strings.ReplaceAll(strings.TrimSuffix(rest, `"`), "%22", `"`), true
}

// lanesSlow are the lanes where an upload shows late; the page says so.
var lanesSlow = []string{"bootleg", "prepare"}

// uploadSaid is what the page says of the upload before it, or "".
func uploadSaid(r *http.Request) string {
	why, lane := r.URL.Query().Get(uploadKey), r.URL.Query().Get(uploadLane)
	if why == uploadDone && (slices.Contains(lanesSlow, lane) || lane == uploadBook) {
		return why + "." + lane
	}
	if why == uploadDone || why == uploadBig || why == "broken" {
		return why
	}
	for _, known := range uploadWhy {
		if known.why == why {
			return why
		}
	}
	return ""
}
