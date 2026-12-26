package fetch_test

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/fetch"
)

const (
	secretAddress = "https://example.org/album?id=7&token=hunter2token"
	cutAddress    = "https://example.org/album?id=7"
	// unshown is what the log says in place of a foreign text.
	unshown = "not shown: the address may hold a key"
)

// dump is every value of every table.
func (r *rig) dump() string {
	r.t.Helper()
	tables, err := r.db.Query("SELECT m.name, p.name FROM sqlite_schema m, pragma_table_info(m.name) p WHERE m.type = 'table'")
	check(r.t, err)
	var columns [][2]string
	for tables.Next() {
		var column [2]string
		check(r.t, tables.Scan(&column[0], &column[1]))
		columns = append(columns, column)
	}
	check(r.t, tables.Err())

	var out strings.Builder
	for _, column := range columns {
		var values string
		err := r.db.QueryRow(`SELECT coalesce(group_concat(CAST("` + column[1] + `" AS TEXT), ' '), '') FROM "` + column[0] + `"`).Scan(&values)
		check(r.t, err)
		out.WriteString(column[0] + "." + column[1] + ": " + values + "\n")
	}
	return out.String()
}

// leaks names the lines of text that show the key.
func leaks(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, "hunter2token") {
			out = append(out, line)
		}
	}
	return out
}

// A key in the address the owner gave stays only as long as a new try needs
// it; an error that quotes it never shows it. The tables are read, not the
// file: SQLite leaves old bytes in its free space.
func TestAddressKeepsNoKey(t *testing.T) {
	var log logs
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })

	r := newRig(t, "one")
	r.write("one", "fail", "no "+secretAddress+" for hunter2token")
	r.start("", fetch.Fetching)
	check(t, r.s.Address(secretAddress))
	failed := r.ended(model.DownloadFailed)
	if failed.URL != secretAddress {
		t.Errorf("a new try needs the address: %q", failed.URL)
	}
	if shown := leaks(failed.Note.Reasons[0].Text + "\n" + log.String()); len(shown) > 0 {
		t.Errorf("the key shows: %q", shown)
	}

	r.remove("one", "fail")
	check(t, r.s.Retry(failed.ID))
	if done := r.ended(model.DownloadDone); done.URL != cutAddress {
		t.Errorf("done: %q", done.URL)
	}
	r.stop()
	r.stop = func() {}
	if shown := leaks(r.dump() + log.String()); len(shown) > 0 {
		t.Errorf("the key shows: %q", shown)
	}
}

// quoted fetches an address with a plugin that fails with this message; it
// returns the download and the log.
func quoted(t *testing.T, address, said string) (*rig, fetch.Item, string) {
	t.Helper()
	var log logs
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })

	r := newRig(t, "one")
	r.write("one", "fail", said)
	r.start("", fetch.Fetching)
	check(t, r.s.Address(address))
	got := r.ended(model.DownloadFailed)
	r.stop()
	r.stop = func() {}
	return r, got, log.String()
}

// However a plugin quotes a key, nothing of its message is kept or logged.
func TestAddressKeyQuoted(t *testing.T) {
	const page = "https://example.org/a"
	for name, c := range map[string]struct{ query, said, part string }{
		"as it is":             {"?token=hunter2token", "bad hunter2token", "hunter2"},
		"one value in another": {"?user=arian12&token=arian12-9f8e7d", "bad token arian12-9f8e7d", "9f8e7d"},
		"encoded in part":      {"?sig=ab%2fcdefgh1234==", "404 for url: " + page + "?sig=ab%2Fcdefgh1234==", "cdefgh"},
		"shortened by itself":  {"?token=hunter2tokenABCDEFGH", page + "?token=hunter2tok...", "hunter2"},
		"short":                {"?t=k3y9z#top", "bad k3y9z", "k3y9z"},
		"in a fragment":        {"#access_token=hunter2token&state=1", "bad hunter2token", "hunter2"},
		// The quote makes the answer no JSON, so stderr is shown; its end
		// is kept, and the cut falls into the key.
		"cut by the driver": {"?token=hunter2tokenABCDEFGH", `"hunter2tokenABCDEFGH` + strings.Repeat("x", 4086), "ABCDEFGH"},
	} {
		t.Run(name, func(t *testing.T) {
			r, got, log := quoted(t, page+c.query, c.said)
			// The address itself stays for a new try.
			var kept []string
			for _, line := range strings.Split(r.dump(), "\n") {
				if !strings.HasPrefix(line, "downloads.url:") {
					kept = append(kept, line)
				}
			}
			for _, line := range append(kept, strings.Split(log, "\n")...) {
				if strings.Contains(line, c.part) {
					t.Errorf("%q shows: %.200s", c.part, line)
				}
			}
			// Kontor's own words stay.
			if len(got.Note.Reasons) != 1 || !slices.Contains([]string{"", "ended without done"}, got.Note.Reasons[0].Text) {
				t.Errorf("%+v", got.Note.Reasons)
			}
			if !strings.Contains(log, `msg="a plugin failed" plugin=one`) {
				t.Errorf("log: %s", log)
			}
		})
	}
}

