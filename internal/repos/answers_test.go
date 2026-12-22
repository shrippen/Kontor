package repos

import (
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/db"
)

// Get and Expire bound an answer and a miss each by its own age.
func TestAnswers(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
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

	if err := r.Expire(since); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		_, ok, err := r.Get("s", row.request, Since{Found: time.Unix(0, 0), Missed: time.Unix(0, 0)}) // any age
		if err != nil || ok != row.kept {
			t.Errorf("after Expire, %s: %v %v, want %v", row.request, ok, err, row.kept)
		}
	}
}
