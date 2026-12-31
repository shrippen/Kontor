package web

import (
	"strings"
	"testing"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/inbox"
)

// rowOf renders one row of the inbox, without what is behind its button.
func rowOf(t *testing.T, r inbox.Result) string {
	t.Helper()
	var page strings.Builder
	if err := parse()["eingang"].Execute(&page, view{Page: "eingang", Lang: i18n.Lang("de"), Data: inboxView{Results: []inbox.Result{r}}}); err != nil {
		t.Fatal(err)
	}
	_, row, _ := strings.Cut(page.String(), `data-item="`)
	row, _, _ = strings.Cut(row, `<details class="actions"`)
	return row
}

// A problem nothing was tried for stays in the row beside another warning.
func TestInboxProblemBesideWarning(t *testing.T) {
	for name, r := range map[string]inbox.Result{
		"no names, a file cut": ready("preview/unnamed", func(r *inbox.Result) {
			r.Candidates, r.Problem = nil, model.FolderProblem{Kind: model.ProblemNameless}
			r.Damaged = []model.Damaged{{File: "1.flac", What: model.Cut}}
		}),
		"shut, not checked": ready("preview/Zu", func(r *inbox.Result) {
			r.Candidates, r.Damaged, r.Problem = nil, nil, model.FolderProblem{Kind: model.ProblemShut, File: "preview/Zu"}
		}),
	} {
		if row := rowOf(t, r); !strings.Contains(row, "<b>Problem</b>") || strings.Contains(row, "letzter Versuch") {
			t.Errorf("%s: the row says:\n%s", name, row)
		}
	}
}

// An album of prepare that is ready says why the one button does not count it.
func TestInboxPreparedSaysSingle(t *testing.T) {
	const single = "<b>einzeln einlagern</b>"
	for folder, want := range map[string]bool{"prepare/Fog": true, "preview/Fog": false, "auto/Fog": false} {
		if row := rowOf(t, ready(folder, nil)); strings.Contains(row, single) != want {
			t.Errorf("%s: the row says:\n%s", folder, row)
		}
	}
	if row := rowOf(t, ready("prepare/Stale", func(r *inbox.Result) { r.Stale = true })); strings.Contains(row, single) {
		t.Errorf("not ready:\n%s", row)
	}
}
