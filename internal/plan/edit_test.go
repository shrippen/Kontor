package plan

import (
	"errors"
	"testing"
	"time"

	"kontor/internal/model"
)

func TestEditRefuses(t *testing.T) {
	at := func(root model.Root, rel string) Wish {
		return Wish{Track: model.Track{Place: model.Place{Root: root, Rel: rel}, Tags: model.Tags{"GENRE": {"Pop"}}}, Tags: model.Tags{"GENRE": {"Pop"}}}
	}
	for name, c := range map[string]struct {
		wish Wish
		want error
	}{
		"nothing to do": {at(model.RootLibrary, "A/1.flac"), ErrSame},
		"other folder":  {at(model.RootLibrary, "B/1.flac"), ErrPlan},
		"inbox":         {at(model.RootInbox, "A/1.flac"), ErrPlan},
	} {
		if _, err := Edit("A", "A", []Wish{c.wish}, time.Now()); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}
