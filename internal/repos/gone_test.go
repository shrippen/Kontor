package repos

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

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
	go func() { done <- forgetGone(t.Context(), d, "checked AS c", sameFile) }()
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

// Kontor is stopped meanwhile: the rest waits for the next run, and the stop does not wait
// for the rest.
func TestForgetGoneStops(t *testing.T) {
	d := testkit.Database(t)
	fill := fmt.Sprintf(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < %d)
		INSERT INTO checked (folder, name, size, changed, damage) SELECT 'A/One', i, 1, 1, '' FROM n`, 3*goneBatch)
	if _, err := d.Exec(fill); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := forgetGone(ctx, d, "checked AS c", sameFile)
	var left int
	if scan := d.QueryRow("SELECT count(*) FROM checked").Scan(&left); scan != nil {
		t.Fatal(scan)
	}
	if !errors.Is(err, context.Canceled) || left == 0 {
		t.Errorf("%v, %d rows left; want it to stop with some left", err, left)
	}
}

// Expired answers go by their key too: a walk over all of them held the lock for 0.9 s each
// hour in a large library. One asked anew meanwhile stays.
func TestExpireByKey(t *testing.T) {
	d := testkit.Database(t)
	now := time.Now()
	old, answers := now.Add(-time.Hour), NewAnswers(d)
	for _, request := range []string{"old", "renewed"} {
		if err := answers.Set("mb", request, "{}", old); err != nil {
			t.Fatal(err)
		}
	}
	between := testkit.Between(t, d, "SELECT service, request", func() {
		if err := answers.Set("mb", "renewed", "{}", now); err != nil {
			t.Error(err)
		}
	})
	if err := NewAnswers(between).Expire(t.Context(), Since{Found: old, Missed: old}); err != nil {
		t.Fatal(err)
	}

	left, err := collect(d, "SELECT request FROM answers", nil, single[string])
	if err != nil || !slices.Equal(left, []string{"renewed"}) {
		t.Errorf("left %v, %v", left, err)
	}
}

// Another holds the lock of the writer while Kontor is stopped: the stop does not wait for it.
func TestDropStopsWaiting(t *testing.T) {
	d := testkit.Database(t)
	other, err := d.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer other.Rollback()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	done := make(chan error, 1)
	go func() { done <- dropEach(ctx, d, "DELETE FROM heard WHERE folder = ?", [][]any{{"A/One"}}) }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("deleted without the lock")
		}
	case <-time.After(5 * time.Second):
		t.Error("still waits for the lock")
	}
}
