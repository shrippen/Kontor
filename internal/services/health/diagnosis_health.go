package health

import (
	"kontor/internal/model"
)

// diagHealth is the page on health without its names and paths.
type diagHealth struct {
	Warnings   int           `yaml:"warnings"`
	Libraries  []diagLibrary `yaml:"libraries"`
	Disks      []diagDisk    `yaml:"disks"`
	Unchecked  []diagFolder  `yaml:"unchecked_folders"`
	Trashes    []diagTrash   `yaml:"trashes"`
	Services   []diagOutside `yaml:"services"`
	NotOver    int           `yaml:"changes_not_over"`
	Unmade     int           `yaml:"albums_and_books_with_failed_change"`
	FailedJobs int64         `yaml:"failed_jobs_today"`
	Backup     string        `yaml:"last_backup"`
	BackupOld  bool          `yaml:"backup_old"`
	Copy       string        `yaml:"last_copy,omitempty"`
	CopyOld    bool          `yaml:"copy_old"`
	InMemory   bool          `yaml:"database_in_memory"`
}

type diagLibrary struct {
	Library string `yaml:"library"`
	Damaged int    `yaml:"damaged_files"`
	Shut    int    `yaml:"shut_folders"`
	Scanned string `yaml:"last_scan"`
	Error   string `yaml:"scan_error,omitempty"`
	Items   int    `yaml:"items"`
	Read    int    `yaml:"read"`
	Gone    int    `yaml:"gone"`
}

type diagFolder struct {
	Kind    string `yaml:"kind"`
	Library string `yaml:"library,omitempty"`
	State   string `yaml:"state,omitempty"`
}

type diagDisk struct {
	FreeGB  int64        `yaml:"free_gb"`
	Low     bool         `yaml:"low"`
	Folders []diagFolder `yaml:"folders"`
}

type diagTrash struct {
	Folders []diagFolder `yaml:"folders"`
	SizeGB  any          `yaml:"size_gb"`
	Shut    int          `yaml:"shut,omitempty"` // folders the size lacks
}

type diagOutside struct {
	Service  string `yaml:"service"`
	Answered string `yaml:"answered"`
	Failed   string `yaml:"failed"`
	Problem  string `yaml:"problem,omitempty"`
	Status   int    `yaml:"status,omitempty"`
	Misset   bool   `yaml:"misset,omitempty"` // it is set up wrong
}

var (
	placeStates = []model.PlaceState{model.PlaceOK, model.PlaceMissing, model.PlaceSilent, model.PlaceFailed}
	problems    = []model.OutsideProblem{model.OutsideStatus, model.OutsideTimeout, model.OutsideRefused,
		model.OutsideUnknownHost, model.OutsideCertificate, model.OutsideSilent, model.OutsidePro, model.OutsideKey}
)

// diagFolder names a library only for a folder that belongs to one.
func (s *Service) diagFolder(p Place) diagFolder {
	out := diagFolder{Kind: string(p.Kind)}
	if p.Kind == KindLibrary || p.Kind == KindTrash {
		out.Library = s.libraryName(p.Library)
	}
	return out
}

func (s *Service) diagFolders(places []Place) (out []diagFolder) {
	for _, p := range places {
		out = append(out, s.diagFolder(p))
	}
	return out
}

func (s *Service) diagHealth(out *diagnosis) error {
	r, err := s.Report()
	if err != nil {
		return err
	}
	h := &out.Health
	*h = diagHealth{Warnings: r.Warnings(), NotOver: r.NotOver.Count, Unmade: r.Failed.Count, FailedJobs: r.FailedJobs,
		Backup: hour(r.Backup), BackupOld: r.BackupOld, Copy: hour(r.Copy), CopyOld: r.CopyOld, InMemory: r.InMemory}

	for _, l := range r.Libraries {
		one := diagLibrary{Library: s.libraryName(l.Name), Damaged: l.Damaged, Shut: l.Shut,
			Scanned: hour(l.Scan.Ended), Items: l.Scan.Items, Read: l.Scan.Read, Gone: l.Scan.Gone}
		if l.Scan.Problem != "" {
			one.Error = namedIn(l.Scan.Problem, s.diag.Known)
		}
		h.Libraries = append(h.Libraries, one)
	}
	for _, d := range r.Disks {
		h.Disks = append(h.Disks, diagDisk{FreeGB: rounded(d.Free), Low: d.Low, Folders: s.diagFolders(d.Places)})
	}
	for _, u := range r.Unchecked {
		folder := s.diagFolder(u.Place)
		folder.State = oneOf(u.State, placeStates)
		h.Unchecked = append(h.Unchecked, folder)
	}
	for _, t := range r.Trashes {
		one := diagTrash{Folders: s.diagFolders(t.Places), SizeGB: "not counted", Shut: t.Shut}
		if size, ok := t.Size(); ok {
			one.SizeGB = rounded(size)
		}
		h.Trashes = append(h.Trashes, one)
	}
	for _, o := range r.Outside {
		one := diagOutside{Service: string(o.Name), Answered: hour(o.OK), Failed: hour(o.Failed), Status: o.Status, Misset: o.Misset}
		if !o.Failed.IsZero() {
			one.Problem = oneOf(o.Problem, problems)
		}
		h.Services = append(h.Services, one)
	}
	return nil
}
