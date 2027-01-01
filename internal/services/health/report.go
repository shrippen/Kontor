package health

import (
	"slices"
	"time"

	"kontor/internal/model"
)

// Report is all the page shows.
type Report struct {
	Libraries []Library
	Disks     []Disk
	Unchecked []Unchecked // folders that could not be measured
	Trashes   []Trash
	Outside   []model.Outside // only the services that are set up

	NotOver    model.NotOver // changes that left files half done
	Failed     model.NotOver // albums and books whose last change failed
	FailedJobs int64         // today

	Measured  bool
	Backup    time.Time // zero: none
	BackupOld bool
	Mirrored  bool      // there is a second folder, for the next two
	Copy      time.Time // the newest there; zero: none
	CopyOld   bool
	InMemory  bool // the database is gone with a restart
}

// Library is the state of one library.
type Library struct {
	Name    string // model.MusicLibrary for the music
	Damaged int    // files; only the music is checked
	Shut    int    // folders
	Scan    model.HealthScan
}

// Disk is a disk with the folders on it.
type Disk struct {
	Places  []Place
	Free    int64
	Low     bool
	History []model.HealthDay // of the free bytes
}

// Unchecked is a folder without a measure.
type Unchecked struct {
	Place Place
	State model.PlaceState
}

// Trash is one trash folder; libraries may share it.
type Trash struct {
	Places  []Place
	History []model.HealthDay // of its bytes; the last is its size
	Shut    int               // folders the size lacks
}

// Size is the last one counted.
func (t Trash) Size() (bytes int64, counted bool) {
	if len(t.History) == 0 {
		return 0, false
	}
	return t.History[len(t.History)-1].Value, true
}

// FailedScans counts the libraries whose last scan failed.
func (r Report) FailedScans() int {
	n := 0
	for _, l := range r.Libraries {
		if l.Scan.Problem != "" {
			n++
		}
	}
	return n
}

// LowDisks counts the disks with little room.
func (r Report) LowDisks() int {
	n := 0
	for _, d := range r.Disks {
		if d.Low {
			n++
		}
	}
	return n
}

// Warnings counts what the owner has to act on. Damaged files and shut folders
// are counted by the maintenance.
func (r Report) Warnings() int {
	n := r.LowDisks() + len(r.Unchecked) + r.FailedScans() + r.NotOver.Count
	if r.BackupOld {
		n++
	}
	if r.CopyOld {
		n++
	}
	if r.InMemory {
		n++
	}
	return n
}

// Warnings is the number for the menu. It reads only what counts: the menu asks
// often.
func (s *Service) Warnings() (model.Count, error) {
	var r Report
	err := s.urgent(&r)
	return model.Count{All: r.Warnings()}, err
}

// urgent fills in all that can warn.
func (s *Service) urgent(out *Report) (err error) {
	if err := s.scans(out); err != nil {
		return err
	}
	if err := s.storage(out); err != nil {
		return err
	}
	if out.NotOver, err = s.parts.From.NotOver(); err != nil {
		return err
	}
	if out.Backup, out.BackupOld, err = s.age(backupNote); err != nil {
		return err
	}
	if out.Mirrored = s.parts.From.Copy != nil; out.Mirrored {
		out.Copy, out.CopyOld, err = s.age(copyNote)
	}
	return err
}

// age is when the newest copy of the database was written, and whether that is
// too long ago; never looked: it is not.
func (s *Service) age(note string) (at time.Time, old bool, err error) {
	unix, noted, err := s.parts.Store.Note(note)
	if unix != 0 {
		at = time.Unix(unix, 0)
	}
	return at, noted && s.now().Sub(at) >= stale, err
}

// Report gathers what is known.
func (s *Service) Report() (out Report, err error) {
	for _, gather := range []func(*Report) error{s.urgent, s.collection, s.histories, s.outside, s.itself} {
		if err := gather(&out); err != nil {
			return Report{}, err
		}
	}
	return out, nil
}

// scans lists the libraries with how their last scan ended.
func (s *Service) scans(out *Report) error {
	scans, err := s.parts.Store.Scans()
	if err != nil {
		return err
	}
	for _, name := range append([]string{model.MusicLibrary}, s.parts.Libraries...) {
		out.Libraries = append(out.Libraries, Library{Name: name, Scan: scans[name]})
	}
	return nil
}

