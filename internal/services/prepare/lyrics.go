package prepare

import (
	"context"
	"log/slog"
	"path"
	"strings"
	"time"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/wrkit"
)

// Lyrics finds the text of a song, "" when there is none.
type Lyrics interface {
	Find(ctx context.Context, artist, title string, length time.Duration) (string, error)
}

// lyricsFor asks for the lyrics of every track whose target has no .lrc
// from the folder, with the artist and title the change writes. Where it
// finds some, a file next to the track takes them (Y-03: always .lrc).
// A target taken already (by a track, a file that comes along or an
// earlier text, e.g. one album in two formats) is skipped: one question
// for each name. After a failure other than a cancel it asks no more for
// this album and logs once: an album need not wait for a service that
// is down, the upkeep (Y-01) can add the lyrics later.
func (p *Planner) lyricsFor(ctx context.Context, wishes []plan.Wish, come []sideFile, fresh Freshness) ([]plan.Written, error) {
	if p.lyrics == nil {
		return nil, nil
	}
	taken := map[string]bool{}
	for _, wish := range wishes {
		taken[strings.ToLower(wish.Path)] = true
	}
	for _, side := range come {
		taken[strings.ToLower(side.to)] = true
	}

	var out []plan.Written
	for _, wish := range wishes {
		stem := strings.TrimSuffix(wish.Path, path.Ext(wish.Path))
		target := strings.ToLower(stem + ".lrc")
		if taken[target] || taken[strings.ToLower(stem+".elrc")] {
			continue
		}
		taken[target] = true // asked, whatever the answer

		tags := plan.Merge(wish.Track.Tags, wish.Tags)
		artist, title := wrkit.Get(tags, model.TagArtist), wrkit.Get(tags, model.TagTitle)
		if artist == "" || title == "" {
			continue
		}

		text, err := p.words(ctx, artist, title, wish.Track.Length, fresh)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			slog.Warn("find lyrics, asking no more for this album", "artist", artist, "title", title, "err", err)
			return out, nil
		}
		if text == "" {
			continue
		}
		out = append(out, plan.Written{Path: stem + ".lrc", Content: text})
	}
	return out, nil
}
