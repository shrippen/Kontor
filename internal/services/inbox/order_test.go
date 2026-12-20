package inbox

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"kontor/internal/model"
)

func titled(t model.Track, title string) model.Track {
	t.Tags["TITLE"] = []string{title}
	return t
}

// release has tracks of these lengths, numbered from 1.
func release(titles []string, seconds ...int) (out []model.ReleaseTrack) {
	for i, s := range seconds {
		out = append(out, model.ReleaseTrack{Length: time.Duration(s) * time.Second,
			Tags: model.Tags{"TITLE": {titles[i]}, "DISCNUMBER": {"1"}, "TRACKNUMBER": {fmt.Sprint(i + 1)}}})
	}
	return out
}

func TestCheckOrder(t *testing.T) {
	names := []string{"Harbour", "Open Sea"}
	numbered := []model.Track{track("a", "", "1", 100), track("b", "", "2", 200)}
	bare := []model.Track{track("a", "", "", 100), track("b", "", "", 200)}
	same := func(numberA, numberB string) []model.Track {
		return []model.Track{track("a", "", numberA, 100), track("b", "", numberB, 100)}
	}
	swapped := func(numberA, numberB string) []model.Track {
		tracks := same(numberA, numberB)
		return []model.Track{titled(tracks[0], "Open Sea"), titled(tracks[1], "The Harbour")}
	}
	right := same("", "")
	right = []model.Track{titled(right[0], "The Harbour"), titled(right[1], "Open sea!")}

	for name, c := range map[string]struct {
		tracks  []model.Track
		release []model.ReleaseTrack
		want    error
	}{
		"fits":                     {numbered, release(names, 103, 198), nil},
		"other lengths":            {numbered, release(names, 200, 100), ErrOrder},
		"numbered, no lengths":     {numbered, release(names, 0, 0), nil},
		"bare, lengths fit":        {bare, release(names, 100, 200), nil},
		"bare, no lengths":         {bare, release(names, 0, 0), ErrOrder},
		"bare, lengths alike":      {same("", ""), release(names, 100, 102), ErrOrder},
		"bare, titles fit":         {right, release(names, 100, 102), nil},
		"bare, titles swapped":     {swapped("", ""), release(names, 100, 100), ErrOrder},
		"numbered, titles swapped": {swapped("1", "2"), release(names, 100, 100), ErrOrder},
		"other numbers":            {same("5", "9"), release(names, 100, 100), ErrOrder},
		"other disc":               {[]model.Track{track("a", "2", "1", 100)}, release(names, 100), ErrOrder},
		"a bit like another":       {[]model.Track{titled(track("a", "", "1", 100), "Sea view"), titled(track("b", "", "2", 100), "Open Sea")}, release(names, 100, 100), nil},
		"unknown titles":           {[]model.Track{titled(track("a", "", "1", 100), "港"), titled(track("b", "", "2", 100), "海")}, release(names, 100, 100), nil},
		"own tags":                 {bare, make([]model.ReleaseTrack, 2), nil},
	} {
		if err := checkOrder(c.tracks, c.release); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
