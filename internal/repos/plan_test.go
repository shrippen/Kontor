package repos

import (
	"strings"
	"testing"

	"kontor/internal/testkit"
)

// Both halves of "folder or replaced folder" are looked up in an index: the
// whole history read takes milliseconds per folder.
func TestTraceUsesIndexes(t *testing.T) {
	d := testkit.Database(t)
	var plan strings.Builder
	err := eachRow(d, "EXPLAIN QUERY PLAN "+lastBrought, []any{"", "A/One", 0, 0, 0, 0, 0}, func(row scanner) error {
		var id, parent, unused int
		var line string
		err := row.Scan(&id, &parent, &unused, &line)
		plan.WriteString(line + "\n")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, index := range []string{"changes_folder", "changes_replaces"} {
		if !strings.Contains(plan.String(), index) {
			t.Errorf("no %s in\n%s", index, plan.String())
		}
	}
}
