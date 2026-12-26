package lyrics

import "kontor/internal/model"

// Mark marks a track, or for "" every track of an album, as instrumental, or
// takes the mark back (Y-04). Only Kontor's database keeps it, so it stands
// while read-only too.
func (s *Service) Mark(folder, name string, singing model.Singing) error {
	entry, err := s.parts.Albums.Entry(folder)
	if err != nil {
		return err
	}
	var names []string
	for _, track := range entry.Tracks {
		if name == "" || track.Name == name {
			names = append(names, track.Name)
		}
	}
	if len(names) == 0 {
		return ErrNoTrack
	}
	return s.parts.Store.SetMarks(folder, names, singing)
}
