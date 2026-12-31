package library_test

import (
	"encoding/json"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/settings"
	"kontor/internal/wrkit"
)

// The kept answers are large: they are read once, whatever rules are tried,
// and again only when they changed, not after just any write.
func TestTryArtistsReadsOnce(t *testing.T) {
	w := newWorld(t)
	release, err := wrkit.ParseRelease([]byte(`{"id":"r","artist-credit":[{"name":"Česká filharmonie","artist":{"id":"c","name":"Česká filharmonie","country":"CZ",
		"aliases":[{"locale":"en","type":"Artist name","primary":true,"name":"Czech Philharmonic"}]}}],"media":[{"tracks":[{"position":1,"title":"One"}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	kept, err := json.Marshal(release)
	if err != nil {
		t.Fatal(err)
	}
	answers := repos.NewAnswers(w.db)
	asked := time.Now()
	keep := func(answer string, asked time.Time) {
		t.Helper()
		if err := answers.Set(model.AnswersRelease, "r", answer, asked); err != nil {
			t.Fatal(err)
		}
	}
	keep(string(kept), asked)
	beat := int64(1)
	w.library.UseBeat(func() (int64, error) { return beat, nil })
	w.library.UseReleases(nil, settings.DefaultArtistLanguage(), plan.TagRules{})
	w.library.UseAnswers(answers)

	shows := func(rules string, effects int) {
		t.Helper()
		found, err := w.library.TryArtists(rules)
		if err != nil || len(found) != effects {
			t.Errorf("%q: %+v %v, want %d", rules, found, err, effects)
		}
	}
	const english, original = "default: en", "default: original"
	shows(english, 1)
	shows(original, 1) // today's rules still rename it

	// Another answer as of the same time: reading it would show.
	keep("{}", asked)
	shows(english, 1)
	beat++ // something else was written
	shows(english, 1)

	keep("{}", asked.Add(time.Second))
	beat++
	shows(english, 0)

	keep(string(kept), asked)
	beat++
	shows(english, 1)
	if err := answers.Delete(model.AnswersRelease, "r"); err != nil {
		t.Fatal(err)
	}
	beat++
	shows(english, 0)
}
