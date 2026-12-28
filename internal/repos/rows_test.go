package repos

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/testkit"
)

// overflowsSecond gives one row, then fails: SQLite cannot make the smallest
// number positive.
const overflowsSecond = `SELECT abs(n), abs(n) FROM (SELECT 1 AS n UNION ALL SELECT -9223372036854775808)`

func TestLaterRowFails(t *testing.T) {
	db := testkit.Database(t)

	read := 0
	err := eachRow(db, overflowsSecond, nil, func(scanner) error {
		read++
		return nil
	})
	if err == nil || read != 1 {
		t.Fatalf("eachRow: %d rows, error %v", read, err)
	}

	listed, err := collect(db, overflowsSecond, nil, func(row scanner) (int, error) {
		n, _, err := pair[int, int](row)
		return n, err
	})
	if err == nil || listed != nil {
		t.Errorf("collect: %v, error %v", listed, err)
	}

	byKey, err := keyed(db, overflowsSecond, nil, pair[int, int])
	if err == nil || byKey != nil {
		t.Errorf("keyed: %v, error %v", byKey, err)
	}

	groups, err := grouped(db, overflowsSecond, nil, pair[int, int])
	if err == nil || groups != nil {
		t.Errorf("grouped: %v, error %v", groups, err)
	}
}

// Without rows a list is nil and a map is empty, as callers have it.
func TestNoRows(t *testing.T) {
	db := testkit.Database(t)
	const none = `SELECT 1, 1 WHERE 0`

	listed, err := collect(db, none, nil, single[int])
	if err != nil || listed != nil {
		t.Errorf("collect: %#v, error %v", listed, err)
	}

	byKey, err := keyed(db, none, nil, pair[int, int])
	if err != nil || byKey == nil || len(byKey) != 0 {
		t.Errorf("keyed: %#v, error %v", byKey, err)
	}

	groups, err := grouped(db, none, nil, pair[int, int])
	if err != nil || groups == nil || len(groups) != 0 {
		t.Errorf("grouped: %#v, error %v", groups, err)
	}
}

// Only rows.go walks over rows, so that no query can forget rows.Err.
func TestOnlyRowsGoWalks(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}

	for _, file := range files {
		if file == "rows.go" || strings.HasSuffix(file, "_test.go") {
			continue
		}
		code, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(code), ".Next()") {
			t.Errorf("%s walks over rows itself: use eachRow or collect (rows.go)", file)
		}
	}
}
