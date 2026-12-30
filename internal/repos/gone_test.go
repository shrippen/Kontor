package repos

import (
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
