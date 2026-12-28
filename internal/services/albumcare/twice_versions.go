package albumcare

import (
	"cmp"

	"kontor/internal/model"
	"kontor/internal/plan"
)

// Versions is a title of both albums of a pair, to be heard at one place.
type Versions struct {
	Title       string
	Gone, Stays Version
	// Louder is by how many dB the one of Gone is louder than the other;
	// Known only if both name their gain. Nothing evens it out.
	Louder float64
	Known  bool
}

// Version is a file of one of the two.
type Version struct {
	Folder string
	Track  model.TrackRow
}

// versions pairs the titles of two albums by their recordings.
func (s *Service) versions(gone, stays twin) ([]Versions, error) {
	free := map[int][]int{} // recording ─► songs of stays not paired yet
	for i, song := range stays.release.Songs {
		if song.Sound > 0 {
			free[song.Sound] = append(free[song.Sound], i)
		}
	}

	var out []Versions
	for i, song := range gone.release.Songs {
		rest := free[song.Sound]
		if len(rest) == 0 {
			continue
		}
		free[song.Sound] = rest[1:]
		one, oneGain, err := s.version(gone, i)
		if err != nil {
			return nil, err
		}
		other, otherGain, err := s.version(stays, rest[0])
		if err != nil {
			return nil, err
		}
		if one.Track.Problem != "" || other.Track.Problem != "" {
			continue
		}
		pair := Versions{Title: cmp.Or(one.Track.Title, one.Track.Name), Gone: one, Stays: other}
		if oneGain != nil && otherGain != nil {
			// The louder file needs the lower gain.
			pair.Louder, pair.Known = *otherGain-*oneGain, true
		}
		out = append(out, pair)
	}
	return out, nil
}

// version reads the song of an album, and its gain or nil.
func (s *Service) version(album twin, i int) (Version, *float64, error) {
	song := album.songs[i]
	track, err := s.albums.Track(song.Folder, song.Name)
	if err != nil {
		return Version{}, nil, err
	}
	out := Version{Folder: song.Folder, Track: track}
	for _, entry := range album.entries {
		for _, tagged := range entry.Tracks {
			if entry.Album.Folder != song.Folder || tagged.Name != song.Name {
				continue
			}
			if gain, ok := plan.TrackGain(tagged.Tags); ok {
				return out, &gain, nil
			}
		}
	}
	return out, nil, nil
}
