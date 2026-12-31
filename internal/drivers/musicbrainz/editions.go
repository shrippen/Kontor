package musicbrainz

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"

	"kontor/internal/model"
)

// editionsAsked is one page, the most MusicBrainz gives; a group with more
// releases is read so far only.
const editionsAsked = 100

// releaseFacts is the part of a release, looked up or listed, that tells
// editions apart.
type releaseFacts struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	Country   string `json:"country"`
	Date      string `json:"date"`
	Barcode   string `json:"barcode"`
	LabelInfo []struct {
		CatalogNumber string `json:"catalog-number"`
	} `json:"label-info"`
	Media []struct {
		Format     string `json:"format"`
		TrackCount int    `json:"track-count"`
	} `json:"media"`
}

func (r releaseFacts) edition() model.Edition {
	out := model.Edition{ID: r.ID, Title: r.Title, Status: r.Status, Country: r.Country, Date: r.Date, Barcode: r.Barcode}
	for _, label := range r.LabelInfo {
		if label.CatalogNumber != "" {
			out.CatalogNumbers = append(out.CatalogNumbers, label.CatalogNumber)
		}
	}
	for _, medium := range r.Media {
		if video(medium.Format) {
			continue
		}
		out.Tracks += medium.TrackCount
		if medium.Format != "" {
			out.Formats = append(out.Formats, medium.Format)
		}
	}
	return out
}

// Editions lists the releases of a release group.
func (c *Client) Editions(ctx context.Context, groupID string) ([]model.Edition, error) {
	if !model.ValidMBID(groupID) {
		return nil, fmt.Errorf("%w: %q", ErrID, groupID)
	}
	values := url.Values{"release-group": {groupID}, "inc": {"media labels"}, "limit": {strconv.Itoa(editionsAsked)}, "fmt": {"json"}}
	data, err := c.get(ctx, c.base+"/release?"+values.Encode())
	if err != nil {
		return nil, fmt.Errorf("editions of %s: %w", groupID, err)
	}

	var answer struct {
		Releases []releaseFacts `json:"releases"`
	}
	if err := json.Unmarshal(data, &answer); err != nil {
		return nil, fmt.Errorf("read editions of %s: %w", groupID, err)
	}
	out := make([]model.Edition, 0, len(answer.Releases))
	for _, release := range answer.Releases {
		out = append(out, release.edition())
	}
	return out, nil
}

// EditionOf tells a loaded release apart from the others of its group.
func EditionOf(release model.Release) (model.Edition, error) {
	var facts releaseFacts
	if err := json.Unmarshal(release.Source, &facts); err != nil {
		return model.Edition{}, fmt.Errorf("read release %s: %w", release.ID, err)
	}
	return facts.edition(), nil
}
