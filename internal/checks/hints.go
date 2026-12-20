package checks

import (
	"strings"

	"kontor/internal/model"
)

// earliestYear is the first year a release date may plausibly have; an
// earlier one is usually a typing error such as 0001.
const earliestYear = 1900

// Hints proposes the maintenance an album needs, in the order of
// model.HintKinds. want is the folder the path rules want for it, "" when
// they could not say.
func Hints(c model.Card, want string) []model.Hint {
	var out []model.Hint
	add := func(kind model.HintKind) { out = append(out, model.Hint{Kind: kind, Card: c, Want: want}) }

	// Folders: a difference only in capitals is its own kind, as it is
	// often a spelling the owner chose and is renamed differently.
	switch {
	case want == "" || want == c.Folder:
	case strings.EqualFold(want, c.Folder):
		add(model.HintCase)
	default:
		add(model.HintFolder)
	}

	if c.Tracks < c.Expected {
		add(model.HintTracks)
	}
	if c.Problems > 0 {
		add(model.HintUnreadable)
	}
	if c.Cover == model.CoverNone {
		add(model.HintCover)
	}
	if c.Year < earliestYear {
		add(model.HintYear)
	}
	if c.Codec == codecMixed {
		add(model.HintMixed)
	}
	if c.ReleaseID == "" {
		add(model.HintNoID)
	}
	return out
}
