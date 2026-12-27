package library

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"kontor/internal/checks"
	"kontor/internal/model"
)

// Lossy lists the albums with lossy tracks, the worst first, then those that
// look made from lossy files (Z-10); hidden counts those the owner keeps.
func (s *Service) Lossy() (out []model.Lossy, hidden int, err error) {
	cards, err := s.albums.Cards()
	if err != nil {
		return nil, 0, err
	}
	codecs, err := s.albums.Codecs()
	if err != nil {
		return nil, 0, err
	}
	cuts, err := s.cutoffs(model.CutSuspects)
	if err != nil {
		return nil, 0, err
	}
	kept, err := s.albums.HiddenLossy()
	if err != nil {
		return nil, 0, err
	}

	for _, card := range cards {
		one := lossyOf(codecs[card.Folder])
		if fake, ok := checks.Faked(cuts[card.Folder]); ok {
			one.Fake = fake
		}
		if one.Tracks == 0 && one.Fake.Suspect == 0 {
			continue
		}
		if kept[card.Folder] {
			hidden++
			continue
		}
		one.Card = card
		out = append(out, one)
	}
	slices.SortFunc(out, worse)
	return out, hidden, nil
}

// lossyOf sums up the lossy tracks of an album.
func lossyOf(codecs []model.CodecSum) (out model.Lossy) {
	sum, rated := 0, 0
	for _, c := range codecs {
		if checks.Quality(model.Card{Codec: c.Codec}) != model.QualityLossy {
			continue
		}
		if out.Codec != "" {
			c.Codec = model.CodecMixed
		}
		out.Codec = c.Codec
		out.Tracks += c.Tracks
		sum, rated = sum+c.Bitrates, rated+c.Rated
	}
	if rated > 0 {
		out.Bitrate = sum / rated
	}
	return out
}

// worse orders the list: lossy before suspects, a low bitrate or edge first,
// an unknown bitrate last of the lossy.
func worse(a, b model.Lossy) int {
	suspect := func(l model.Lossy) int {
		if l.Tracks == 0 {
			return 1
		}
		return 0
	}
	rate := func(l model.Lossy) int { return cmp.Or(l.Bitrate, math.MaxInt) }
	return cmp.Or(cmp.Compare(suspect(a), suspect(b)), cmp.Compare(rate(a), rate(b)),
		cmp.Compare(a.Fake.Hz, b.Fake.Hz), strings.Compare(a.Card.Folder, b.Card.Folder))
}

// HideLossy keeps an album as it is: it leaves the list.
func (s *Service) HideLossy(folder string) error { return s.albums.HideLossy(folder) }

// ShowLossy brings the kept ones back.
func (s *Service) ShowLossy() error { return s.albums.ShowLossy() }
