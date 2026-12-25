package watch

import (
	"context"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/checks"
	"kontor/internal/model"
)

// ago is the day so many days before today.
func ago(days int) string { return time.Now().AddDate(0, 0, -days).Format(model.DateFormat) }

// keep watches one and keeps what its list says.
func (w *world) keep(t *testing.T, one model.Watched, groups ...model.ReleaseGroup) {
	t.Helper()
	if err := w.store.Add(one); err != nil {
		t.Fatal(err)
	}
	if err := w.store.SetGroups(one.ID, groups, model.ListWhole, time.Now()); err != nil {
		t.Fatal(err)
	}
}

// handOver tells and fetches what is new, without asking for the lists.
func (w *world) handOver(t *testing.T) {
	t.Helper()
	w.getter.ready = true
	if err := w.tellNews(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := w.fetchNew(time.Now()); err != nil {
		t.Fatal(err)
	}
}

// dateOf is what the page of one says of its first release.
func (w *world) dateOf(t *testing.T, id string) string {
	t.Helper()
	page, err := w.Discography(id)
	if err != nil || len(page.Sections) == 0 {
		t.Fatalf("%+v, %v", page, err)
	}
	return page.Sections[0].Works[0].Group.FirstDate
}

// Telling and fetching go by the date of each list; only the pages take over
// what another list knows, where a list has no date or a vaguer one.
func TestLentOnlyShown(t *testing.T) {
	year := time.Now().Format("2006")
	reissue := ago(3)
	for _, c := range []struct {
		name, ann, label    string
		annMode, labelMode  model.WatchMode
		annKind             string
		told, queued, fresh int
		annPage, labelPage  string
	}{
		{"a label brings out an old album", "1999", reissue, model.WatchTell, model.WatchFetch, model.KindAlbum, 1, 1, 1, "1999", reissue},
		{"the artist watched for EPs", "1999", reissue, model.WatchTell, model.WatchFetch, model.KindEP, 1, 1, 1, "1999", reissue},
		{"both only tell", "1999", reissue, model.WatchTell, model.WatchTell, model.KindAlbum, 1, 0, 1, "1999", reissue},
		{"no date to fetch by", "", reissue, model.WatchFetch, model.WatchTell, model.KindAlbum, 1, 0, 1, reissue, reissue},
		{"a vague date is named closer", year, reissue, model.WatchTell, model.WatchTell, model.KindAlbum, 1, 0, 1, reissue, reissue},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.ann == year && !strings.HasPrefix(c.label, year) {
				t.Skip("the reissue was last year")
			}
			w := newWorld(t)
			g := album("1", c.ann)
			w.keep(t, model.Watched{ID: ann, Kind: model.WatchArtist, Name: "Ann", Since: ago(900), Kinds: []string{c.annKind}, Mode: c.annMode, Quality: model.QualityHiRes}, g)
			g.FirstDate, g.Artist = c.label, "Ann"
			w.keep(t, model.Watched{ID: bo, Kind: model.WatchLabel, Name: "Harbour", Since: ago(60), Kinds: []string{model.KindAlbum}, Mode: c.labelMode, Quality: model.QualityHiRes}, g)
			w.handOver(t)

			count, err := w.Fresh()
			if err != nil {
				t.Fatal(err)
			}
			page, err := w.Overview()
			if err != nil {
				t.Fatal(err)
			}
			if len(w.outbox.sent) != c.told || len(w.getter.queued) != c.queued || count.All != c.fresh || len(page.Fresh) != c.fresh {
				t.Errorf("told %q, queued %q, tile %d, news %d", w.outbox.sent, w.getter.queued, count.All, len(page.Fresh))
			}
			if a, l := w.dateOf(t, ann), w.dateOf(t, bo); a != c.annPage || l != c.labelPage {
				t.Errorf("pages say %q and %q", a, l)
			}
		})
	}
}

// pick takes one of these.
func pick[T any](r *rand.Rand, of ...T) T { return of[r.IntN(len(of))] }

