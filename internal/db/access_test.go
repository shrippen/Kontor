package db

import (
	"database/sql"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"testing"
)

// access is who gets in: the password, then the tokens, then the sessions.
func access(t *testing.T, path string) []string {
	t.Helper()
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	rows, err := d.Query(`SELECT value FROM (
		SELECT 1 AS place, value FROM meta WHERE name = 'password'
		UNION ALL SELECT 2, name || ' ' || hash || ' ' || may || ' ' || person FROM api_tokens
		UNION ALL SELECT 3, 'signed in ' || token FROM sessions) ORDER BY place, value`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var one string
		if err := rows.Scan(&one); err != nil {
			t.Fatal(err)
		}
		out = append(out, one)
	}
	return out
}

func must(t *testing.T, d *sql.DB, queries ...string) {
	t.Helper()
	for _, query := range queries {
		if _, err := d.Exec(query); err != nil {
			t.Fatal(query, err)
		}
	}
}

// granted is a database of these grants, closed.
func granted(t *testing.T, path string, queries ...string) {
	t.Helper()
	d := marked(t, path, "x")
	must(t, d, queries...)
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
}

const (
	addPassword = "INSERT INTO meta (name, value) VALUES ('password', 'new')"
	addTokens   = "INSERT INTO api_tokens (id, name, hash, created, may, person) VALUES (1, 'phone', 'h1', 5, 'read', ''), (3, 'made since', 'h3', 7, 'write', 'ann')"
	addSession  = "INSERT INTO sessions (token, created) VALUES ('now', 6)"
)

// beforeTokens is the number of migrations before that of the table of tokens.
const beforeTokens = 52

// aged is a database of the first migrations only.
func aged(t *testing.T, path string, first int, queries ...string) {
	t.Helper()
	d, err := sql.Open("sqlite3", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names[:first] {
		script, err := migrations.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		must(t, d, string(script))
	}
	must(t, d, append(queries, fmt.Sprintf("PRAGMA user_version = %d", first))...)
}

// An old copy must not let in again whom the owner shut out since: password
// and tokens stay as they are now, and everyone is signed out.
func TestRestoreKeepsAccess(t *testing.T) {
	old := []string{
		"INSERT INTO meta (name, value) VALUES ('password', 'old')",
		"INSERT INTO api_tokens (id, name, hash, created) VALUES (1, 'phone', 'h1', 5), (2, 'revoked', 'h2', 5)",
		"INSERT INTO sessions (token, created) VALUES ('ended', 5)",
	}
	now := []string{"new", "made since h3 write ann", "phone h1 read "}
	for name, test := range map[string]struct {
		first  int      // of the migrations the copy has, 0: all
		now    []string // nil: no database
		spoilt bool
		access Access
		want   []string
	}{
		"as now":                        {0, []string{addPassword, addTokens, addSession}, false, Access{FromReplaced, 2}, now},
		"none revoked":                  {0, []string{addPassword}, false, Access{FromReplaced, 0}, []string{"new"}},
		"a copy from before the tokens": {beforeTokens, []string{addPassword, addTokens}, false, Access{FromReplaced, 2}, now},
		"tokens without rights": {
			0, []string{
				addPassword, "INSERT INTO api_tokens (id, name, hash, created) VALUES (1, 'phone', 'h1', 5)",
				"ALTER TABLE api_tokens DROP COLUMN may", "ALTER TABLE api_tokens DROP COLUMN person",
			}, false, Access{FromReplaced, 1}, []string{"new", "phone h1 read "},
		},
		"no password now": {0, []string{addTokens}, false, Access{FromCopy, 2}, []string{"old", now[1], now[2]}},
		"no database":     {0, nil, false, Access{FromCopy, 0}, []string{"old"}},
		"now damaged":     {0, []string{addPassword, addTokens}, true, Access{FromCopy, 0}, []string{"old"}},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path, from := filepath.Join(dir, "kontor.db"), filepath.Join(dir, "copy.db")
			if test.first > 0 {
				aged(t, from, test.first, old[0], old[2])
			} else {
				granted(t, from, old...)
			}
			if test.now != nil {
				granted(t, path, test.now...)
			}
			if test.spoilt {
				spoil(t, path)
			}
			_, got, err := Restore(path, from, restoreDay)
			if err != nil {
				t.Fatal(err)
			}
			if got != test.access {
				t.Errorf("said %v, want %v", got, test.access)
			}
			if got := access(t, path); !slices.Equal(got, test.want) {
				t.Errorf("gets in: %q, want %q", got, test.want)
			}
		})
	}
}
