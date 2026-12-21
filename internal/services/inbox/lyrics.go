package inbox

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
// A failure other than a cancel leaves the track without lyrics: the
// upkeep (Y-01) can add them later, an album need not wait for that.
func (s *Service) lyricsFor(ctx context.Context, wishes []plan.Wish, come []sideFile) ([]plan.Written, error) {
	if s.lyrics == nil {
		return nil, nil
	}
	have := map[string]bool{}
	for _, side := range come {
		have[strings.ToLower(side.to)] = true
	}

	var out []plan.Written
	for _, wish := range wishes {
		stem := strings.TrimSuffix(wish.Path, path.Ext(wish.Path))
		if have[strings.ToLower(stem+".lrc")] || have[strings.ToLower(stem+".elrc")] {
			continue
		}

		tags := plan.Merge(wish.Track.Tags, wish.Tags)
		artist, title := wrkit.Get(tags, model.TagArtist), wrkit.Get(tags, model.TagTitle)
		if artist == "" || title == "" {
			continue
		}

		text, err := s.lyrics.Find(ctx, artist, title, wish.Track.Length)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			slog.Warn("find lyrics", "artist", artist, "title", title, "err", err)
			continue
		}
		if text == "" {
			continue
		}
		out = append(out, plan.Written{Path: stem + ".lrc", Content: text})
	}
	return out, nil
}