// Without a key in the address the message is kept as before.
func TestAddressWithoutKeyKeepsMessage(t *testing.T) {
	_, got, log := quoted(t, cutAddress, "out of order")
	if len(got.Note.Reasons) != 1 || !strings.Contains(got.Note.Reasons[0].Text, "out of order") || !strings.Contains(log, "out of order") {
		t.Errorf("%+v %s", got.Note.Reasons, log)
	}
}

// Why a handover failed may name files the plugin named after the address.
func TestAddressHandoverNamesNoPath(t *testing.T) {
	var log logs
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })

	r := newRig(t, "one")
	// No folder can come into a file.
	check(t, os.WriteFile(filepath.Join(r.folders[model.RootInbox], model.LaneAuto), nil, 0o644))
	r.start("", fetch.Fetching)
	check(t, r.s.Address(secretAddress))
	held := r.ended(model.DownloadHeld)
	r.stop()
	r.stop = func() {}
	want := []model.Flaw{{Kind: model.FlawHandover, Plugin: "one", Text: "not a directory"}}
	if !slices.Equal(held.Note.Reasons, want) || strings.Contains(log.String(), "inbox/"+model.LaneAuto) {
		t.Errorf("%+v %s", held.Note.Reasons, log.String())
	}
}

// A held download keeps the address; handed over, it is done and cut.
func TestHandedAddressIsCut(t *testing.T) {
	r := newRig(t, "one")
	r.music("one", 1)
	r.start("", fetch.Fetching)
	check(t, r.s.Address(secretAddress))
	held := r.ended(model.DownloadHeld)
	if held.URL != secretAddress {
		t.Errorf("held: %q", held.URL)
	}
	// As stored before messages were dropped.
	_, err := r.db.Exec("UPDATE downloads SET note = note || ?", "    - kind: plugin\n      text: no hunter2token\n")
	check(t, err)
	check(t, r.s.Hand(held.ID))
	done := r.ended(model.DownloadDone)
	if done.URL != cutAddress {
		t.Errorf("done: %q", done.URL)
	}
	if shown := leaks(r.dump()); len(shown) > 0 || len(done.Note.Reasons) != 2 {
		t.Errorf("%q, %+v", shown, done.Note.Reasons)
	}
}

// An old address that cannot be cut does not stop what was interrupted from
// going on.
func TestCutFailsAndGoesOn(t *testing.T) {
	r := newRig(t, "one")
	r.start("", fetch.Fetching)
	check(t, r.s.Address(cutAddress))
	r.ended(model.DownloadDone)
	r.stop()
	r.stop = func() {}
	_, err := r.db.Exec("UPDATE downloads SET url = ?", secretAddress)
	check(t, err)
	_, err = r.db.Exec("CREATE TRIGGER stay BEFORE UPDATE OF url ON downloads WHEN old.state = 'done' BEGIN SELECT RAISE(ABORT, 'no'); END")
	check(t, err)
	_, err = repos.NewDownloads(r.db).Add(model.Download{Artist: "Bo", Title: "Rain", State: model.DownloadRunning})
	check(t, err)

	r.start("", fetch.Fetching)
	r.until("the interrupted one ends", func(v fetch.View) bool { return len(v.Queue) == 0 })
}

// What was done before the address was cut is cut at the next start.
func TestOldAddressIsCut(t *testing.T) {
	r := newRig(t, "one")
	r.start("", fetch.Fetching)
	check(t, r.s.Address(cutAddress))
	r.ended(model.DownloadDone)
	r.stop()
	_, err := r.db.Exec("UPDATE downloads SET url = ?, note = ?", secretAddress,
		"reasons:\n  - kind: plugin\n    text: no hunter2tok\n")
	check(t, err)

	r.start("", fetch.Fetching)
	if shown := leaks(r.dump()); len(shown) > 0 {
		t.Errorf("the key shows: %q", shown)
	}
	// Its texts may quote the key in any way: they are emptied.
	got := r.view().Past[0]
	if got.URL != cutAddress || len(got.Note.Reasons) != 1 || got.Note.Reasons[0].Text != "" {
		t.Errorf("%q, %+v", got.URL, got.Note.Reasons)
	}
}

