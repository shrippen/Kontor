package web

import (
	"strings"
	"testing"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/inbox"
)

// What an import left behind is said as such, not as a failure.
func TestInboxLeftBehind(t *testing.T) {
	for kind, want := range map[model.ProblemKind]string{
		model.ProblemLeft:     "die Bibliothek hat sie schon",
		model.ProblemLeftOut:  "nicht zum Album genommen",
		model.ProblemLeftJoin: "weggelassen hast oder die Bibliothek sie schon hat",
	} {
		r := ready("preview/Fog", func(r *inbox.Result) { r.Problem = model.FolderProblem{Kind: kind} })
		var page strings.Builder
		if err := parse()["eingang"].Execute(&page, view{Page: "eingang", Lang: i18n.Lang("de"), Data: inboxView{Results: []inbox.Result{r}}}); err != nil {
			t.Fatal(err)
		}
		if body := page.String(); !strings.Contains(body, want) || strings.Contains(body, i18n.T("de", unknownProblem)) {
			t.Errorf("%s: the page does not say %q", kind, want)
		}
	}
}
