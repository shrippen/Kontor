package fetch_test

import (
	"log/slog"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/fetch"
)

const (
	secretAddress = "https://example.org/album?id=7&token=hunter2token"
	cutAddress    = "https://example.org/album?id=7"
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

// What was done before the address was cut is cut at the next start.
func TestOldAddressIsCut(t *testing.T) {
	r := newRig(t, "one")
	r.start("", fetch.Fetching)
	check(t, r.s.Address(cutAddress))
	r.ended(model.DownloadDone)
	r.stop()
	_, err := r.db.Exec("UPDATE downloads SET url = ?, note = ?", secretAddress,
		"reasons:\n  - kind: plugin\n    text: no "+secretAddress+"\n")
	check(t, err)

	r.start("", fetch.Fetching)
	if shown := leaks(r.dump()); len(shown) > 0 {
		t.Errorf("the key shows: %q", shown)
	}
	if got := r.view().Past[0].URL; got != cutAddress {
		t.Errorf("%q", got)
	}
}
