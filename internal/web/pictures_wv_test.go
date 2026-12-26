package web_test

import (
	"net/url"
	"os/exec"
	"path/filepath"
	"testing"

	"go.senan.xyz/taglib"

	"kontor/internal/files"
	"kontor/internal/model"
)

// wavpack makes a WavPack file with a picture inside; Kontor writes no tags there.
func wavpack(t *testing.T, path string, picture []byte) {
	t.Helper()
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=duration=1", "-c:a", "wavpack", path).CombinedOutput(); err != nil {
		t.Skip(err, string(out))
	}
	if err := taglib.WriteTags(path, model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"Two"}}, 0); err != nil {
		t.Fatal(err)
	}
	if err := taglib.WriteImage(path, picture); err != nil {
		t.Fatal(err)
	}
}

// A file that cannot be written keeps its picture and holds up no cover.
func TestCoverBesideUnwritable(t *testing.T) {
	inside := square(t, 10)
	server, folders, write := pictureSite(t, &services{}, func(folders files.Folders) {
		dir := filepath.Join(folders[model.RootLibrary], "Ann", "Fog")
		fogTrack(t, filepath.Join(dir, "1.flac"), model.Tags{"TITLE": {"One"}}, inside)
		wavpack(t, filepath.Join(dir, "2.wv"), inside)
	})
	dir := filepath.Join(folders[model.RootLibrary], "Ann", "Fog")
	write()

	upload(t, server, "/albumcover-hochladen/Ann/Fog", square(t, 3))
	body := settled(t, server, coverAt)
	written(t, server, coverAt, url.Values{"cover": offered(t, body, "cover", "Hochgeladen")})
	there(t, filepath.Join(dir, "cover.png"), square(t, 3))
	if picturesIn(t, filepath.Join(dir, "1.flac")) != 0 || picturesIn(t, filepath.Join(dir, "2.wv")) != 1 {
		t.Error("pictures:", picturesIn(t, filepath.Join(dir, "1.flac")), picturesIn(t, filepath.Join(dir, "2.wv")))
	}
}
