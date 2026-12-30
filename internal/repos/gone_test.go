package repos

import (
	"fmt"
	"strings"
	"testing"

	"kontor/internal/testkit"
)

// Deleting goes by the key: a walk over the whole table would hold the lock of the writer
// for seconds, and the other checks of the night give up.
func TestDropGoneByKey(t *testing.T) {
	d := testkit.Database(t)
	for table, same := range map[string]string{"checked AS c": sameFile, "cutoffs AS c": sameCut, "prints AS p": samePrint, "heard AS h": sameHeard} {
		plan, err := collect(d, "EXPLAIN QUERY PLAN "+dropGone(table, same), []any{"A/One", "01.flac"}, func(row scanner) (string, error) {
			var id, parent, unused int
			var step string
			return step, row.Scan(&id, &parent, &unused, &step)
		})
		if err != nil || len(plan) == 0 {
			t.Fatalf("%s: %v %v", table, plan, err)
		}
		if all := strings.Join(plan, "; "); strings.Contains(all, "SCAN") {
			t.Errorf("%s: %s", table, all)
		}
	}
}

// Who waits for the lock gets it between two batches, not only after the last: a whole
// library that moved is many of them.
func TestForgetGoneLetsIn(t *testing.T) {
	d := testkit.Database(t)
	const batches = 12
	fill := fmt.Sprintf(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < %d)
		INSERT INTO checked (folder, name, size, changed, damage) SELECT 'A/One', i, 1, 1, '' FROM n`, batches*goneBatch)
	if _, err := d.Exec(fill); err != nil {
		t.Fatal(err)
	}
	left := func() (n int) {
		if err := d.QueryRow("SELECT count(*) FROM checked").Scan(&n); err != nil {
			t.Error(err)
		}
		return n
	}

	done := make(chan error, 1)
	go func() { done <- forgetGone(d, "checked AS c", sameFile) }()
	for left() == batches*goneBatch {
	}

	if _, err := d.Exec("DELETE FROM heard"); err != nil {
		t.Error(err)
	}
	if left() == 0 {
		t.Error("the other had to wait for the last batch")
	}
	if err := <-done; err != nil || left() != 0 {
		t.Errorf("%v, %d rows left", err, left())
	}
}
