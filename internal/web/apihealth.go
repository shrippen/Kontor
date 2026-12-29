package web

import (
	"net/http"
	"time"

	healthsrv "kontor/internal/services/health"
)

// apiPlace is a folder by what it is for; the API tells no path of the machine.
type apiPlace struct {
	Kind    string `json:"kind"`
	Library string `json:"library"`
}

type apiDisk struct {
	Places []apiPlace `json:"places"`
	Free   int64      `json:"free_bytes"`
	Low    bool       `json:"low"`
}

type apiUnchecked struct {
	apiPlace
	State string `json:"state"`
}

type apiTrash struct {
	Places []apiPlace `json:"places"`
	Bytes  *int64     `json:"bytes,omitempty"`
	Shut   int        `json:"shut_folders"` // the bytes lack them
}

type apiLibrary struct {
	Library string    `json:"library"`
	Damaged int       `json:"damaged_files"`
	Shut    int       `json:"shut_folders"`
	Scanned time.Time `json:"scanned,omitzero"`
	Failed  bool      `json:"scan_failed"`
}

type apiService struct {
	Name     string    `json:"name"`
	Answered time.Time `json:"answered,omitzero"`
	Failed   time.Time `json:"failed,omitzero"`
	Problem  string    `json:"problem"`
	Status   int       `json:"status"`
	Misset   bool      `json:"misset"`
}

type apiCopies struct {
	Backup    time.Time `json:"backup,omitzero"`
	BackupOld bool      `json:"backup_old"`
	Second    bool      `json:"second"`
	Copy      time.Time `json:"copy,omitzero"`
	CopyOld   bool      `json:"copy_old"`
	InMemory  bool      `json:"in_memory"`
}

type apiHealthReport struct {
	Warnings   int            `json:"warnings"`
	Measured   bool           `json:"measured"`
	Libraries  []apiLibrary   `json:"libraries"`
	Disks      []apiDisk      `json:"disks"`
	Unchecked  []apiUnchecked `json:"unchecked"`
	Trashes    []apiTrash     `json:"trashes"`
	Services   []apiService   `json:"services"`
	Unfinished int            `json:"unfinished_changes"`
	Failed     int            `json:"failed_changes"`
	FailedJobs int64          `json:"failed_jobs_today"`
	Database   apiCopies      `json:"database"`
}

func apiPlaceOf(p healthsrv.Place) apiPlace {
	return apiPlace{Kind: string(p.Kind), Library: p.Library}
}

func apiPlacesOf(places []healthsrv.Place) []apiPlace {
	out := make([]apiPlace, len(places))
	for i, p := range places {
		out[i] = apiPlaceOf(p)
	}
	return out
}

func (s *server) apiHealth(w http.ResponseWriter, _ *http.Request) {
	r, err := s.health.Report()
	if err != nil {
		apiFail(w, err)
		return
	}
	out := apiHealthReport{Warnings: r.Warnings(), Measured: r.Measured, Libraries: []apiLibrary{}, Disks: []apiDisk{}, Unchecked: []apiUnchecked{},
		Trashes: []apiTrash{}, Services: []apiService{}, Unfinished: r.NotOver.Count, Failed: r.Failed.Count, FailedJobs: r.FailedJobs,
		Database: apiCopies{Backup: r.Backup, BackupOld: r.BackupOld, Second: r.Mirrored, Copy: r.Copy, CopyOld: r.CopyOld, InMemory: r.InMemory}}
	for _, l := range r.Libraries {
		out.Libraries = append(out.Libraries, apiLibrary{Library: l.Name, Damaged: l.Damaged, Shut: l.Shut, Scanned: l.Scan.Ended, Failed: l.Scan.Problem != ""})
	}
	for _, d := range r.Disks {
		out.Disks = append(out.Disks, apiDisk{Places: apiPlacesOf(d.Places), Free: d.Free, Low: d.Low})
	}
	for _, u := range r.Unchecked {
		out.Unchecked = append(out.Unchecked, apiUnchecked{apiPlaceOf(u.Place), string(u.State)})
	}
	for _, t := range r.Trashes {
		one := apiTrash{Places: apiPlacesOf(t.Places), Shut: t.Shut}
		if bytes, counted := t.Size(); counted {
			one.Bytes = &bytes
		}
		out.Trashes = append(out.Trashes, one)
	}
	for _, o := range r.Outside {
		out.Services = append(out.Services, apiService{Name: string(o.Name), Answered: o.OK, Failed: o.Failed, Problem: string(o.Problem), Status: o.Status, Misset: o.Misset})
	}
	apiAnswer(w, http.StatusOK, out)
}
