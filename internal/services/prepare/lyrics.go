package prepare

import (
	"context"
	"path"
	"strings"

	"kontor/internal/match"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/wrkit"
)

// Songs finds the texts of songs: it asks one source after the other and
// hands what each has to see, until see says enough.
type Songs interface {
	Each(ctx context.Context, q model.LyricQuery, see func(model.Lyric) (enough bool)) error
}

// Lyrics starts to look for the songs of one album.
type Lyrics func() Songs

// lyricsFor asks for the lyrics of every track that has no file of lyrics
// from the folder, with the artist, title and album the change writes. Only a
// sure text lands next to its track (Y-01): as .lrc, with times of words as
// .elrc (Y-03, Y-05).
// A track whose lyrics are taken already (by a file that comes along or an
// earlier text, e.g. one album in two formats) is skipped: one question for
// each name. A source that fails is not asked again for this album: it need
// not wait for one that is down, the upkeep (Y-01) can add the lyrics later.
func (p *Planner) lyricsFor(ctx context.Context, wishes []plan.Wish, come []sideFile) ([]plan.Written, map[string]model.LyricSource, error) {
	if p.lyrics == nil {
		return nil, nil, nil
	}
	taken := map[string]bool{}
	for _, side := range come {
		if ext := path.Ext(side.to); lyricExts[strings.ToLower(ext)] {
			taken[strings.ToLower(strings.TrimSuffix(side.to, ext))] = true
		}
	}

	var out []plan.Written
	from := map[string]model.LyricSource{}
	songs := p.lyrics()
	for _, wish := range wishes {
		stem := strings.TrimSuffix(wish.Path, path.Ext(wish.Path))
		if taken[strings.ToLower(stem)] {
			continue
		}
		taken[strings.ToLower(stem)] = true // asked, whatever the answer

		tags := plan.Merge(wish.Track.Tags, wish.Tags)
		q := model.LyricQuery{Artist: wrkit.Get(tags, model.TagArtist), Title: wrkit.Get(tags, model.TagTitle),
			Album: wrkit.Get(tags, model.TagAlbum), Length: wish.Track.Length}
		if q.Artist == "" || q.Title == "" {
			continue
		}

		found, err := sureText(ctx, songs, q)
		if err != nil {
			return nil, nil, err
		}
		if found.Text == "" {
			continue
		}
		file := plan.Written{Path: stem + match.LyricExt(found.Text), Content: found.Text}
		out, from[file.Path] = append(out, file), found.Source
	}
	return out, from, nil
}

// sureText is the best sure text any source has, the zero one for none.
func sureText(ctx context.Context, songs Songs, q model.LyricQuery) (model.Lyric, error) {
	var best model.Lyric
	err := songs.Each(ctx, q, func(found model.Lyric) bool {
		if match.SureLyric(q, found) && (best.Text == "" || match.BetterLyric(q, found, best)) {
			best = found
		}
		return best.Text != "" && match.SyncedLyric(best.Text)
	})
	return best, err
}
