// Package audnexus asks Audnexus for what Audible knows of an audiobook
// (G-03), https://audnex.us.
package audnexus

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/time/rate"

	"kontor/internal/model"
)

const (
	api = "https://api.audnex.us/books/"
	// agent names the program, not its user.
	agent     = "Kontor/1.0"
	perSecond = 1
	timeout   = 20 * time.Second
	// maxAnswer is the longest answer read, in bytes.
	maxAnswer = 4 << 20
	dayLength = len("2006-01-02")
	genre     = "genre" // the others are tags such as "Suspense"
)

var (
	// errASIN means a text is not the number of a book at Audible.
	errASIN = errors.New("not an ASIN (ten letters and digits)")
	// errRegion means Audible has no shop there.
	errRegion = errors.New("no such region at Audible")
	// ErrUnknown means the shop of the region does not have the book; that of
	// another may.
	ErrUnknown = errors.New("not in the Audible shop of this region")

	// ErrBusy means Audnexus wants fewer requests for now.
	ErrBusy = errors.New("too many requests")
	// ErrAnswer means Audnexus answers in another form than it used to.
	ErrAnswer = errors.New("unexpected answer")
)

// asinForm fits "B08G9PRS1K" and, for older books, an ISBN: "383715565X".
var asinForm = regexp.MustCompile(`^[0-9A-Z]{10}$`)

// Client asks Audnexus.
type Client struct {
	client  *http.Client
	limiter *rate.Limiter
}

// New returns a client. A nil http is a plain one with a timeout.
func New(client *http.Client) *Client {
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	return &Client{client: client, limiter: rate.NewLimiter(rate.Limit(perSecond), 1)}
}

// Book returns what the shop of a region says of a book.
func (c *Client) Book(ctx context.Context, asin, region string) (model.Book, error) {
	var b book
	if err := c.get(ctx, asin, "", region, &b); err != nil {
		return model.Book{}, fmt.Errorf("audnexus book %q: %w", asin, err)
	}
	return b.book(), nil
}

// Chapters returns the chapters of a book and the length of the sound they
// are for: files of another length need chapters of their own. There are none
// when Audible itself only guesses.
func (c *Client) Chapters(ctx context.Context, asin, region string) ([]model.Chapter, time.Duration, error) {
	var a struct {
		Accurate bool  `json:"isAccurate"`
		Length   int64 `json:"runtimeLengthMs"`
		Chapters []struct {
			Start int64  `json:"startOffsetMs"`
			Title string `json:"title"`
		} `json:"chapters"`
	}
	if err := c.get(ctx, asin, "/chapters", region, &a); err != nil {
		return nil, 0, fmt.Errorf("audnexus chapters %q: %w", asin, err)
	}
	if !a.Accurate {
		return nil, 0, nil
	}
	var out []model.Chapter
	for _, chapter := range a.Chapters {
		out = append(out, model.Chapter{Start: time.Duration(chapter.Start) * time.Millisecond, Title: strings.TrimSpace(chapter.Title)})
	}
	return out, time.Duration(a.Length) * time.Millisecond, nil
}

// get asks for a book, or what is below it, and reads the answer into out.
func (c *Client) get(ctx context.Context, asin, below, region string, out any) error {
	if !asinForm.MatchString(asin) {
		return errASIN
	}
	if !slices.Contains(model.AudibleShops, region) {
		return errRegion
	}
	if err := c.limiter.Wait(ctx); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, api+asin+below+"?"+url.Values{"region": {region}}.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", agent)
	res, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()

	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return ErrUnknown
	case http.StatusTooManyRequests:
		return ErrBusy
	default:
		return fmt.Errorf("status %d", res.StatusCode)
	}
	// An answer that breaks off is not one of another form.
	data, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer))
	if err != nil {
		return err
	}
	if err := json.NewDecoder(bytes.NewReader(data)).Decode(out); err != nil {
		return fmt.Errorf("%w: %w", ErrAnswer, err)
	}
	return nil
}

// book is the answer of Audnexus, as far as it is used.
type book struct {
	ASIN      string  `json:"asin"`
	Title     string  `json:"title"`
	Subtitle  string  `json:"subtitle"`
	Authors   []name  `json:"authors"`
	Narrators []name  `json:"narrators"`
	Primary   *series `json:"seriesPrimary"`
	Secondary *series `json:"seriesSecondary"`
	Released  string  `json:"releaseDate"` // "2021-05-24T00:00:00.000Z"
	Publisher string  `json:"publisherName"`
	Language  string  `json:"language"`
	Genres    []struct {
		Name string `json:"name"`
		Type string `json:"type"`
	} `json:"genres"`
	ISBN    string `json:"isbn"`
	Summary string `json:"summary"` // HTML
	Image   string `json:"image"`
	Minutes int64  `json:"runtimeLengthMin"`
}

type name struct {
	Name string `json:"name"`
}

type series struct {
	Name     string `json:"name"`
	Position string `json:"position"`
}

func (b book) book() model.Book {
	out := model.Book{
		ASIN: b.ASIN, Title: strings.TrimSpace(b.Title), Subtitle: strings.TrimSpace(b.Subtitle),
		Authors: model.BookAuthors(names(b.Authors)), Narrators: names(b.Narrators), Publisher: strings.TrimSpace(b.Publisher),
		Language: b.Language, ISBN: b.ISBN, Description: plain(b.Summary), Cover: b.Image, Length: time.Duration(b.Minutes) * time.Minute,
	}
	if len(b.Released) >= dayLength {
		out.Date = b.Released[:dayLength]
	}
	for _, s := range []*series{b.Primary, b.Secondary} {
		if s != nil && s.Name != "" {
			out.Series = append(out.Series, model.BookSeries{Name: strings.TrimSpace(s.Name), Part: strings.TrimSpace(s.Position)})
		}
	}
	for _, g := range b.Genres {
		if g.Type == genre {
			out.Genres = append(out.Genres, g.Name)
		}
	}
	return out
}

// names lists people once: Audible repeats some.
func names(people []name) []string {
	var out []string
	for _, p := range people {
		if n := strings.TrimSpace(p.Name); n != "" && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

var (
	paragraph = regexp.MustCompile(`(?i)</?(p|li|ul|ol|div|h[1-6]|br)(\s[^>]*)?/?>`)
	markup    = regexp.MustCompile(`<[^>]*>`)
	blanks    = regexp.MustCompile(`[ \t\x{a0}]+`)
)

// plain turns the HTML of a description into text with an empty line between
// its paragraphs: "<p>A <b>B</b></p><p>C &amp; D</p>" is "A B", "", "C & D".
func plain(text string) string {
	text = paragraph.ReplaceAllString(strings.ReplaceAll(text, "\n", " "), "\n")
	text = html.UnescapeString(markup.ReplaceAllString(text, ""))
	var out []string
	for line := range strings.SplitSeq(text, "\n") {
		if line = strings.TrimSpace(blanks.ReplaceAllString(line, " ")); line != "" {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n\n")
}
