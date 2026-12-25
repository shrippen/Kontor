package inbox

import "kontor/internal/model"

// Warning is why an album is better looked at before it is stored.
type Warning string

const (
	WarnDamaged  Warning = "damaged"  // files of it are not whole
	WarnMixed    Warning = "mixed"    // its files belong to several albums
	WarnReplaces Warning = "replaces" // the preview puts an album in the trash
	WarnThere    Warning = "there"    // it is in the library already
	WarnUndone   Warning = "undone"   // the owner took its import back
)

// Warnings are those that hold for the folder, the most serious first.
func (r Result) Warnings() (out []Warning) {
	if len(r.Damaged) > 0 {
		out = append(out, WarnDamaged)
	}
	if len(r.Albums) > 1 {
		out = append(out, WarnMixed)
	}
	switch {
	case r.Replaces != "":
		out = append(out, WarnReplaces)
	case r.There != nil:
		out = append(out, WarnThere)
	}
	if r.Import == model.StateUndone {
		out = append(out, WarnUndone)
	}
	return out
}

// AskCleanStores is AskStores for one click on all: a folder with a warning is
// skipped and counted, whatever the page showed.
func (s *Service) AskCleanStores(plans []Plan) (taken, skipped int, err error) {
	results, err := s.Results()
	if err != nil {
		return 0, 0, err
	}
	clean := map[string]bool{}
	for _, r := range results {
		clean[r.Folder] = len(r.Warnings()) == 0
	}
	var kept []Plan
	for _, p := range plans {
		if clean[p.Folder] {
			kept = append(kept, p)
		}
	}
	taken, skipped, err = s.AskStores(kept)
	return taken, skipped + len(plans) - len(kept), err
}