// Where a step of Kontor's own fails, the log names it, and both show the
// cause without a path or other foreign text.
func TestAddressStepFails(t *testing.T) {
	// Its download is gone before it is checked.
	gone := func(r *rig) { check(r.t, os.RemoveAll(filepath.Join(r.config, "staging", "1-new"))) }
	// A folder that is in the way of what is to be kept.
	inTheWay := func(r *rig) {
		for _, folder := range []string{"1/a", "1-old/x"} {
			check(r.t, os.MkdirAll(filepath.Join(r.config, "staging", folder), 0o755))
		}
	}
	// No folder can come into a file.
	noInbox := func(r *rig) {
		check(r.t, os.WriteFile(filepath.Join(r.folders[model.RootInbox], model.LaneAuto), nil, 0o644))
	}
	short := func(r *rig) { r.music("one", 1) }

	for name, c := range map[string]failing{
		"library": {before: func(r *rig) {
			_, err := r.db.Exec("DROP TABLE track_tags")
			check(r.t, err)
		}, step: "look for the album in the library", want: unshown, stored: true},
		"staging": {before: func(r *rig) {
			check(r.t, os.WriteFile(filepath.Join(r.config, "staging"), nil, 0o644))
		}, step: "make the staging folder", want: "not a directory", stored: true},
		"check":     {loaded: gone, step: "check a download", want: "no such file or directory", stored: true},
		"keep":      {loaded: inTheWay, step: "keep a download", want: "file exists", stored: true},
		"keep held": {before: short, loaded: inTheWay, step: "keep a held download", want: "file exists", stored: true},
		"hand over anyway": {before: short, after: func(r *rig, id int64) {
			noInbox(r)
			check(r.t, r.s.Hand(id))
		}, step: "hand a download to the inbox", want: "not a directory", stored: true},
		"look after a crash": {before: short, after: func(r *rig, _ int64) {
			r.stop()
			noInbox(r)
			_, err := r.db.Exec("UPDATE downloads SET state = ?, folder = 'auto/Ann - Fog'", model.DownloadRunning)
			check(r.t, err)
			r.start("", fetch.Fetching)
		}, step: "look for a download in the inbox", want: "not a directory"},
	} {
		t.Run(name, c.run)
	}
}

// failing is one step of a download with a key that goes wrong.
type failing struct {
	before func(*rig)
	// loaded is done while the plugin has put its files and still runs; it
	// cannot do such things itself, shut into its folders.
	loaded func(*rig)
	after  func(*rig, int64) // what is done with the held download
	step   string
	want   string // the cause the log shows
	stored bool   // the download keeps it too
}

func (c failing) run(t *testing.T) {
	var log logs
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })

	r := newRig(t, "one")
	if c.before != nil {
		c.before(r)
	}
	if c.loaded != nil {
		r.write("one", "wait", "")
	}
	r.start("", fetch.Fetching)
	check(t, r.s.Address(secretAddress))
	if c.loaded != nil {
		r.loading()
		c.loaded(r)
		r.remove("one", "wait")
	}
	r.until("it ends", func(v fetch.View) bool { return len(v.Queue) == 0 && len(v.Held)+len(v.Past) > 0 })
	if c.after != nil {
		c.after(r, 1)
		r.until("it ends again", func(v fetch.View) bool { return len(v.Queue) == 0 && len(v.Held) == 1 })
	}
	r.stop()
	r.stop = func() {}

	line := `msg="` + c.step + `" id=1 err=` + fmt.Sprintf("%q", c.want)
	if !strings.Contains(log.String(), line) {
		t.Errorf("log lacks %s: %s", line, log.String())
	}
	if !c.stored {
		return
	}
	want := c.want
	if want == unshown {
		want = ""
	}
	got, err := repos.NewDownloads(r.db).Get(1)
	check(t, err)
	reasons := got.Note.Reasons
	if len(reasons) == 0 || reasons[len(reasons)-1].Text != want {
		t.Errorf("want %q: %+v", want, reasons)
	}
}
