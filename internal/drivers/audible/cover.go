package audible

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png" // Amazon has both
	"io"
	"net/http"
	"net/url"
	"slices"
)

const (
	maxPicture = 10 << 20 // bytes
	maxSide    = 5000     // pixels
	redirects  = 3
)

// pictureHosts are Amazon's hosts for pictures. An address comes out of an
// answer: any other host could be one of the owner's own network.
var pictureHosts = []string{
	"m.media-amazon.com",
	"images-na.ssl-images-amazon.com", "images-eu.ssl-images-amazon.com", "images-fe.ssl-images-amazon.com",
}

// ErrPicture means an address leads elsewhere than to a picture of Amazon, or
// to one that is no cover: too big, or neither JPEG nor PNG.
var ErrPicture = errors.New("no picture that can be a cover")

// Cover loads the picture at an address Audible or Audnexus names.
func (c *Client) Cover(ctx context.Context, address string) ([]byte, error) {
	data, err := c.picture(ctx, address)
	if err != nil {
		return nil, fmt.Errorf("audible cover %q: %w", address, err)
	}
	return data, nil
}

func (c *Client) picture(ctx context.Context, address string) ([]byte, error) {
	at, err := url.Parse(address)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPicture, err)
	}
	if err := fromAmazon(at); err != nil {
		return nil, err
	}
	if err := c.limiter.Wait(ctx); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, at.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", agent)
	client := *c.client
	client.CheckRedirect = func(next *http.Request, before []*http.Request) error {
		if len(before) > redirects {
			return fmt.Errorf("%w: too many redirects", ErrPicture)
		}
		if err := fromAmazon(next.URL); err != nil {
			return err
		}
		return c.limiter.Wait(ctx) // a request like any other
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if err := refused(res.StatusCode); err != nil {
		return nil, err
	}

	data, err := io.ReadAll(io.LimitReader(res.Body, maxPicture+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxPicture {
		return nil, fmt.Errorf("%w: more than %d bytes", ErrPicture, maxPicture)
	}
	// The head tells the size before anybody decodes the rest.
	size, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPicture, err)
	}
	if format != "jpeg" && format != "png" {
		return nil, fmt.Errorf("%w: %s", ErrPicture, format)
	}
	if min(size.Width, size.Height) < 1 || max(size.Width, size.Height) > maxSide {
		return nil, fmt.Errorf("%w: %d × %d pixels", ErrPicture, size.Width, size.Height)
	}
	return data, nil
}

func fromAmazon(at *url.URL) error {
	// Host has the port, if one is named: none is.
	if at.Scheme != "https" || at.User != nil || !slices.Contains(pictureHosts, at.Host) {
		return fmt.Errorf("%w: from %s://%s", ErrPicture, at.Scheme, at.Host)
	}
	return nil
}
