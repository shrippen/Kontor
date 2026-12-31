package inbox

import (
	"strings"
	"testing"

	"kontor/internal/testkit"
)

// A pipe with the name of a track makes its folder a problem in every lane;
// no pass waits for it, and the other folders go on.
func TestPassPipe(t *testing.T) {
	for _, lane := range []string{"auto", "preview", "prepare", "bootleg"} {
		t.Run(lane, func(t *testing.T) {
			w := newWait(t, lane+"/A", lane+"/Good")
			testkit.Pipe(t, w.inInbox(lane+"/A/02.flac"))
			testkit.Within(t, func() {
				w.pass(t, quietNow())
				w.pass(t, quietNow())
			})

			row := w.row(t, lane+"/A")
			if (Result{Found: row}).Odd() != "02.flac" || row.Damaged != nil {
				t.Errorf("problem %q, damaged %v", row.Problem, row.Damaged)
			}
			if good := w.row(t, lane+"/Good"); good.Folder == "" || strings.Contains(good.Problem.String(), "02.flac") {
				t.Errorf("the other folder: %+v", good)
			}
		})
	}
}

// A pipe named like a cover beside a sure album keeps it from being imported.
func TestImportCoverPipe(t *testing.T) {
	w := fogWorld(t, "auto/Fog", true)
	testkit.Pipe(t, w.inInbox("auto/Fog/cover.jpg"))
	before := w.listing(t)
	testkit.Within(t, func() { w.pass(t, quietNow()) })

	if row := w.row(t, "auto/Fog"); (Result{Found: row}).Odd() != "cover.jpg" {
		t.Errorf("problem %q", row.Problem)
	}
	if n := w.audioIn(t); n != 0 || w.listing(t) != before {
		t.Errorf("%d files imported, inbox and trash:\n%s", n, w.listing(t))
	}
}
