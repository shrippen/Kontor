package checks

import (
	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// English is a release with the English names of its artists, as imports
// with artist_language: en write them.
func English(release model.Release) model.Release { return wrkit.EnglishArtists(release) }
