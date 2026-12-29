package web

import (
	"strings"
	"testing"
	"time"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/inbox"
)

// The passing of time changes the words of a time, not the stamp of the list:
// else every open inbox would renew itself at midnight (Q1-09).
func TestStampIgnoresSince(t *testing.T) {
	at := `<li><time datetime="2026-12-28T16:29:00+01:00">`
	if stampOf(at+"seit heute 16:29</time>") != stampOf(at+"seit gestern 16:29</time>") {
		t.Error("another day, another stamp")
	}
	if stampOf(at+"x</time>") == stampOf(`<li><time datetime="2026-12-27T16:29:00+01:00">x</time>`) {
		t.Error("another time, the same stamp")
	}
}

// No dot stands before the time of a row that says nothing else.
func TestSinceAlone(t *testing.T) {
	data := inboxView{Results: []inbox.Result{{Found: model.Found{Folder: "preview/Fog", Changed: time.Now()}}}}
	var page strings.Builder
	if err := parse()["eingang"].Execute(&page, view{Page: "eingang", Lang: i18n.German, Data: data}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(page.String(), `<span class="meta"><time `) {
		t.Errorf("something before the time:\n%s", page.String())
	}
}

// A bootleg has no release to repeat, whatever its preview says.
func TestBootlegNoRelease(t *testing.T) {
	result := inbox.Result{Found: model.Found{Folder: "bootleg/Fog"}, Bootleg: true, Askable: true, Album: "Fog", PlanRelease: "r"}
	var page strings.Builder
	if err := parse()["eingang"].Execute(&page, view{Page: "eingang", Lang: i18n.German, Data: inboxView{Results: []inbox.Result{result}}}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(page.String(), `name="release"`) {
		t.Errorf("a release to send:\n%s", page.String())
	}
}
