package paths

import (
	"testing"

	"kontor/internal/model"
	"kontor/internal/settings"
)

func TestKindOf(t *testing.T) {
	for _, kind := range model.ExampleKinds {
		if got := KindOf(Invented(kind)); got != kind {
			t.Errorf("the invented %s is a %s", kind, got)
		}
	}
	for want, tags := range map[model.ExampleKind]model.Tags{
		model.ExampleAlbum:      {},
		model.ExampleSingle:     {model.TagReleaseType: {"EP; live"}},
		model.ExampleSoundtrack: {model.TagReleaseType: {"album/Soundtrack"}, model.TagAlbumArtist: {model.VariousArtists}},
		model.ExampleSampler:    {model.TagAlbumArtist: {model.VariousArtists}, model.TagDiscTotal: {"2"}},
	} {
		if got := KindOf(tags); got != want {
			t.Errorf("%v: %s, want %s", tags, got, want)
		}
	}
}

// A rule is told apart from the one that did it; one behind a wider condition
// is dead for certain.
func TestWhichRule(t *testing.T) {
	rules, err := New(settings.Paths{Rules: []settings.PathRule{
		{When: map[string]string{"comp": "1"}, Path: "a/$title"},
		{When: map[string]string{"comp": "1", "genre": "Pop"}, Path: "b/$title"},
		{When: map[string]string{"comp": "1"}, Path: "c/$title"},
		{Path: "$albumartist/$title"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for n, want := range []int{0, 1, 1, 0} {
		if got := rules.ShadowedBy(n + 1); got != want {
			t.Errorf("rule %d is shadowed by %d, want %d", n+1, got, want)
		}
	}
	for _, c := range []struct{ first, second string }{{"pop", "pop rock"}, {"pop rock", "pop"}} {
		rules, err := New(settings.Paths{Rules: []settings.PathRule{
			{When: map[string]string{"genre": c.first}, Path: "a/$title"},
			{When: map[string]string{"genre": c.second}, Path: "b/$title"},
			{Path: "c/$title"},
		}})
		if err != nil {
			t.Fatal(err)
		}
		if got, want := rules.ShadowedBy(2) == 1, c.first == "pop"; got != want {
			t.Errorf("%q behind %q: %v", c.second, c.first, got)
		}
	}
	if _, n, err := rules.TrackBy(Invented(model.ExampleSampler), ".flac", nil, ""); n != 1 || err != nil || rules.Condition(n) != "comp: 1" || rules.Condition(4) != "" {
		t.Error(n, err)
	}
	if _, n, _ := rules.TrackBy(model.Tags{}, ".flac", nil, ""); n != 0 {
		t.Error("a rule for no tags:", n)
	}
}