// stock watches three with random lists of four releases.
func stock(t *testing.T, w *world, r *rand.Rand) {
	t.Helper()
	dates := []string{"", "", ago(800), ago(400), ago(40), ago(3), ago(-30), ago(3)[:4], ago(3)[:7], ago(400)[:4], ago(-400)[:4]}
	for i, id := range []string{ann, bo, "aaaaaaaa-0000-0000-0000-000000000003"} {
		var list []model.ReleaseGroup
		for n := range 4 {
			g := album(fmt.Sprint(n+1), pick(r, dates...))
			g.Artist = "Ann"
			if r.IntN(3) > 0 {
				list = append(list, g)
			}
		}
		w.keep(t, model.Watched{ID: id, Kind: pick(r, model.WatchArtist, model.WatchLabel), Name: fmt.Sprint("Watched ", i), Since: pick(r, ago(900), ago(500), ago(60), ago(1)),
			Kinds: pick(r, []string{model.KindAlbum}, []string{model.KindAlbum, model.KindEP}, []string{model.KindEP}),
			Mode:  pick(r, model.WatchTell, model.WatchFetch), Quality: model.QualityHiRes}, list...)
	}
}

// ownNews is what each list's own dates make new, as before dates were lent.
func ownNews(t *testing.T, w *world) (told, queued []string) {
	t.Helper()
	watched, err := w.store.All()
	if err != nil {
		t.Fatal(err)
	}
	groups, err := w.store.Recent()
	if err != nil {
		t.Fatal(err)
	}
	fresh, _ := checks.News(watched, groups, checks.Known{Today: today()})
	for _, n := range fresh {
		told = append(told, n.Group.Title)
		if n.Out && n.By.Mode == model.WatchFetch {
			queued = append(queued, n.Group.Title)
		}
	}
	slices.Sort(told)
	slices.Sort(queued)
	return told, queued
}

// named are the titles of the releases among all that lines name.
func named(lines []string) (out []string) {
	all := strings.Join(lines, "\n")
	for n := range 4 {
		if title := album(fmt.Sprint(n+1), "").Title; strings.Contains(all, title) {
			out = append(out, title)
		}
	}
	return out
}

// onPages checks that count, news and the releases lacking a date do not
// contradict each other, and that what was told is listed.
func onPages(t *testing.T, w *world, told []string) {
	t.Helper()
	count, err := w.Fresh()
	if err != nil {
		t.Fatal(err)
	}
	page, err := w.Overview()
	if err != nil {
		t.Fatal(err)
	}
	listed, latest := map[string]string{}, ""
	for _, n := range slices.Concat(page.Fresh, page.Announced) {
		listed[n.Group.Title] = n.Group.ID
	}
	if len(page.Fresh) > 0 {
		latest = page.Fresh[0].Group.Title
	}
	if count.All != len(page.Fresh) || count.Latest != latest || count.Maybe != page.Maybe || len(listed) != len(page.Fresh)+len(page.Announced) {
		t.Errorf("tile %+v, news %d and %d, maybe %d", count, len(page.Fresh), len(page.Announced), page.Maybe)
	}
	for _, id := range listed {
		if page.Undated.Groups[id] {
			t.Error(id, "is listed and lacks a date")
		}
	}
	for _, title := range told {
		if listed[title] == "" {
			t.Error(title, "was told and is not listed among", slices.Sorted(maps.Keys(listed)))
		}
	}
}

// Over random stocks lending changes nothing of what is told and fetched, and
// the pages agree with each other.
func TestLentRandom(t *testing.T) {
	for seed := range uint64(150) {
		w := newWorld(t)
		stock(t, w, rand.New(rand.NewPCG(seed, 1)))
		told, queued := ownNews(t, w)
		w.handOver(t)

		var fetched []string
		for _, q := range w.getter.queued {
			fetched = append(fetched, strings.Split(q, " – ")[1])
		}
		slices.Sort(fetched)
		if got := named(w.outbox.sent); !slices.Equal(got, told) || !slices.Equal(fetched, queued) {
			t.Fatalf("seed %d: told %q, want %q; fetched %q, want %q", seed, got, told, fetched, queued)
		}
		onPages(t, w, told)
		if t.Failed() {
			t.Fatal("seed", seed)
		}
	}
}
