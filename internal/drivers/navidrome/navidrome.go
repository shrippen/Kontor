// Package navidrome asks a Navidrome server to read changed folders and for
// the favourites and plays of its user, over its Subsonic API. No error of this package holds the request, the token
// or a text the server sent.
package navidrome

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"kontor/internal/model"
)

const (
	apiVersion = "1.16.1"
	clientName = "kontor"

	timeout      = 30 * time.Second
	maxAnswer    = 32 << 20 // some thousand favourites with all their fields
	maxRedirects = 10

	statusOK = "ok"

	// Subsonic's error codes. 0 is any error inside the server.
	codeGeneric      = 0
	codeLogin        = 40
	codeNotAllowed   = 50
	codeNoSuchObject = 70
)

// ErrRefused means asking again cannot help: wrong login, no admin, no such
// library, a redirect that is not followed.
var ErrRefused = errors.New("refused by Navidrome")

var (
	errRedirect = fmt.Errorf("%w: redirected to another host, from https to http or without the form; put the final address into kontor.yaml", ErrRefused)
	errFailed   = errors.New("the request failed")
	errAnswer   = errors.New("the answer is not Subsonic JSON")
)

// Client asks one Navidrome server.
type Client struct {
	base     string
	user     string
	password string
	library  int
	http     *http.Client
}

// New returns a client. library is Navidrome's number of the music library;
// user must be an admin there.
func New(address, user, password string, library int) *Client {
	return &Client{
		base:     strings.TrimSuffix(address, "/"),
		user:     user,
		password: password,
		library:  library,
		http:     &http.Client{Timeout: timeout, CheckRedirect: checkRedirect},
	}
}

// Scanning says whether a scan runs: Navidrome drops a request made then.
func (c *Client) Scanning(ctx context.Context) (bool, error) {
	answer, err := c.ask(ctx, "getScanStatus", url.Values{})
	return answer.ScanStatus.Scanning, err
}

// StartScan asks for a quick scan of folders, relative to the library and
// with all below them; none means everything.
func (c *Client) StartScan(ctx context.Context, folders []string) error {
	form := url.Values{}
	for _, folder := range folders {
		form.Add("target", strconv.Itoa(c.library)+":"+folder) // e.g. 1:Artist/Album
	}
	_, err := c.ask(ctx, "startScan", form)
	return err
}

// Favourites returns the artists the user marked, and those of the albums
// they marked. The ID is MusicBrainz', "" if the files lack it.
func (c *Client) Favourites(ctx context.Context) ([]model.Artist, error) {
	answer, err := c.ask(ctx, "getStarred2", url.Values{})
	if err != nil {
		return nil, err
	}
	var out []model.Artist
	for _, artist := range answer.Starred.Artists {
		out = append(out, model.Artist{ID: artist.MusicBrainzID, Name: artist.Name})
	}
	for _, album := range answer.Starred.Albums {
		out = append(out, model.Artist{Name: album.Artist})
	}
	return out, nil
}

type response struct {
	Status string `json:"status"`
	Error  struct {
		Code int `json:"code"`
	} `json:"error"`
	ScanStatus struct {
		Scanning bool `json:"scanning"`
	} `json:"scanStatus"`
	Starred struct {
		Artists []struct {
			Name          string `json:"name"`
			MusicBrainzID string `json:"musicBrainzId"`
		} `json:"artist"`
		Albums []struct {
			Artist string `json:"artist"`
		} `json:"album"`
	} `json:"starred2"`
	AlbumList struct {
		Albums []struct {
			Artist    string `json:"artist"`
			PlayCount int    `json:"playCount"`
		} `json:"album"`
	} `json:"albumList2"`
}

// ask posts one call. Login and targets go in the body: a long list of
// folders does not fit an address, and the token stays out of the logs of
// a proxy.
func (c *Client) ask(ctx context.Context, method string, form url.Values) (response, error) {
	answer, err := c.post(ctx, method, form)
	if err != nil {
		return response{}, fmt.Errorf("navidrome %s: %w", method, err)
	}
	return answer, nil
}

func (c *Client) post(ctx context.Context, method string, form url.Values) (response, error) {
	// The token is md5(password+salt), a new salt each time.
	salt := rand.Text()
	token := md5.Sum([]byte(c.password + salt))
	form.Set("u", c.user)
	form.Set("t", hex.EncodeToString(token[:]))
	form.Set("s", salt)
	form.Set("v", apiVersion)
	form.Set("c", clientName)
	form.Set("f", "json")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/rest/"+method, strings.NewReader(form.Encode()))
	if err != nil {
		return response{}, errFailed
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.http.Do(req)
	if err != nil {
		return response{}, cause(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return response{}, fmt.Errorf("answered %d", resp.StatusCode)
	}
	return read(resp.Body)
}

// read takes the answer apart; Subsonic reports its errors with status 200.
func read(body io.Reader) (response, error) {
	var answer struct {
		Response response `json:"subsonic-response"`
	}
	if err := json.NewDecoder(io.LimitReader(body, maxAnswer)).Decode(&answer); err != nil {
		return response{}, errAnswer
	}
	found := answer.Response
	if found.Status == statusOK {
		return found, nil
	}
	if found.Status == "" {
		return response{}, errAnswer
	}
	return response{}, failure(found.Error.Code)
}

// failure says what a code means; the server's own text is not repeated.
func failure(code int) error {
	switch code {
	case codeGeneric:
		return errors.New("error inside Navidrome")
	case codeLogin:
		return fmt.Errorf("%w: wrong user or password", ErrRefused)
	case codeNotAllowed:
		return fmt.Errorf("%w: the user is no admin", ErrRefused)
	case codeNoSuchObject:
		return fmt.Errorf("%w: the user has no library with the number in navidrome_library", ErrRefused)
	}
	return fmt.Errorf("%w: error code %d", ErrRefused, code)
}

// checkRedirect follows only on the same host, never down to http, and only
// if the form goes along (307, 308).
func checkRedirect(next *http.Request, via []*http.Request) error {
	first := via[0]
	downgrade := first.URL.Scheme == "https" && next.URL.Scheme != "https"
	if next.URL.Host != first.URL.Host || downgrade || next.Method != first.Method || len(via) >= maxRedirects {
		return errRedirect
	}
	return nil
}

// cause keeps of a failed request only what cannot repeat it: net/http's
// errors name the address, and a broken answer may quote what was sent.
func cause(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}

	var opErr *net.OpError
	var badCert *tls.CertificateVerificationError
	var netErr net.Error
	switch {
	case errors.Is(err, errRedirect):
		return errRedirect
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.As(err, &badCert):
		return badCert
	case errors.As(err, &opErr):
		return opErr
	case errors.As(err, &netErr) && netErr.Timeout():
		return context.DeadlineExceeded
	}
	return errFailed
}
