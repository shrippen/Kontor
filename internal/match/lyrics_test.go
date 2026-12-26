package match

import (
	"testing"
	"time"

	"kontor/internal/model"
)

var asked = model.LyricQuery{Artist: "Ann", Title: "Fog", Album: "Sea", Length: 200 * time.Second}

func TestSureLyric(t *testing.T) {
	for _, c := range []struct {
		album  string
		length time.Duration
		want   bool
	}{
		{"Sea", 200 * time.Second, true},
		{"SEA", 203 * time.Second, true},
		{"Sea", 197 * time.Second, true},
		{"Sea", 204 * time.Second, false},
		{"Sea", 196 * time.Second, false},
		{"Land", 200 * time.Second, false},
		{"", 200 * time.Second, false},
		{"Sea", 0, false},
	} {
		if got := SureLyric(asked, model.Lyric{Album: c.album, Length: c.length}); got != c.want {
			t.Errorf("%q %v: %v", c.album, c.length, got)
		}
	}
}

// From the best to the worst.
func TestBetterLyric(t *testing.T) {
	sure := func(text string) model.Lyric { return model.Lyric{Text: text, Album: "Sea", Length: asked.Length} }
	order := []model.Lyric{
		sure("[00:01.00]<00:01.50>a"),
		sure("[00:01.00]a"),
		sure("a"),
		{Text: "[00:01.00]<00:01.50>a"},
		{Text: "[00:01.00]a", Length: asked.Length},
		{Text: "[00:01.00]a"},
		{Text: "[00:01.00]a", Length: time.Second},
		{Text: "a", Length: asked.Length},
		{Text: "a"},
		{Text: "a", Album: "Land"},
	}
	for i := 1; i < len(order); i++ {
		if !BetterLyric(asked, order[i-1], order[i]) || BetterLyric(asked, order[i], order[i-1]) {
			t.Errorf("%+v is not better than %+v", order[i-1], order[i])
		}
	}
}

func TestLyricExt(t *testing.T) {
	if LyricExt("[00:01.00]a") != ".lrc" || LyricExt("[00:01.00]<00:01.50>a") != ".elrc" || LyricExt("a") != ".lrc" {
		t.Error("wrong file")
	}
}
