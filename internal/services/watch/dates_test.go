package watch

import (
	"database/sql"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"kontor/internal/checks"
	"kontor/internal/db"
	"kontor/internal/model"
)

// allDates is the query Dates was before it took the groups asked for.
func allDates(t *testing.T, d *sql.DB) map[string][]string {
	t.Helper()
	rows, err := d.Query(`SELECT DISTINCT d.group_id, d.date FROM discography d
		JOIN watched w ON w.artist_id = d.artist_id WHERE d.date <> ''
		AND d.group_id IN (SELECT group_id FROM discography GROUP BY group_id HAVING min(date) <> max(date))`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	out := map[string][]string{}
	for rows.Next() {
		var id, date string
		if err := rows.Scan(&id, &date); err != nil {
			t.Fatal(err)
		}
		out[id] = append(out[id], date)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// mixed keeps random lists of artists and labels that share releases, hides
// some and stops watching some; it returns the IDs of all.
func mixed(t *testing.T, w *world, r *rand.Rand) []string {
	t.Helper()
	dates := []string{"", "", ago(800), ago(400), ago(40), ago(3), ago(-30), ago(3)[:4], ago(3)[:7], ago(40)[:7], ago(400)[:4], ago(-400)[:4]}
	var ids []string
	for i := range 6 {
		id := fmt.Sprintf("aaaaaaaa-0000-0000-0000-%012d", i+1)
		ids = append(ids, id)
		var list []model.ReleaseGroup
		for n := range 8 {
			g := album(fmt.Sprint(n+1), pick(r, dates...))
			g.Artist = "Ann"
			if r.IntN(2) > 0 {
				list = append(list, g)
			}
		}
		w.keep(t, model.Watched{ID: id, Kind: pick(r, model.WatchArtist, model.WatchLabel), Name: fmt.Sprint("Watched ", i), Since: pick(r, ago(900), ago(500), ago(60), ago(1)),
			Kinds: []string{model.KindAlbum}, Mode: model.WatchTell, Quality: model.QualityHiRes}, list...)
	}

	if err := w.store.SetSeen([]string{album(fmt.Sprint(1+r.IntN(8)), "").ID}, model.NewsHidden, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if r.IntN(4) > 0 {
			continue
		}
		if err := w.store.Remove(id); err != nil {
			t.Fatal(err)
		}
	}
	return ids
}

// sameNews checks the news against those with the dates of all groups.
func sameNews(t *testing.T, w *world, dates map[string][]string) {
	t.Helper()
	now := time.Now()
	watched, groups, _, known, err := w.basis(nil, now)
	if err != nil {
		t.Fatal(err)
	}
	fresh, announced := checks.ShownNews(watched, groups, known, dates)
	_, gotFresh, gotAnnounced, err := w.shown(nil, now)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotFresh, fresh) || !reflect.DeepEqual(gotAnnounced, announced) {
		t.Errorf("news %+v and %+v, want %+v and %+v", gotFresh, gotAnnounced, fresh, announced)
	}
}

// samePage checks the releases of one against those with the dates of all
// groups, and returns how many dates were lent.
func samePage(t *testing.T, w *world, id string, dates map[string][]string) int {
	t.Helper()
	groups, err := w.store.GroupsOf(id)
	if err != nil {
		t.Fatal(err)
	}
	own := slices.Clone(groups)
	checks.Lend(groups, dates)
	want, _ := checks.Discography(groups, checks.Known{Today: today()})

	page, err := w.Discography(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, section := range page.Sections {
		for i := range section.Works {
			section.Works[i].Dateless = false // not of the dates lent
		}
	}
	if !reflect.DeepEqual(page.Sections, want) {
		t.Errorf("page of %s: %+v, want %+v", id, page.Sections, want)
	}

	lent := 0
	for i := range groups {
		if groups[i].FirstDate != own[i].FirstDate {
			lent++
		}
	}
	return lent
}

// Over random stocks the dates of the asked groups show the same as the
// dates of all.
func TestDatesRandom(t *testing.T) {
	lent := 0
	for seed := range uint64(150) {
		w := newWorld(t)
		ids := mixed(t, w, rand.New(rand.NewPCG(seed, 2)))
		d, err := db.Open(w.path)
		if err != nil {
			t.Fatal(err)
		}
		dates := allDates(t, d)
		d.Close()

		sameNews(t, w, dates)
		for _, id := range ids {
			lent += samePage(t, w, id, dates)
		}
		if t.Failed() {
			t.Fatal("seed", seed)
		}
	}

	if lent == 0 {
		t.Error("no stock lends a date")
	}
}
