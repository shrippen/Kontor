package inbox

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	"github.com/ncruces/go-sqlite3"
	"github.com/ncruces/go-sqlite3/driver"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/services/prepare"
	"kontor/internal/testkit"
)

// statements counts what d runs from now on. All goes through one connection,
// which counts for itself.
func statements(t *testing.T, d *sql.DB) *int {
	t.Helper()
	d.SetMaxOpenConns(1)
	conn, err := d.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	n := new(int)
	err = conn.Raw(func(c any) error {
		return c.(driver.Conn).Raw().Trace(sqlite3.TRACE_STMT, func(sqlite3.TraceEvent, any, any) error {
			*n++
			return nil
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// Folders without a preview cost the inbox page no query each: as many for a
// hundred of them as for one. A folder with a preview is still read by itself.
func TestResultsQueries(t *testing.T) {
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	matches := repos.NewMatches(d)
	service := change.New(repos.NewChanges(d), repos.NewMark(d), apply.New(folders, apply.Writable), folders)
	s := newService(folders, nil, nil, service, matches, repos.NewAlbums(d), prepare.Rules{}, jobs.New())
	served(t, s)
	n := statements(t, d)

	stored := 0
	asked := func(inbox int) int {
		t.Helper()
		for ; stored < inbox; stored++ {
			if err := matches.Set(model.Found{Folder: fmt.Sprintf("preview/open %d", stored)}); err != nil {
				t.Fatal(err)
			}
		}
		before := *n
		got, err := s.Results()
		if err != nil || len(got) != inbox || !got[0].Askable {
			t.Fatalf("%d rows: %v", len(got), err)
		}
		return *n - before
	}

	if one, many := asked(1), asked(100); one == 0 || many != one {
		t.Errorf("%d queries for one folder, %d for a hundred", one, many)
	}
}
