package prepare

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/settings"
	"kontor/internal/testkit"
	"kontor/internal/wrkit"
)

// song answers one question with what it is told and counts them.
type song struct {
	text  string
	err   error
	asked int
	then  func() // runs while the question is answered
}

func (s *song) find() (string, error) {
	s.asked++
	if s.then != nil {
		s.then()
	}
	return s.text, s.err
}

// words is a question of the planner that asks s, through its memory.
func words(ctx context.Context, p *Planner, s *song, fresh Freshness) (string, error) {
	q := question{service: "song", request: "Ann Fog", fresh: fresh}
	text, _, err := recall(ctx, p.memory, q, func() (string, bool, error) {
		text, err := s.find()
		return text, text != "", err
	})
	return text, err
}

// remembering is a planner that keeps the answers.
func remembering(t *testing.T, found, missed time.Duration) *Planner {
	t.Helper()
	d := testkit.Database(t)
	p := &Planner{}
	p.Remember(repos.NewAnswers(d), found, missed)
	return p
}

// ask asks for one song and checks text and the number of questions so far.
func (s *song) ask(t *testing.T, in *Planner, fresh Freshness, want string, asked int) {
	t.Helper()
	got, err := words(context.Background(), in, s, fresh)
	if err != nil || got != want || s.asked != asked {
		t.Errorf("got %q %v after %d questions, want %q after %d", got, err, s.asked, want, asked)
	}
}

// A text and "nothing there" are kept; the owner asks anew, which renews.
func TestAnswersKept(t *testing.T) {
	for _, text := range []string{"la", ""} {
		asked := &song{text: text}
		in := remembering(t, time.Hour, time.Hour)
		asked.ask(t, in, AskKept, text, 1)
		asked.ask(t, in, AskKept, text, 1)

		asked.text = "new"
		asked.ask(t, in, AskAnew, "new", 2)
		asked.ask(t, in, AskKept, "new", 2)
	}
}

// An expired answer is asked again, each kind by its own time.
func TestAnswersExpire(t *testing.T) {
	for _, c := range []struct {
		text          string
		found, missed time.Duration
	}{{"la", time.Nanosecond, time.Hour}, {"", time.Hour, time.Nanosecond}} {
		asked := &song{text: c.text}
		in := remembering(t, c.found, c.missed)
		asked.ask(t, in, AskKept, c.text, 1)
		time.Sleep(time.Millisecond)
		asked.ask(t, in, AskKept, c.text, 2)
	}
}

// With 0 nothing of that kind is kept, and no older answer comes back.
func TestAnswersZero(t *testing.T) {
	asked := &song{text: "la"}
	in := remembering(t, time.Hour, 0)
	asked.ask(t, in, AskKept, "la", 1)

	asked.text = ""
	asked.ask(t, in, AskAnew, "", 2)
	asked.ask(t, in, AskKept, "", 3)

	in = remembering(t, 0, time.Hour)
	asked.text = "la"
	asked.ask(t, in, AskKept, "la", 4)
	asked.ask(t, in, AskKept, "la", 5)
}

// A failure and a cancel are never kept.
func TestAnswersFailed(t *testing.T) {
	asked := &song{err: errors.New("status 503")}
	in := remembering(t, time.Hour, time.Hour)
	for range 2 {
		if _, err := words(context.Background(), in, asked, AskKept); err == nil {
			t.Error("the failure is lost")
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	asked.err, asked.then = nil, cancel // cancelled, and an empty answer
	if _, err := words(ctx, in, asked, AskKept); err != nil {
		t.Fatal(err)
	}
	asked.then, asked.text = nil, "la"
	asked.ask(t, in, AskKept, "la", 4)
}

// The setting for artist names counts for a kept release too: it is asked
// for once.
func TestReleaseNames(t *testing.T) {
	const id = "11111111-1111-1111-1111-111111111111"
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked++
		w.Write([]byte(`{"id":"` + id + `","artist-credit":[{"name":"久石譲","artist":{"id":"joe","name":"久石譲","aliases":[{"locale":"en","primary":true,"name":"Joe Hisaishi"}]}}],
			"media":[{"tracks":[{"position":1,"title":"One"}]}]}`))
	}))
	defer srv.Close()

	in := remembering(t, time.Hour, time.Hour)
	in.mb = testkit.Unpaced(musicbrainz.New(srv.URL, "test"))
	for names, want := range map[model.ArtistNames]string{model.NamesEnglish: "Joe Hisaishi", model.NamesScript: "Joe Hisaishi", model.NamesOriginal: "久石譲", "": "久石譲"} {
		in.rules.Names = settings.ArtistLanguage{Unknown: names}
		release, err := in.release(context.Background(), id, AskKept)
		if err != nil {
			t.Fatal(err)
		}
		if got := wrkit.Get(release.Tracks[0].Tags, model.TagAlbumArtist); got != want {
			t.Errorf("%q: %q, want %q", names, got, want)
		}
	}
	if asked != 1 {
		t.Errorf("asked %d times", asked)
	}
}
