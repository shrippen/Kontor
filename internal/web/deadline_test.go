package web

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const (
	// shortWait stands in for bodyTimeout; slow is well past it.
	shortWait = 250 * time.Millisecond
	slow      = 3 * shortWait
	// failsafe ends a test whose connection is never cut.
	failsafe = 5 * time.Second
)

func limited(t *testing.T, next http.HandlerFunc) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(limitBody(next, shortWait))
	t.Cleanup(server.Close)
	return server
}

func dial(t *testing.T, server *httptest.Server) net.Conn {
	t.Helper()
	conn, err := net.Dial("tcp", server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(failsafe)); err != nil {
		t.Fatal(err)
	}
	return conn
}

// A body that stops after one byte is cut off: read by the page (sign-in),
// left to the server (no sign-in) or of an upload.
func TestBodyHangs(t *testing.T) {
	read := func(w http.ResponseWriter, r *http.Request) { r.PostFormValue("passwort") }
	unread := func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, signInPath, http.StatusSeeOther) }
	upload := func(w http.ResponseWriter, r *http.Request) { _, _ = io.Copy(io.Discard, r.Body) }
	for _, c := range []struct {
		name, path string
		page       http.HandlerFunc
	}{
		{"read", signInPath, read},
		{"unread", "/eingang/quelle", unread},
		{"upload", uploadPath, upload},
	} {
		t.Run(c.name, func(t *testing.T) {
			conn := dial(t, limited(t, c.page))
			fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: x\r\nContent-Type: application/x-www-form-urlencoded\r\nContent-Length: 100\r\n\r\np", c.path)
			if _, err := io.ReadAll(conn); timedOut(err) {
				t.Errorf("still open: %v", err)
			}
		})
	}
}

// timedOut says the failsafe ran out, so the server kept the connection.
func timedOut(err error) bool {
	e, ok := errors.AsType[net.Error](err)
	return ok && e.Timeout()
}

// A page may answer long after the deadline of its body: the request is not
// canceled and the answer arrives.
func TestAnswerSlow(t *testing.T) {
	server := limited(t, func(w http.ResponseWriter, r *http.Request) {
		r.PostFormValue("a")
		select {
		case <-r.Context().Done():
			io.WriteString(w, "canceled")
		case <-time.After(slow):
			io.WriteString(w, "done")
		}
	})
	for _, body := range []string{"a=1", ""} {
		resp, err := server.Client().Post(server.URL, "application/x-www-form-urlencoded", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(got) != "done" || err != nil {
			t.Errorf("body %q: %q %v", body, got, err)
		}
	}
}

// An upload takes longer than the deadline, as long as it goes on; neither
// the work between two reads nor a read after the end counts against it.
func TestUploadSlow(t *testing.T) {
	for name, path := range map[string]string{
		"music":    uploadPath,
		"cover":    actionURL(coverPageURL("Ann/Fog & Sea"), "hochladen"),
		"portrait": actionURL(portraitURL("artist"), "hochladen"),
	} {
		t.Run(name, func(t *testing.T) { uploadSlowly(t, path) })
	}
}

func uploadSlowly(t *testing.T, path string) {
	t.Helper()
	const chunks, chunk = 10, "music"
	server := limited(t, func(w http.ResponseWriter, r *http.Request) {
		first := make([]byte, len(chunk))
		_, errFirst := io.ReadFull(r.Body, first)
		time.Sleep(slow) // a disk that spins up

		n, err := io.Copy(io.Discard, r.Body)
		_, _ = io.Copy(io.Discard, r.Body) // as uploadForm.ended does
		select {
		case <-r.Context().Done():
			io.WriteString(w, "canceled")
		case <-time.After(slow):
			fmt.Fprint(w, int(n)+len(first), errors.Join(errFirst, err))
		}
	})

	// With the length known, as browsers send it, and without.
	for _, length := range []int64{chunks * int64(len(chunk)), -1} {
		body, send := io.Pipe()
		go func() {
			for range chunks {
				time.Sleep(shortWait / 5)
				if _, err := io.WriteString(send, chunk); err != nil {
					return
				}
			}
			send.Close()
		}()
		req, err := http.NewRequest(http.MethodPost, server.URL+path, body)
		if err != nil {
			t.Fatal(err)
		}
		req.ContentLength = length
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatalf("length %d: %v", length, err)
		}
		got, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if want := fmt.Sprint(chunks*len(chunk), nil); string(got) != want || err != nil {
			t.Errorf("length %d: %q %v, want %q", length, got, err, want)
		}
	}
}

// The deadline of one request does not reach into the next on the same
// connection.
func TestBodyNext(t *testing.T) {
	conn := dial(t, limited(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, r.PostFormValue("a")) }))
	answers := bufio.NewReader(conn)
	for i := range 3 {
		fmt.Fprint(conn, "POST / HTTP/1.1\r\nHost: x\r\nContent-Type: application/x-www-form-urlencoded\r\nContent-Length: 3\r\n\r\n")
		time.Sleep(shortWait / 5) // the body comes after the head
		fmt.Fprint(conn, "a=1")
		resp, err := http.ReadResponse(answers, nil)
		if err != nil {
			t.Fatalf("request %d: %v", i, err)
		}
		got, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(got) != "1" || err != nil {
			t.Errorf("request %d: %q %v", i, got, err)
		}
		time.Sleep(slow)
	}
}

// deadlines records the read deadlines set on a connection.
type deadlines struct {
	*httptest.ResponseRecorder
	set []time.Time
}

func (d *deadlines) SetReadDeadline(t time.Time) error {
	d.set = append(d.set, t)
	return nil
}

// The pages the program serves are behind the deadline.
func TestBodyLimited(t *testing.T) {
	out := &deadlines{ResponseRecorder: httptest.NewRecorder()}
	before := time.Now()
	Handler(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, Runs{}).ServeHTTP(out, httptest.NewRequest(http.MethodPost, HealthPath, strings.NewReader("x")))
	if len(out.set) != 1 || out.set[0].Before(before.Add(bodyTimeout)) {
		t.Errorf("deadlines %v", out.set)
	}
}

// A form that stops halfway is answered in fixed words: the error of reading
// it names the addresses of the connection.
func TestFormHangs(t *testing.T) {
	const urlencoded, parts = "application/x-www-form-urlencoded", "multipart/form-data; boundary=x"
	pages := &server{}
	for _, c := range []struct {
		name, path, kind string
		page             http.HandlerFunc
	}{
		{"sign-in", signInPath, urlencoded, pages.signIn},
		{"book", arrivalPath + "/speichern", urlencoded, pages.saveBook},
		{"folders", "/eingang/vorschau-alle", urlencoded, pages.previewAll},
		{"rules", rulesPath, urlencoded, pages.tryRules},
		{"upload", uploadPath, parts, pages.upload},
	} {
		t.Run(c.name, func(t *testing.T) {
			conn := dial(t, limited(t, c.page))
			fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: x\r\nContent-Type: %s\r\nContent-Length: 100\r\n\r\n--x\r\n", c.path, c.kind)
			resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
			if err != nil {
				t.Fatal(err)
			}
			got, err := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest || string(got) != "the form did not arrive whole\n" || err != nil {
				t.Errorf("%d %q %v", resp.StatusCode, got, err)
			}
		})
	}
}
