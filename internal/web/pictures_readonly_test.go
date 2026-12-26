package web

import (
	"bytes"
	"strings"
	"testing"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/library"
)

// A preview left from before the read-only switch has no button to write it.
func TestPicturePreviewReadOnly(t *testing.T) {
	for can, want := range map[bool]bool{true: true, false: false} {
		data := pictureData{Album: &model.Album{Folder: "A"}, Base: coverPageURL("A"), Choice: library.Choice{Can: can, Planned: &library.Plan{ID: 1}}}
		var page bytes.Buffer
		if err := parse()["bilder"].Execute(&page, view{Page: "bilder", Lang: i18n.Lang("de"), Data: data}); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(page.String(), "Bild schreiben"); got != want {
			t.Errorf("can %t: button %t", can, got)
		}
	}
}
