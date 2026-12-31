package checks

import (
	"slices"
	"strconv"
	"strings"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// Titled gives the works of an artist that are there by their title alone, as
// the album names no release group, the folder of it, and counts them. An album
// is one work: of several with its title the one of its year, then the one that
// is an album; if that leaves several, none. A work without a date stays as it
// is, since only a missing one can be hidden from the news.
//
//	"Weezer" of 1994 ─► Weezer 1994, not those of 2001 and 2008
func Titled(sections []model.Section, albums []model.Card) ([]model.Section, int) {
	out, found := slices.Clone(sections), 0
	for i := range out {
		out[i].Works = slices.Clone(out[i].Works)
	}
	for _, album := range albums {
		work := workOf(out, album)
		if work == nil || work.Folder != "" || work.Dateless {
			continue
		}
		work.Folder = album.Folder
		found++
	}
	return out, found
}

// workOf is the one work an album is by its title, or nil. "Abbey Road
// (Remastered)" is "Abbey Road" too, unless that is the title of another.
func workOf(sections []model.Section, album model.Card) *model.Work {
	for _, title := range []string{album.Title, wrkit.BareAlbum(album.Title)} {
		key := wrkit.TitleKey(title)
		if key == "" {
			continue
		}
		var all, dated, whole []*model.Work
		for i := range sections {
			for j := range sections[i].Works {
				work := &sections[i].Works[j]
				if wrkit.TitleKey(work.Group.Title) != key {
					continue
				}
				all = append(all, work)
				if album.Year == 0 || !strings.HasPrefix(work.Group.FirstDate, strconv.Itoa(album.Year)) {
					continue
				}
				dated = append(dated, work)
				if sections[i].Kind == model.KindAlbum {
					whole = append(whole, work)
				}
			}
		}
		for _, some := range [][]*model.Work{all, dated, whole} {
			if len(some) == 1 {
				return some[0]
			}
		}
	}
	return nil
}