// collection adds what is wrong with the files of each library.
func (s *Service) collection(out *Report) error {
	damaged, err := s.parts.From.Damaged()
	if err != nil {
		return err
	}
	for i := range out.Libraries {
		shut, err := s.parts.From.Shut(out.Libraries[i].Name)
		if err != nil {
			return err
		}
		out.Libraries[i].Shut = len(shut)
		if out.Libraries[i].Name != model.MusicLibrary {
			continue
		}
		for _, files := range damaged {
			out.Libraries[i].Damaged += len(files)
		}
	}
	return nil
}

// storage groups the measured folders by their disk.
func (s *Service) storage(out *Report) error {
	found, err := s.parts.Store.Places()
	if err != nil {
		return err
	}
	out.Measured = len(found) > 0

	disks := map[uint64]int{}
	for _, p := range s.parts.Places {
		m, ok := found[p.name()]
		if !ok {
			continue
		}
		out.InMemory = out.InMemory || p.Kind == KindConfig && m.Memory
		if m.State != model.PlaceOK {
			out.Unchecked = append(out.Unchecked, Unchecked{p, m.State})
			continue
		}
		at, known := disks[m.Disk]
		if !known {
			at, disks[m.Disk] = len(out.Disks), len(out.Disks)
			out.Disks = append(out.Disks, Disk{Free: m.Free})
		}
		// The copies of the database are small, and so may their disk be.
		out.Disks[at].Low = out.Disks[at].Low || p.Kind != KindCopy && m.Free < low
		out.Disks[at].Places = append(out.Disks[at].Places, p)
	}
	return nil
}

// histories gives each disk that of its folder with the longest one, and lists
// the trash folders.
func (s *Service) histories(out *Report) error {
	trashes := map[string]int{}
	for _, p := range s.parts.Places {
		if p.Kind != KindTrash {
			continue
		}
		if err := s.trash(out, trashes, p); err != nil {
			return err
		}
	}
	for i := range out.Disks {
		for _, p := range out.Disks[i].Places {
			days, err := s.parts.Store.Days(freePrefix + p.name())
			if err != nil {
				return err
			}
			if len(days) > len(out.Disks[i].History) {
				out.Disks[i].History = days
			}
		}
	}
	return nil
}

// trash adds a trash folder once, however many libraries use it.
func (s *Service) trash(out *Report, at map[string]int, p Place) error {
	i, known := at[p.Path]
	if !known {
		i, at[p.Path] = len(out.Trashes), len(out.Trashes)
		out.Trashes = append(out.Trashes, Trash{})
	}
	out.Trashes[i].Places = append(out.Trashes[i].Places, p)

	shut, _, err := s.parts.Store.Note(shutPrefix + p.name())
	if err != nil {
		return err
	}
	out.Trashes[i].Shut = max(out.Trashes[i].Shut, int(shut))

	days, err := s.parts.Store.Days(trashPrefix + p.name())
	if len(days) > len(out.Trashes[i].History) {
		out.Trashes[i].History = days
	}
	return err
}

func (s *Service) outside(out *Report) error {
	heard, err := s.parts.Store.Outside()
	if err != nil {
		return err
	}
	for _, name := range s.parts.Outside {
		one := heard[name]
		one.Name, one.Misset = name, slices.Contains(s.parts.Misset, name)
		out.Outside = append(out.Outside, one)
	}
	return nil
}

// itself adds what Kontor knows about its own work and does not warn about.
func (s *Service) itself(out *Report) error {
	failed, err := s.parts.From.Failed()
	if err != nil {
		return err
	}
	for _, one := range failed {
		if out.Failed.Count == 0 || one.Oldest < out.Failed.Oldest {
			out.Failed.Oldest = one.Oldest
		}
		out.Failed.Count += one.Count
	}

	days, err := s.parts.Store.Days(failedJobs)
	if len(days) > 0 && days[len(days)-1].Day == s.today() {
		out.FailedJobs = days[len(days)-1].Value
	}
	return err
}
