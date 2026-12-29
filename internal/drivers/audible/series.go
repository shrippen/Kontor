package audible

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"kontor/internal/model"
)

// A series is a product of its own whose relationships name its books:
//
//	GET products/<series>?response_groups=relationships ─► ASIN and number
//	GET products?asins=…  (at most 50)                  ─► title, date, …
const (
	// batch is how many products one request may name.
	batch = 50
	// mostVolumes caps the editions of one series; Discworld has 150.
	mostVolumes = 500
	// bookGroups: title, language, date, abridged or not, and series.
	bookGroups = "media,product_attrs,series"
	// noDate is Audible's date for a book without one.
	noDate = "2200-01-01"
	// shopPage is completed by a domain and an ASIN.
	shopPage = "https://www.audible."
	abridged = "abridged"
)

// ErrNoSeries means Audible names no books of such a series.
var ErrNoSeries = errors.New("no such series")

// Books returns the language and series of books of the shelf. Those the shop
// does not know are left out.
func (c *Client) Books(ctx context.Context, asins []string, region string) ([]model.ShopBook, error) {
	found, err := c.allProducts(ctx, asins, region)
	if err != nil {
		return nil, fmt.Errorf("audible series: %w", err)
	}

	var out []model.ShopBook
	for _, p := range found {
		book := model.ShopBook{ASIN: p.ASIN, Language: p.Language}
		for _, s := range p.Series {
			book.Series = append(book.Series, model.ShopSeries{ASIN: s.ASIN, Name: strings.TrimSpace(s.Title), Part: strings.TrimSpace(s.Sequence)})
		}
		out = append(out, book)
	}
	return out, nil
}

// Volumes returns every edition of every book of a series.
func (c *Client) Volumes(ctx context.Context, series, region string) ([]model.ShopVolume, error) {
	out, err := c.volumes(ctx, series, region)
	if err != nil {
		return nil, fmt.Errorf("audible series: %w", err)
	}
	return out, nil
}

func (c *Client) volumes(ctx context.Context, series, region string) ([]model.ShopVolume, error) {
	parts, asins, err := c.children(ctx, series, region)
	if err != nil {
		return nil, err
	}

	found, err := c.allProducts(ctx, asins, region)
	if err != nil {
		return nil, err
	}
	var out []model.ShopVolume
	for _, p := range found {
		out = append(out, p.volume(parts[p.ASIN], region))
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: books without title", ErrAnswer)
	}
	return out, nil
}

// children returns the ASINs of the books of a series and their numbers.
func (c *Client) children(ctx context.Context, series, region string) (map[string]string, []string, error) {
	shop, ok := shops[region]
	if !ok {
		return nil, nil, errRegion
	}
	var a struct {
		Product *struct {
			Relationships []struct {
				ASIN     string `json:"asin"`
				To       string `json:"relationship_to_product"`
				Type     string `json:"relationship_type"`
				Sequence string `json:"sequence"`
			} `json:"relationships"`
		} `json:"product"`
	}
	address := api + shop + path + "/" + url.PathEscape(series) + "?" + url.Values{"response_groups": {"relationships"}}.Encode()
	if err := c.get(ctx, address, &a); err != nil {
		return nil, nil, err
	}
	if a.Product == nil {
		return nil, nil, fmt.Errorf("%w: no product", ErrAnswer)
	}

	parts := map[string]string{}
	var asins []string
	for _, r := range a.Product.Relationships {
		// Others are lists of the shop, not the series.
		if r.Type != "series" || r.To != "child" || r.ASIN == "" || len(asins) == mostVolumes {
			continue
		}
		if _, seen := parts[r.ASIN]; !seen {
			asins = append(asins, r.ASIN)
		}
		parts[r.ASIN] = strings.TrimSpace(r.Sequence)
	}
	if len(asins) == 0 {
		return nil, nil, ErrNoSeries
	}
	return parts, asins, nil
}

// allProducts asks for any number of books, batch by batch.
func (c *Client) allProducts(ctx context.Context, asins []string, region string) ([]product, error) {
	var out []product
	for chunk := range slices.Chunk(asins, batch) {
		found, err := c.products(ctx, chunk, region)
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
	}
	return out, nil
}

// products asks for up to batch books by ASIN. Audible answers an unknown one without a
// title; those are left out.
func (c *Client) products(ctx context.Context, asins []string, region string) ([]product, error) {
	shop, ok := shops[region]
	if !ok {
		return nil, errRegion
	}
	query := url.Values{"asins": {strings.Join(asins, ",")}, "num_results": {strconv.Itoa(batch)}, "response_groups": {bookGroups}}
	var a answer
	if err := c.get(ctx, api+shop+path+"?"+query.Encode(), &a); err != nil {
		return nil, err
	}
	if a.Products == nil {
		return nil, fmt.Errorf("%w: no list of products", ErrAnswer)
	}
	return slices.DeleteFunc(a.Products, func(p product) bool { return p.ASIN == "" || strings.TrimSpace(p.Title) == "" }), nil
}

func (p product) volume(part, region string) model.ShopVolume {
	out := model.ShopVolume{
		ASIN: p.ASIN, Title: strings.TrimSpace(p.Title), Part: part, Language: p.Language, Date: p.Released,
		Abridged: p.Format == abridged, URL: shopPage + shops[region] + "/pd/" + url.PathEscape(p.ASIN),
	}
	if out.Date == noDate {
		out.Date = ""
	}
	return out
}
