package checks

import (
	"slices"
	"strings"
	"testing"

	"kontor/internal/model"
)

// told writes suggestions as "name(seed seed)".
func told(found []model.Similar) (out []string) {
	for _, f := range found {
		out = append(out, f.Artist.Name+"("+strings.Join(f.Because, " ")+")")
	}
	return out
}

func TestSimilar(t *testing.T) {
	ann := model.Seed{ID: "a", Name: "Ann", Weight: Weight(50)}
	bo := model.Seed{ID: "b", Name: "Bo", Weight: Weight(50)}
	loud := model.Seed{ID: "l", Name: "Loud", Weight: Weight(1000)}
	named := func(names ...string) (out []model.Artist) {
		for _, n := range names {
			out = append(out, model.Artist{Name: n})
		}
		return out
	}
	there := NewArtists()
	there.Add("own", "The Own")
	there.Add("", "AC/DC")

	for name, c := range map[string]struct {
		seeds   []model.Seed
		answers []model.SimilarAnswer
		want    []string
	}{
		"two quiet seeds beat a loud one": {
			[]model.Seed{ann, bo, loud},
			[]model.SimilarAnswer{{Seed: "l", Artists: named("Fog")}, {Seed: "a", Artists: named("Sea")}, {Seed: "b", Artists: named("Sea")}},
			[]string{"Sea(Ann Bo)", "Fog(Loud)"}},
		"the rank counts": {
			[]model.Seed{ann},
			[]model.SimilarAnswer{{Seed: "a", Artists: named("Sea", "Fog")}},
			[]string{"Sea(Ann)", "Fog(Ann)"}},
		"two sources lift, the name finds the ID": {
			[]model.Seed{ann},
			[]model.SimilarAnswer{{Seed: "a", Artists: []model.Artist{{ID: "1", Name: "Fog"}, {ID: "2", Name: "Sea"}}}, {Seed: "a", Artists: named("SEA")}},
			[]string{"Sea(Ann)", "Fog(Ann)"}},
		"namesakes take no bare name": {
			[]model.Seed{ann},
			[]model.SimilarAnswer{{Seed: "a", Artists: []model.Artist{{ID: "1", Name: "Fog"}, {ID: "2", Name: "Fog"}}}, {Seed: "a", Artists: named("Fog")}},
			[]string{"Fog(Ann)", "Fog(Ann)"}},
		"what is there, in another spelling": {
			[]model.Seed{ann},
			[]model.SimilarAnswer{{Seed: "a", Artists: []model.Artist{{ID: "own", Name: "Else"}, {ID: "9", Name: "the own"}, {Name: "ac dc"},
				{Name: "Various Artists"}, {ID: model.VariousArtistsID, Name: "VA"}}}},
			nil},
		"a seed that left": {[]model.Seed{ann}, []model.SimilarAnswer{{Seed: "gone", Artists: named("Fog")}}, nil},
		"empty sources":    {[]model.Seed{ann}, []model.SimilarAnswer{{Seed: "a"}}, nil},
		"nothing":          {nil, nil, nil},
	} {
		if got := told(Similar(c.seeds, c.answers, there)); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// A suggestion names at most three seeds, the strongest first.
func TestSimilarBecause(t *testing.T) {
	var seeds []model.Seed
	var answers []model.SimilarAnswer
	for i, name := range []string{"A", "B", "C", "D"} {
		seeds = append(seeds, model.Seed{ID: name, Name: name, Weight: float64(i + 1)})
		answers = append(answers, model.SimilarAnswer{Seed: name, Artists: []model.Artist{{Name: "Fog"}}})
	}
	if got := told(Similar(seeds, answers, NewArtists())); !slices.Equal(got, []string{"Fog(D C B)"}) {
		t.Error(got)
	}
}

func TestWeight(t *testing.T) {
	if Weight(0) <= 0 || Weight(1000) > 10*Weight(0) || Weight(2) <= Weight(1) {
		t.Error(Weight(0), Weight(1), Weight(1000))
	}
}

func TestMissing(t *testing.T) {
	album := func(id, title, date string, secondary ...string) model.ReleaseGroup {
		return model.ReleaseGroup{ID: id, Title: title, Type: model.KindAlbum, FirstDate: date, Secondary: secondary}
	}
	lists := map[string][]model.ReleaseGroup{
		"a": {album("1", "Old", "1999"), album("2", "New", "2020-03-01"), album("3", "Live", "2001", "Live"),
			album("4", "Soon", "2027"), album("5", "This Year", "2026"), album("6", "No Date", ""),
			{ID: "7", Title: "Single", Type: "Single", FirstDate: "2000"}, album("8", "Owned", "2000"), album("9", "Own Title!", "2000")},
		"b": {album("10", "Bo's", "2000")},
		"z": {album("11", "Not ours", "2000")},
	}
	owned := Collection{Groups: map[string]bool{"8": true}, Titles: map[string]bool{TitleOf("a", "own title"): true}}
	artists := []model.Seed{{ID: "a", Name: "Ann", Weight: 1}, {ID: "b", Name: "Bo", Weight: 2}}

	var got []string
	for _, m := range Missing(lists, artists, owned, "2026-12-27") {
		got = append(got, m.Artist+" "+m.Group.Title)
	}
	if want := []string{"Bo Bo's", "Ann New", "Ann Old"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}

	// An album of two artists of the collection is listed once, with the
	// better liked.
	lists["b"] = append(lists["b"], lists["a"][0])
	if found := Missing(lists, artists, owned, "2026-12-27"); len(found) != 3 || found[1].Artist != "Bo" || found[1].Group.ID != "1" {
		t.Errorf("%+v", found)
	}
}
