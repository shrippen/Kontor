package checks

import (
	"math"
	"slices"

	"kontor/internal/model"
)

// Lossless files made from a lossy one (Z-10). An MP3 or AAC encoder cuts the
// highs off with a steep edge and leaves nothing above; a recording that lacks
// highs by itself falls off gently:
//
//	edge 17 kHz, falls 80 dB, nothing above   ─► suspect
//	edge 21 kHz, falls 80 dB                  ─► the filter of the CD
//	edge 17 kHz, falls 8 dB                   ─► an old recording
const (
	// Encoders cut between about 16 kHz (128 kbit/s) and 20 kHz (320).
	lowestCut  = 15500
	highestCut = 20500
	steepDrop  = 30.0  // dB
	mostRest   = -30.0 // dB, the loudest band above against the one below
	leastRate  = 44100 // a file of a lower rate has no highs to miss
	hertzStep  = 500   // the edge is told to half a kHz
)

// Sharp is what SharpCut asks, also of who looks for such files in the store.
var Sharp = model.CutRule{LowHz: lowestCut, HighHz: highestCut, Drop: steepDrop, Rest: mostRest}

// MayBeFaked says whether a file of this codec and rate is measured: only what
// claims to keep all of the sound.
func MayBeFaked(codec string, rate int) bool { return isLossless(codec) && rate >= leastRate }

// SharpCut says whether a file ends as the output of a lossy encoder does.
func SharpCut(c model.Cutoff) bool {
	return c.Hz >= Sharp.LowHz && c.Hz <= Sharp.HighHz && c.Drop >= Sharp.Drop && c.Rest <= Sharp.Rest
}

// Faked judges an album by the measures of its lossless files: it is suspect
// if most of those that could be measured are.
func Faked(files []model.Cutoff) (model.Fake, bool) {
	var out model.Fake
	var edges []int
	for _, c := range files {
		if c.Hz == 0 {
			continue // too little sound to tell
		}
		out.Measured++
		if SharpCut(c) {
			edges = append(edges, c.Hz)
		}
	}
	out.Suspect = len(edges)
	if 2*out.Suspect <= out.Measured {
		return out, false
	}
	slices.Sort(edges)
	out.Hz = int(math.Round(float64(edges[len(edges)/2])/hertzStep)) * hertzStep
	return out, true
}

// FakeHints names each album whose files look made from lossy ones; cuts are
// the measures by folder.
func FakeHints(cuts map[string][]model.Cutoff, cards []model.Card) []model.Hint {
	var out []model.Hint
	for _, c := range cards {
		if fake, ok := Faked(cuts[c.Folder]); ok {
			out = append(out, model.Hint{Kind: model.HintFake, Card: c, Fake: fake})
		}
	}
	return out
}
