package web

import (
	"fmt"
	"slices"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/inbox"
)

func albumRow(folder string) inboxRow {
	return inboxRow{Music: &inbox.Result{Found: model.Found{Folder: folder}}}
}

// Discs of a box are kin however the folder parts the name from the disc.
func TestInboxKin(t *testing.T) {
	for _, pair := range [][2]string{{"Fog_CD1", "Fog_CD2"}, {"Fog CD1", "Fog (Disc 2)"}, {"Box/CD1", "Box/CD2"}, {"Fog-cd 1", "Fog [CD2]"}} {
		if a, b := albumRow(pair[0]).kin(), albumRow(pair[1]).kin(); a != b {
			t.Errorf("%q and %q: %q, %q", pair[0], pair[1], a, b)
		}
	}
	if got := albumRow("Abcd1").kin(); got != "Abcd1" {
		t.Errorf("a name that ends like a disc: %q", got)
	}
}

// Sorting reads each row once, not at each comparison: that took 140 ms for
// 700 folders.
func TestInboxSortCost(t *testing.T) {
	const rows, perRow = 700, 10
	var list []inboxRow
	for i := range rows {
		list = append(list, albumRow(fmt.Sprintf("preview/Album %03d CD%d", i*37%rows, 1+i%3)))
	}
	if n := testing.AllocsPerRun(3, func() { newestFirst(slices.Clone(list)) }); n > rows*perRow {
		t.Errorf("%.0f allocations for %d rows", n, rows)
	}
}
