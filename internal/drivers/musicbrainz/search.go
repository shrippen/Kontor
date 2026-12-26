package musicbrainz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"kontor/internal/model"
)

// searchLimit is how many releases a search returns (E-07).
const searchLimit = 5

// errQuery means a search that tells too little.
var errQuery = errors.New("a search needs the album, and its artist or number of tracks")

// Search finds releases by album, artist and, if known, number of tracks,
// in MusicBrainz' order, best first. Without an artist only those with that
// number of tracks count.
func (c *Client) Search(ctx context.Context, q model.Query) ([]model.Candidate, error) {
	if strings.TrimSpace(q.Album) == "" || strings.TrimSpace(q.Artist) == "" && q.Tracks <= 0 {
		return nil, errQuery
	}

	// Lucene: each name as a phrase, e.g. release:"Fog & Sea". The number
	// of tracks only ranks: a folder with a track missing or a bonus
	// track still finds its release.
	query := "release:" + phrase(q.Album)
	if strings.TrimSpace(q.Artist) != "" {
		query += " AND artist:" + phrase(q.Artist)
	} else {
		query += " AND"
	}
	if q.Tracks > 0 {
		query += " tracks:" + strconv.Itoa(q.Tracks)
	}
	values := url.Values{"query": {query}, "limit": {strconv.Itoa(searchLimit)}, "fmt": {"json"}}
	data, err := c.get(ctx, c.base+"/release?"+values.Encode())
	if err != nil {
		return nil, fmt.Errorf("search %s: %w", query, err)
	}
	return candidates(data)
}

// phrase quotes a name for Lucene: "Ann \"the\" Bo".
func phrase(text string) string {
	text = strings.ReplaceAll(text, `\`, `\\`)
	return `"` + strings.ReplaceAll(text, `"`, `\"`) + `"`
}

// found is the part of a search answer Kontor reads.
type found struct {
	Releases []struct {
		ID           string `json:"id"`
		Score        int    `json:"score"`
		Title        string `json:"title"`
		Date         string `json:"date"`
		Country      string `json:"country"`
		TrackCount   int    `json:"track-count"`
		ArtistCredit []struct {
			Name       string `json:"name"`
			JoinPhrase string `json:"joinphrase"`
		} `json:"artist-credit"`
		LabelInfo []struct {
			CatalogNumber string `json:"catalog-number"`
			Label         struct {
				Name string `json:"name"`
			} `json:"label"`
		} `json:"label-info"`
		Media []struct {
			Format string `json:"format"`
		} `json:"media"`
	} `json:"releases"`
}

func candidates(data []byte) ([]model.Candidate, error) {
	var answer found
	if err := json.Unmarshal(data, &answer); err != nil {
		return nil, fmt.Errorf("read search: %w", err)
	}

	out := make([]model.Candidate, 0, len(answer.Releases))
	for _, r := range answer.Releases {
		c := model.Candidate{ReleaseID: r.ID, Title: r.Title, Country: r.Country, Tracks: r.TrackCount, Score: r.Score}
		for _, credit := range r.ArtistCredit {
			c.Artist += credit.Name + credit.JoinPhrase
		}
		c.Year, _ = strconv.Atoi(r.Date[:min(4, len(r.Date))])
		if len(r.LabelInfo) > 0 {
			c.Label, c.CatalogNumber = r.LabelInfo[0].Label.Name, r.LabelInfo[0].CatalogNumber
		}
		var formats []string
		for _, m := range r.Media {
			if m.Format != "" {
				formats = append(formats, m.Format)
			}
		}
		c.Format = strings.Join(formats, " + ")
		out = append(out, c)
	}
	return out, nil
}
