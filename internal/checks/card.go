package checks

import (
	"strings"

	"kontor/internal/model"
)

// cdDepth is the bit depth of a CD; more is "hi-res".
const cdDepth = 16

// lossless are the formats that keep the sound whole, as TagLib names them.
var lossless = []string{"flac", "alac", "pcm", "wav", "aiff", "ape", "wavpack", "tta", "shorten", "wma9lossless", codecDSD}

// codecDSD is one-bit sound at a high rate (DSF, DSDIFF): always hi-res.
const codecDSD = "dsd"

// Quality says how an album's sound is stored.
func Quality(c model.Card) model.Quality {
	switch {
	case c.Codec == model.CodecMixed:
		return model.QualityMixed
	case !isLossless(c.Codec):
		return model.QualityLossy
	case c.BitDepth > cdDepth, c.Codec == codecDSD:
		return model.QualityHiRes
	default:
		return model.QualityLossless
	}
}

func isLossless(codec string) bool {
	for _, name := range lossless {
		if strings.HasPrefix(codec, name) {
			return true
		}
	}
	return false
}

// Words says how far an album's lyrics reach. Instrumental tracks need
// none: an album of songs with lyrics and one instrumental is complete.
func Words(c model.Card) model.Words {
	sung := c.Tracks - c.Instrumental
	switch {
	case sung <= 0:
		return model.WordsInstrumental
	case c.Lyrics == 0:
		return model.WordsMissing
	case c.Lyrics < sung:
		return model.WordsPartial
	case c.Synced >= sung:
		return model.WordsSynced
	default:
		return model.WordsText
	}
}
