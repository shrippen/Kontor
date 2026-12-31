package coverart

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"kontor/internal/drivers/outside"
	"kontor/internal/model"

	"golang.org/x/time/rate"
)

// maxAnswer is the most a listing may be.
const maxAnswer = 1 << 20

// What the Cover Art Archive lists pictures of.
const (
	Release      = "release"
	ReleaseGroup = "release-group"
)

// typeMedium is the archive's type for the picture of a disc.
const typeMedium = "Medium"

// Image is one picture the Cover Art Archive lists.
type Image struct {
	Address       string // of 1200 pixels, where the archive has that size
	Front, Medium bool
	Comment       string // of who uploaded it, e.g. "CD 2"
}

// List names the pictures of a release or release group, by its ID. None,
// also because there is none, is no error.
//
// The fields are those wrtag reads (musicbrainz/coverartarchive.go).
func (c *Client) List(ctx context.Context, kind, id string) ([]Image, error) {
	ctx, cancel := context.WithTimeout(ctx, c.deadline)
	defer cancel()

	var found struct {
		Images []struct {
			Front      bool     `json:"front"`
			Image      string   `json:"image"`
			Types      []string `json:"types"`
			Comment    string   `json:"comment"`
			Thumbnails struct {
				Huge  string `json:"1200"`
				Large string `json:"large"`
			} `json:"thumbnails"`
		} `json:"images"`
	}
	err := c.answer(ctx, c.archive, archive+kind+"/"+url.PathEscape(id), &found)
	if errors.Is(err, errAbsent) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("pictures of %s %s: %w", kind, id, err)
	}

	var out []Image
	for _, one := range found.Images {
		address := one.Thumbnails.Huge
		if address == "" {
			address = one.Thumbnails.Large
		}
		if address == "" {
			address = one.Image
		}
		image := Image{Address: secured(address), Front: one.Front, Comment: one.Comment}
		for _, kind := range one.Types {
			image.Medium = image.Medium || kind == typeMedium
		}
		out = append(out, image)
	}
	return out, nil
}

// secured asks by https what the archive names by http.
func secured(address string) string {
	if rest, ok := strings.CutPrefix(address, "http://"); ok {
		return "https://" + rest
	}
	return address
}

// Load loads a picture List named. Only the archive is asked.
func (c *Client) Load(ctx context.Context, address string) ([]byte, error) {
	return c.within(ctx, c.archive, address)
}

// Deezer's API and the hosts of its pictures. Neither is checked against the
// real service: the address and the fields are its public documentation as
// remembered; anything else in an answer is refused.
const (
	deezerHost  = "api.deezer.com"
	deezerISRC  = "https://" + deezerHost + "/track/isrc:"
	deezerNone  = 800 // error code: no data
	deezerQuota = 4   // error code: too many requests
)

var deezerPictureHosts = []string{"cdn-images.dzcdn.net", "e-cdns-images.dzcdn.net", "cdns-images.dzcdn.net"}

var isrcFormat = regexp.MustCompile(`^[A-Z]{2}[A-Z0-9]{3}[0-9]{7}$`)

// Album is what Deezer has of the album of a track.
type Album struct {
	Title string
	Cover string // address of its largest cover, "" for none
}

// ErrISRC means a text is no ISRC.
var ErrISRC = errors.New("no ISRC")

// DeezerPace is the limit of the requests to Deezer's API, to be shared.
func (c *Client) DeezerPace() *rate.Limiter { return c.deezerAPI.limiter }

// Deezer finds the album of the track with this ISRC (C-03). The zero Album
// without an error means Deezer knows none.
func (c *Client) Deezer(ctx context.Context, isrc string) (Album, error) {
	if !isrcFormat.MatchString(isrc) {
		return Album{}, fmt.Errorf("%w: %q", ErrISRC, isrc)
	}
	ctx, cancel := context.WithTimeout(ctx, c.deadline)
	defer cancel()

	var found struct {
		Album struct {
			ID    json.Number `json:"id"`
			Title string      `json:"title"`
			Cover string      `json:"cover_xl"`
		} `json:"album"`
		Error *struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	if err := c.answer(ctx, c.deezerAPI, deezerISRC+isrc, &found); err != nil {
		return Album{}, fmt.Errorf("deezer %s: %w", isrc, err)
	}
	switch {
	case found.Error == nil:
	case found.Error.Code == deezerNone:
		return Album{}, nil
	case found.Error.Code == deezerQuota:
		return Album{}, model.ErrTooMany
	default:
		return Album{}, fmt.Errorf("deezer %s: error %d", isrc, found.Error.Code)
	}
	if found.Album.ID == "" {
		return Album{}, fmt.Errorf("deezer %s: an answer without an album", isrc)
	}
	return Album{Title: found.Album.Title, Cover: found.Album.Cover}, nil
}

// LoadDeezer loads the cover Deezer named. Only its picture hosts are asked.
func (c *Client) LoadDeezer(ctx context.Context, address string) ([]byte, error) {
	return c.within(ctx, c.deezerPics, address)
}

func (c *Client) within(ctx context.Context, from source, address string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, c.deadline)
	defer cancel()
	data, err := c.picture(ctx, from, address)
	if err != nil {
		return nil, fmt.Errorf("cover %q: %w", address, err)
	}
	return data, nil
}

// answer reads the JSON a source has at an address.
func (c *Client) answer(ctx context.Context, from source, address string, into any) error {
	at, err := url.Parse(address)
	if err != nil {
		return err
	}
	res, err := c.get(ctx, from, at)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return refused(res.StatusCode)
	}
	data, err := outside.Read(res.Body, maxAnswer)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, into)
}
