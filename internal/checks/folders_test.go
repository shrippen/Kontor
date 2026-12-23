package checks

import (
	"testing"

	"kontor/internal/model"
)

// What Navidrome reads as lyrics or shows as a picture is not foreign.
func TestForeign(t *testing.T) {
	var files []model.File
	for _, name := range []string{"01.flac", "01.ttml", "01.srt", "01.yaml", "01.yml", "cover.tif", "Back.TIFF", "cover.avif", "cover.jpg", "a.exe", "desktop.ini"} {
		files = append(files, model.File{Name: name})
	}
	got := Foreign(func(name string) bool { return name == "01.flac" }, map[string][]model.File{"Ann": files})
	if len(got) != 2 || got[0].Name != "a.exe" || got[1].Name != "desktop.ini" {
		t.Errorf("%+v", got)
	}
}
