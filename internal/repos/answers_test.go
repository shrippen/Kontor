package repos

import (
	"context"
	"testing"
	"time"

	"kontor/internal/testkit"
)

// Get and Expire bound an answer and a miss each by its own age.
func TestAnswers(t *testing.T) {
	d := testkit.Database(t)
	r := NewAnswers(d)

	now := time.Now()
	since := Since{Found: now.Add(-2 * time.Hour), Missed: now.Add(-time.Hour)}
	rows := []struct {
		request, answer string
		age             time.Duration
		kept            bool
	}{
		{"new hit", "a", 90 * time.Minute, true},
		{"old hit", "a", 3 * time.Hour, false},
		{"new miss", "", 30 * time.Minute, true},
		{"old miss", "", 90 * time.Minute, false},
	}
	for _, row := range rows {
		if err := r.Set("s", row.request, row.answer, now.Add(-row.age)); err != nil {
			t.Fatal(err)
		}
		got, ok, err := r.Get("s", row.request, since)
		if err != nil || ok != row.kept || (ok && got != row.answer) {
			t.Errorf("%s: %q %v %v", row.request, got, ok, err)
		}
	}

	if err := r.Expire(t.Context(), since); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		_, ok, err := r.Get("s", row.request, Since{Found: time.Unix(0, 0), Missed: time.Unix(0, 0)}) // any age
		if err != nil || ok != row.kept {
			t.Errorf("after Expire, %s: %v %v, want %v", row.request, ok, err, row.kept)
		}
	}
}

// A cancelled question is not kept.
func TestAnsweredCancelled(t *testing.T) {
	r := NewAnswers(testkit.Database(t))
	ctx, cancel := context.WithCancel(context.Background())
	var out string
	_, err := r.For(time.Hour, time.Hour).Answered(ctx, "s", "q", &out, func() (bool, error) {
		cancel()
		out = "a"
		return true, nil
	})
	if err != nil || out != "a" {
		t.Fatalf("%q %v", out, err)
	}

	ever := time.Unix(0, 0)
	if _, ok, err := r.Get("s", "q", Since{Found: ever, Missed: ever}); ok || err != nil {
		t.Errorf("kept: %v %v", ok, err)
	}
}

// Another answer gives another stamp, also while one lies ahead, as after a
// clock that ran fast.
func TestAnswersStamp(t *testing.T) {
	r := NewAnswers(testkit.Database(t))
	now := time.Now()
	set := func(request string, asked time.Time) {
		t.Helper()
		if err := r.Set("s", request, "a", asked); err != nil {
			t.Fatal(err)
		}
	}
	stamp := func() Stamp {
		t.Helper()
		got, err := r.Stamp("s")
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	set("ahead", now.Add(time.Hour))
	set("other", now)
	before := stamp()

	set("other", now.Add(time.Second))
	if after := stamp(); after == before {
		t.Errorf("still %+v", after)
	}
}
