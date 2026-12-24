// Package audible searches Audible for audiobooks by author and title (G-03).
// It gives the candidates and their ASIN; what there is to know of one comes
// from Audnexus, which only knows books by ASIN.
//
// The search is Audible's own and NOT documented (owner, 23.12.2026). It needs
// no sign-in and may change or close at any time: an answer that does not look
// as expected is an error.
package audible

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/time/rate"

	"kontor/internal/model"
)

const (
	// api is completed by the domain of a shop.
	api  = "https://api.audible."
	path = "/1.0/catalog/products"
	// agent names neither the user nor the program.
	agent = "audiobook-search/1.0"
	// groups: who wrote and reads; title, language, date, length and cover; series.
	groups    = "contributors,media,series"
	coverSize = "500" // the edge in pixels Audible gives unasked
	// results is how many candidates are asked for; at most 50 are allowed.
	results   = 10
	perSecond = 1
	timeout   = 20 * time.Second
	// maxAnswer is the longest answer read, in bytes.
	maxAnswer = 4 << 20
	// podcast marks episodes, which turn up among the books.
	podcast = "Podcast"
)

var (
	errQuery  = errors.New("neither author nor title to search for")
	errRegion = errors.New("no such region at Audible")

	// ErrBusy means Audible wants fewer requests for now.
	ErrBusy = errors.New("too many requests")
	// ErrAnswer means Audible answers in another form than it used to.
	ErrAnswer = errors.New("unexpected answer")
)

// shops are the domains of Audible for model.AudibleShops.
var shops = map[string]string{
	"au": "com.au", "ca": "ca", "de": "de", "es": "es", "fr": "fr",
	"in": "in", "it": "it", "jp": "co.jp", "uk": "co.uk", "us": "com",
}

// Client searches Audible.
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

// Search returns the books the shop of a region finds for an author and a
// title, the best first; one of the two may be empty. A candidate has no ISBN,
// genres or description. Its series come in Audible's order, which does not
// tell the main one, unless Audible names the series of the publication.
func (c *Client) Search(ctx context.Context, author, title, region string) ([]model.Book, error) {
	found, err := c.search(ctx, strings.TrimSpace(author), strings.TrimSpace(title), region)
	if err != nil {
		return nil, fmt.Errorf("audible search %q %q: %w", author, title, err)
	}
	return found, nil
}

func (c *Client) search(ctx context.Context, author, title, region string) ([]model.Book, error) {
	if author == "" && title == "" {
		// Audible would answer with its whole catalogue.
		return nil, errQuery
	}
	shop, ok := shops[region]
	if !ok {
		return nil, errRegion
	}
	query := url.Values{"num_results": {strconv.Itoa(results)}, "response_groups": {groups}}
	if author != "" {
		query.Set("author", author)
	}
	if title != "" {
		query.Set("title", title)
	}
	var a answer
	if err := c.get(ctx, api+shop+path+"?"+query.Encode(), &a); err != nil {
		return nil, err
	}
	return a.books()
}

// get asks for an address and reads the answer into out.
func (c *Client) get(ctx context.Context, address string, out any) error {
	if err := c.limiter.Wait(ctx); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", agent)
	res, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()

	if err := refused(res.StatusCode); err != nil {
		return err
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

// refused says why there is no answer to read, or nil.
func refused(status int) error {
	switch status {
	case http.StatusOK:
		return nil
	case http.StatusTooManyRequests:
		return ErrBusy
	}
	return fmt.Errorf("status %d", status)
}

// answer is the answer of Audible, as far as it is used.
type answer struct {
	Products []product `json:"products"`
}

type product struct {
	ASIN      string   `json:"asin"`
	Kind      string   `json:"content_type"`
	Title     string   `json:"title"`
	Subtitle  string   `json:"subtitle"`
	Authors   []person `json:"authors"`
	Narrators []person `json:"narrators"`
	Series    []struct {
		Title    string `json:"title"`
		Sequence string `json:"sequence"`
	} `json:"series"`
	Main      string            `json:"publication_name"` // of the main series, often missing
	Released  string            `json:"release_date"`     // "2021-05-24"
	Publisher string            `json:"publisher_name"`
	Language  string            `json:"language"`
	Images    map[string]string `json:"product_images"` // by size
	Minutes   int64             `json:"runtime_length_min"`
}

type person struct {
	Name string `json:"name"`
}

// books lists the books of an answer. Entries without ASIN or title cannot be
// chosen and are left out; if that is all of them, the form has changed.
func (a answer) books() ([]model.Book, error) {
	// "products": [] is nothing found; no list at all is another answer.
	if a.Products == nil {
		return nil, fmt.Errorf("%w: no list of products", ErrAnswer)
	}
	out := []model.Book{}
	broken := false
	for _, p := range a.Products {
		if p.Kind == podcast {
			continue
		}
		if p.ASIN == "" || strings.TrimSpace(p.Title) == "" {
			broken = true
			continue
		}
		out = append(out, p.book())
	}
	if broken && len(out) == 0 {
		return nil, fmt.Errorf("%w: products without ASIN or title", ErrAnswer)
	}
	return out, nil
}

func (p product) book() model.Book {
	out := model.Book{
		ASIN: p.ASIN, Title: strings.TrimSpace(p.Title), Subtitle: strings.TrimSpace(p.Subtitle),
		Authors: model.BookAuthors(names(p.Authors)), Narrators: names(p.Narrators), Date: p.Released, Publisher: strings.TrimSpace(p.Publisher),
		Language: p.Language, Cover: p.Images[coverSize], Length: time.Duration(p.Minutes) * time.Minute,
	}
	for _, s := range p.Series {
		if s.Title == "" {
			continue
		}
		series := model.BookSeries{Name: strings.TrimSpace(s.Title), Part: strings.TrimSpace(s.Sequence)}
		if s.Title == p.Main {
			out.Series = slices.Insert(out.Series, 0, series)
			continue
		}
		out.Series = append(out.Series, series)
	}
	return out
}

// names lists people once.
func names(people []person) []string {
	var out []string
	for _, p := range people {
		if n := strings.TrimSpace(p.Name); n != "" && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}
