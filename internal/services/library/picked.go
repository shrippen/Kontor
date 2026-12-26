package library

// Many albums are picked in the library for what is done to all of them
// (L-07). The pick is kept in the database, so that filters, pages and a
// restart lose none of it.

// Mark says what becomes of albums the owner names.
type Mark int

const (
	PickAlbums Mark = iota
	DropAlbums
)

// Picked returns the folders of the picked albums.
func (s *Service) Picked() ([]string, error) { return s.albums.Picked() }

// Pick adds albums to the picked ones or takes them away.
func (s *Service) Pick(folders []string, mark Mark) error {
	if mark == DropAlbums {
		return s.albums.Unpick(folders)
	}
	return s.albums.Pick(folders)
}

// DropPicked picks no album any more.
func (s *Service) DropPicked() error { return s.albums.DropPicked() }
