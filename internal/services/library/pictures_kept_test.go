package library

import (
	"context"
	"testing"
	"time"

	"kontor/internal/drivers/coverart"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

const releaseOfFog = "00000000-0000-0000-0000-000000000001"

// listing is an archive that lists one picture for every ID.
type listing struct{ PictureSources }

func (listing) List(context.Context, string, string) ([]coverart.Image, error) {
	return []coverart.Image{{Address: "new"}}, nil
}

// looking is a look whose answers are kept for this long.
func looking(t *testing.T, found time.Duration) (*look, *repos.Answers) {
	t.Helper()
	answers := repos.NewAnswers(testkit.Database(t))
	s := &Service{}
	s.UsePictures(Pictures{Answers: answers, Sources: listing{}, AnswersFor: found, MissesFor: found})
	return s.newLook("Ann/Fog"), answers
}

// A kept answer that cannot be read is asked again, not a miss.
func TestPicturesUnreadable(t *testing.T) {
	l, answers := looking(t, time.Hour)
	if err := answers.Set(askedArchive, "release/"+releaseOfFog, "{", time.Now()); err != nil {
		t.Fatal(err)
	}

	got, err := l.listed(context.Background(), "release", releaseOfFog)
	if err != nil || len(got) != 1 || len(l.missed) != 0 {
		t.Errorf("got %v %v, missed %v", got, err, l.missed)
	}
}

// With keeping switched off nothing is stored, and the older answer goes.
func TestPicturesNotKept(t *testing.T) {
	l, answers := looking(t, 0)
	if err := answers.Set(askedArchive, "release/"+releaseOfFog, "[]", time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}

	if _, err := l.listed(context.Background(), "release", releaseOfFog); err != nil {
		t.Fatal(err)
	}
	ever := time.Unix(0, 0)
	text, ok, err := answers.Get(askedArchive, "release/"+releaseOfFog, repos.Since{Found: ever, Missed: ever})
	if err != nil || ok {
		t.Errorf("kept %q %v", text, err)
	}
}
