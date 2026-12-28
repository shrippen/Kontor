package web

import (
	"slices"
	"strings"

	"kontor/internal/model"
)

// shownSources is the order of the sources on the album page: the exceptions
// first, MusicBrainz last, as that is what one expects (#291).
var shownSources = []model.FieldSource{
	model.SrcOwner, model.SrcRule, model.SrcLastFM, model.SrcMeasured, model.SrcFile, model.SrcBootleg,
	model.SrcLyrics, model.SrcFolder, model.SrcEmbedded, model.SrcThere, model.SrcMusicBrainz,
}

// sourceRow is what one source gave an import.
type sourceRow struct {
	Source            model.FieldSource
	Fields, Technical []sourceField // technical ones show folded
}

type sourceField struct {
	Name   string // a tag, model.FieldCover or model.FieldLyrics
	Detail string
	Tracks []string // those that have it from here, if not all
}

// bySource turns the fields of a report round: each source with its fields.
func bySource(report *model.ImportReport) []sourceRow {
	if report == nil {
		return nil
	}
	var out []sourceRow
	for _, source := range shownSources {
		row := sourceRow{Source: source}
		for _, field := range report.Fields {
			for _, from := range field.From {
				if from.Source != source {
					continue
				}
				one := sourceField{Name: field.Name, Detail: from.Detail, Tracks: from.Tracks}
				if forPrograms(field.Name) {
					row.Technical = append(row.Technical, one)
					continue
				}
				row.Fields = append(row.Fields, one)
			}
		}
		if len(row.Fields)+len(row.Technical) > 0 {
			out = append(out, row)
		}
	}
	return out
}

// forPrograms says whether a tag is for programs more than for people:
// IDs of MusicBrainz, credits and the lists of artists.
func forPrograms(tag string) bool {
	return strings.HasPrefix(tag, "MUSICBRAINZ_") && strings.HasSuffix(tag, "ID") ||
		strings.HasSuffix(tag, "_CREDIT") || slices.Contains([]string{"ARTISTS", model.TagAlbumArtists}, tag)
}
