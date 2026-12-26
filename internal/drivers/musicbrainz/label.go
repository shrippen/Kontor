package musicbrainz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// Labels finds labels by name or alias, best first.
func (c *Client) Labels(ctx context.Context, name string) ([]model.Artist, error) {
	if strings.TrimSpace(name) == "" {
		return nil, errName
	}
	return c.named(ctx, "label", phrase(name))
}

// Series finds series of release groups or of releases by name, best first.
// MusicBrainz also has series of works or events, which hold no releases.
func (c *Client) Series(ctx context.Context, name string) ([]model.Artist, error) {
	if strings.TrimSpace(name) == "" {
		return nil, errName
	}
	return c.named(ctx, "series", phrase(name)+` AND (type:"Release group series" OR type:"Release series")`)
}

// named searches one kind of entity ("label", "series").
func (c *Client) named(ctx context.Context, kind, query string) ([]model.Artist, error) {
	values := url.Values{"query": {query}, "limit": {strconv.Itoa(artistLimit)}, "fmt": {"json"}}
	data, err := c.get(ctx, c.base+"/"+kind+"?"+values.Encode())
	if err != nil {
		return nil, fmt.Errorf("search %s: %w", kind, err)
	}

	type entity struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Comment string `json:"disambiguation"`
		Country string `json:"country"`
		Score   int    `json:"score"`
	}
	var answer struct {
		Labels []entity `json:"labels"`
		Series []entity `json:"series"`
	}
	if err := json.Unmarshal(data, &answer); err != nil {
		return nil, fmt.Errorf("read %s search: %w", kind, err)
	}

	var out []model.Artist
	for _, e := range slices.Concat(answer.Labels, answer.Series) {
		out = append(out, model.Artist{ID: e.ID, Name: e.Name, Comment: e.Comment, Country: e.Country, Score: e.Score})
	}
	return out, nil
}

// credit is one of the names a release is by, with what follows it.
type credit struct {
	Name   string `json:"name"`
	Join   string `json:"joinphrase"`
	Artist struct {
		ID string `json:"id"`
	} `json:"artist"`
}

func joined(credits []credit) string {
	var out strings.Builder
	for _, c := range credits {
		out.WriteString(c.Name + c.Join)
	}
	return out.String()
}

// SeriesGroups lists the release groups of a series: those it holds and,
// of a series of single releases, those of its releases. Of more releases
// than maxPages pages the first come with ErrCut.
func (c *Client) SeriesGroups(ctx context.Context, id string) ([]model.ReleaseGroup, error) {
	if !idFormat.MatchString(id) {
		return nil, fmt.Errorf("%w: %q", ErrID, id)
	}
	values := url.Values{"inc": {"release-group-rels release-rels artist-credits"}, "fmt": {"json"}}
	data, err := c.get(ctx, c.base+"/series/"+id+"?"+values.Encode())
	if err != nil {
		return nil, fmt.Errorf("series %s: %w", id, err)
	}

	var answer struct {
		Relations []struct {
			Release struct {
				ID string `json:"id"`
			} `json:"release"`
			Group struct {
				ID        string   `json:"id"`
				Title     string   `json:"title"`
				Type      string   `json:"primary-type"`
				Secondary []string `json:"secondary-types"`
				FirstDate string   `json:"first-release-date"`
				Comment   string   `json:"disambiguation"`
				Credits   []credit `json:"artist-credit"`
			} `json:"release_group"`
		} `json:"relations"`
	}
	if err := json.Unmarshal(data, &answer); err != nil {
		return nil, fmt.Errorf("read series %s: %w", id, err)
	}

	var out []model.ReleaseGroup
	var releases []string
	for _, r := range answer.Relations {
		if g := r.Group; g.ID != "" {
			out = append(out, model.ReleaseGroup{ID: g.ID, Title: g.Title, Type: g.Type, Secondary: g.Secondary, FirstDate: g.FirstDate, Comment: g.Comment, Artist: joined(g.Credits)})
		}
		if idFormat.MatchString(r.Release.ID) {
			releases = append(releases, r.Release.ID)
		}
	}
	if len(releases) == 0 {
		return out, nil
	}

	found, err := c.groupsOf(ctx, releases)
	if err != nil && !errors.Is(err, ErrCut) {
		return nil, fmt.Errorf("series %s: %w", id, err)
	}
	return firstOf(append(out, found...)), err
}

