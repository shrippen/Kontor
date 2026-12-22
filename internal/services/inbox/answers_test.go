package inbox

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/db"
	"kontor/internal/repos"
)

// song is a Lyrics that says what it is told and counts the questions.
type song struct {
	text  string
	err   error
	asked int
	then  func() // runs while the question is answered
}

func (s *song) Find(context.Context, string, string, time.Duration) (string, error) {
	s.asked++
	if s.then != nil {
		s.then()
	}
	return s.text, s.err
}

// remembering is a service that keeps the answers of words.
func remembering(t *testing.T, words Lyrics, found, missed time.Duration) *Service {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	s := &Service{lyrics: words}
	s.Remember(repos.NewAnswers(d), found, missed)
	return s
}

// ask asks for one song and checks text and the number of questions so far.
func (s *song) ask(t *testing.T, in *Service, fresh freshness, want string, asked int) {
	t.Helper()
	got, err := in.words(context.Background(), "Ann", "Fog", time.Minute, fresh)
	if err != nil || got != want || s.asked != asked {
		t.Errorf("got %q %v after %d questions, want %q after %d", got, err, s.asked, want, asked)
	}
}

// A text and "nothing there" are kept; the owner asks anew, which renews.
func TestAnswersKept(t *testing.T) {
	for _, text := range []string{"la", ""} {
		words := &song{text: text}
		in := remembering(t, words, time.Hour, time.Hour)
		words.ask(t, in, askKept, text, 1)
		words.ask(t, in, askKept, text, 1)

		words.text = "new"
		words.ask(t, in, askAnew, "new", 2)
		words.ask(t, in, askKept, "new", 2)
	}
}

// An expired answer is asked again, each kind by its own time.
func TestAnswersExpire(t *testing.T) {
	for _, c := range []struct {
		text          string
		found, missed time.Duration
	}{{"la", time.Nanosecond, time.Hour}, {"", time.Hour, time.Nanosecond}} {
		words := &song{text: c.text}
		in := remembering(t, words, c.found, c.missed)
		words.ask(t, in, askKept, c.text, 1)
		time.Sleep(time.Millisecond)
		words.ask(t, in, askKept, c.text, 2)
	}
}

// With 0 nothing of that kind is kept, and no older answer comes back.
func TestAnswersZero(t *testing.T) {
	words := &song{text: "la"}
	in := remembering(t, words, time.Hour, 0)
	words.ask(t, in, askKept, "la", 1)

	words.text = ""
	words.ask(t, in, askAnew, "", 2)
	words.ask(t, in, askKept, "", 3)

	in = remembering(t, words, 0, time.Hour)
	words.text = "la"
	words.ask(t, in, askKept, "la", 4)
	words.ask(t, in, askKept, "la", 5)
}

// A failure and a cancel are never kept.
func TestAnswersFailed(t *testing.T) {
	words := &song{err: errors.New("status 503")}
	in := remembering(t, words, time.Hour, time.Hour)
	for range 2 {
		if _, err := in.words(context.Background(), "Ann", "Fog", time.Minute, askKept); err == nil {
			t.Error("the failure is lost")
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	words.err, words.then = nil, cancel // cancelled, and an empty answer
	if _, err := in.words(ctx, "Ann", "Fog", time.Minute, askKept); err != nil {
		t.Fatal(err)
	}
	words.then, words.text = nil, "la"
	words.ask(t, in, askKept, "la", 4)
}