// releasesAsked is how many releases one search names; its address stays short.
const releasesAsked = 50

// groupsOf finds the release group of each release, dated with the release.
// The list of a series does not name it, but the search does, for many
// releases in one request.
func (c *Client) groupsOf(ctx context.Context, releases []string) ([]model.ReleaseGroup, error) {
	var out []model.ReleaseGroup
	for n, ids := range slices.Collect(slices.Chunk(releases, releasesAsked)) {
		if n == maxPages {
			return out, ErrCut
		}
		page, _, err := c.releasesFound(ctx, "reid:("+strings.Join(ids, " OR ")+")", 0)
		if err != nil {
			return nil, err
		}
		out = append(out, page...)
	}
	return out, nil
}

// LabelReleases lists the release groups a label brought out since a day,
// each dated with the first of these releases: an old work the label brings
// out anew counts from then. Of more than maxPages the first come with
// ErrCut.
//
// MusicBrainz has no list of a label by date, but its search finds it.
func (c *Client) LabelReleases(ctx context.Context, id, since string) ([]model.ReleaseGroup, error) {
	if !idFormat.MatchString(id) {
		return nil, fmt.Errorf("%w: %q", ErrID, id)
	}
	if _, err := time.Parse(model.DateFormat, since); err != nil {
		return nil, fmt.Errorf("releases of label %s: %w", id, err)
	}

	var all []model.ReleaseGroup
	for range maxPages {
		page, total, err := c.labelPage(ctx, id, since, len(all))
		if err != nil {
			return nil, fmt.Errorf("releases of label %s: %w", id, err)
		}
		all = append(all, page...)
		if len(page) == 0 || len(all) >= total {
			return firstOf(all), nil
		}
	}
	return firstOf(all), ErrCut
}

// labelPage reads one page of the releases of a label.
func (c *Client) labelPage(ctx context.Context, id, since string, offset int) (page []model.ReleaseGroup, total int, err error) {
	// The year alone, or the month, is how many dates are known: ask for the
	// whole year, the news look closer.
	query := fmt.Sprintf("laid:%s AND date:[%s TO *]", id, since[:len("2006")])
	return c.releasesFound(ctx, query, offset)
}

// releasesFound reads one page of a search for releases, each as its release
// group with the day of the release; total counts all pages.
func (c *Client) releasesFound(ctx context.Context, query string, offset int) (page []model.ReleaseGroup, total int, err error) {
	values := url.Values{"query": {query}, "limit": {strconv.Itoa(pageSize)}, "offset": {strconv.Itoa(offset)}, "fmt": {"json"}}
	data, err := c.get(ctx, c.base+"/release?"+values.Encode())
	if err != nil {
		return nil, 0, err
	}

	var answer struct {
		Total    int `json:"count"`
		Releases []struct {
			Date    string   `json:"date"`
			Credits []credit `json:"artist-credit"`
			Group   struct {
				ID        string   `json:"id"`
				Title     string   `json:"title"`
				Type      string   `json:"primary-type"`
				Secondary []string `json:"secondary-types"`
			} `json:"release-group"`
		} `json:"releases"`
	}
	if err := json.Unmarshal(data, &answer); err != nil {
		return nil, 0, fmt.Errorf("read releases: %w", err)
	}
	for _, r := range answer.Releases {
		page = append(page, model.ReleaseGroup{ID: r.Group.ID, Title: r.Group.Title, Type: r.Group.Type, Secondary: r.Group.Secondary, FirstDate: r.Date, Artist: joined(r.Credits)})
	}
	return page, answer.Total, nil
}

// firstOf keeps of each release group the release with the earliest date.
func firstOf(releases []model.ReleaseGroup) []model.ReleaseGroup {
	var out []model.ReleaseGroup
	at := map[string]int{}
	for _, r := range releases {
		i, known := at[r.ID]
		if !known {
			at[r.ID] = len(out)
			out = append(out, r)
			continue
		}
		if wrkit.Sooner(r.FirstDate, out[i].FirstDate) {
			out[i] = r
		}
	}
	return out
}
