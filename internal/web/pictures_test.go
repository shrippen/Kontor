package web_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"maps"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"go.senan.xyz/taglib"

	"kontor/internal/drivers/coverart"
	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

const (
	pictureRelease = "11111111-1111-1111-1111-111111111111"
	pictureArtist  = "22222222-2222-2222-2222-222222222222"
	pictureISRC    = "DEAB12345678"
	coverAt        = "/albumcover/Ann/Fog"
)

// square is a PNG of one shade, so that pictures differ by it.
func square(t *testing.T, shade byte) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, 4, 4))
	for i := range img.Pix {
		img.Pix[i] = shade
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// services answers for the archive and Deezer, and counts what is asked.
type services struct {
	lists    map[string][]coverart.Image // by kind
	pictures map[string][]byte           // by address
	deezer   coverart.Album
	listed   []string
	loaded   []string
	deezered []string
	down     bool // the archive does not answer
}

func (s *services) List(_ context.Context, kind, _ string) ([]coverart.Image, error) {
	s.listed = append(s.listed, kind)
	if s.down {
		return nil, errors.New("503")
	}
	return s.lists[kind], nil
}

func (s *services) Load(_ context.Context, address string) ([]byte, error) {
	s.loaded = append(s.loaded, address)
	return s.pictures[address], nil
}

func (s *services) Deezer(_ context.Context, isrc string) (coverart.Album, error) {
	s.deezered = append(s.deezered, isrc)
	return s.deezer, nil
}

func (s *services) LoadDeezer(_ context.Context, address string) ([]byte, error) {
	return s.pictures[address], nil
}

// pictureSite serves what put lays into the folders; nothing writes before the
// returned func is called.
func pictureSite(t *testing.T, sources *services, put func(folders files.Folders)) (server *httptest.Server, folders files.Folders, write func()) {
	t.Helper()
	d := testkit.Database(t)
	folders = testkit.Folders(t)
	folders[model.RootArtists] = t.TempDir()
	put(folders)

	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	server, in := serveInbox(t, d, lib, folders, nil)
	looks := jobs.New()
	lib.UsePictures(library.Pictures{Offers: repos.NewOffers(d), Answers: repos.NewAnswers(d), Sources: sources,
		Looks: looks, AnswersFor: time.Hour, MissesFor: time.Hour, Tidy: true})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); looks.Serve(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	if _, err := lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	return server, folders, func() {
		watching(t, in)
		until(t, queues[in].Serving)
	}
}

// settled returns the page once no job waits for it.
func settled(t *testing.T, server *httptest.Server, path string) string {
	t.Helper()
	body := ""
	until(t, func() bool {
		var code int
		code, body = get(t, server, path, "de")
		if code != http.StatusOK {
			t.Fatalf("%s: %d\n%s", path, code, body)
		}
		return !strings.Contains(body, "Kontor sucht.") && !strings.Contains(body, "Kontor arbeitet daran.")
	})
	return body
}

// sent posts a form and follows nothing.
func sent(t *testing.T, server *httptest.Server, path string, form url.Values) string {
	t.Helper()
	code, at := postLocation(t, server, path, form)
	if code != http.StatusSeeOther {
		t.Fatalf("%s: %d", path, code)
	}
	return at
}

func upload(t *testing.T, server *httptest.Server, path string, data []byte) (int, string) {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("bild", "my.png")
	if err != nil {
		t.Fatal(err)
	}
	part.Write(data)
	form.Close()

	req, _ := http.NewRequest(http.MethodPost, server.URL+path, &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.AddCookie(&http.Cookie{Name: "kontor_session", Value: tokens[server]})
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	return res.StatusCode, res.Header.Get("Location")
}

// offered is the sum of the picture offered under a source, by the order on
// the page.
func offered(t *testing.T, body, name, source string) []string {
	t.Helper()
	found := regexp.MustCompile(`name="`+regexp.QuoteMeta(name)+`" value="([0-9a-f]+)"[^>]*> `+regexp.QuoteMeta(source)+`<`).FindAllStringSubmatch(body, -1)
	var out []string
	for _, one := range found {
		out = append(out, one[1])
	}
	return out
}

var changeInput = regexp.MustCompile(`name="change" value="(\d+)"`)

// written previews what was picked, writes it and returns the page after.
func written(t *testing.T, server *httptest.Server, base string, pick url.Values) string {
	t.Helper()
	action := func(what string) string {
		if rest, ok := strings.CutPrefix(base, "/albumcover/"); ok {
			return "/albumcover-" + what + "/" + rest
		}
		return base + "/" + what
	}
	sent(t, server, action("waehlen"), pick)
	preview := settled(t, server, base)
	id := changeInput.FindStringSubmatch(preview)
	if id == nil {
		t.Fatalf("no preview:\n%s", preview)
	}
	sent(t, server, action("schreiben"), url.Values{"change": {id[1]}})
	return settled(t, server, base)
}

var undoForm = regexp.MustCompile(`action="(/verlauf/\d+/zuruecknehmen)"`)

func undone(t *testing.T, server *httptest.Server, dir, body string, before map[string]string) {
	t.Helper()
	found := undoForm.FindStringSubmatch(body)
	if found == nil {
		t.Fatalf("no way back:\n%s", body)
	}
	sent(t, server, found[1], url.Values{"confirm": {"1"}})
	// Not while files move: one that goes while the tree is read fails the test.
	until(t, func() bool {
		_, page := get(t, server, strings.TrimSuffix(found[1], "/zuruecknehmen"), "de")
		return strings.Contains(page, ">Zurückgenommen: ")
	})
	if got := testkit.Tree(t, dir); !maps.Equal(before, got) {
		t.Errorf("after the undo: %v, want %v", got, before)
	}
}

func fogTrack(t *testing.T, path string, tags model.Tags, picture []byte) {
	t.Helper()
	tags["ALBUM"], tags["ALBUMARTIST"] = []string{"Fog"}, []string{"Ann"}
	tags["MUSICBRAINZ_ALBUMID"], tags["MUSICBRAINZ_ALBUMARTISTID"] = []string{pictureRelease}, []string{pictureArtist}
	testkit.Audio(t, path, tags)
	if picture != nil {
		if err := taglib.WriteImage(path, picture); err != nil {
			t.Fatal(err)
		}
	}
}

func there(t *testing.T, path string, data []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || data != nil && !bytes.Equal(got, data) {
		t.Errorf("%s: %d bytes, %v", path, len(got), err)
	}
}

func gone(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err == nil {
		t.Errorf("%s is there", path)
	}
}

func picturesIn(t *testing.T, path string) int {
	t.Helper()
	properties, err := taglib.ReadProperties(path)
	if err != nil {
		t.Fatal(err)
	}
	return len(properties.Images)
}

// The cover is searched, picked, shown, written and taken back.
func TestCoverChosen(t *testing.T) {
	inside, old, fresh := square(t, 10), square(t, 20), square(t, 30)
	sources := &services{
		lists:    map[string][]coverart.Image{coverart.Release: {{Address: "a", Front: true}}},
		pictures: map[string][]byte{"a": fresh},
	}
	server, folders, write := pictureSite(t, sources, func(folders files.Folders) {
		dir := filepath.Join(folders[model.RootLibrary], "Ann", "Fog")
		fogTrack(t, filepath.Join(dir, "1.flac"), model.Tags{"TITLE": {"One"}, "ISRC": {pictureISRC}}, inside)
		fogTrack(t, filepath.Join(dir, "2.flac"), model.Tags{"TITLE": {"Two"}}, inside)
		if err := os.WriteFile(filepath.Join(dir, "Folder.png"), old, 0o644); err != nil {
			t.Fatal(err)
		}
	})
	dir := filepath.Join(folders[model.RootLibrary], "Ann", "Fog")

	sent(t, server, "/albumcover-suchen/Ann/Fog", nil)
	body := settled(t, server, coverAt)
	if !strings.Contains(body, "Ändern ist gerade nicht möglich") || strings.Contains(body, "-waehlen/") {
		t.Errorf("a choice while read-only:\n%s", body)
	}
	write()
	before := testkit.Tree(t, folders[model.RootLibrary])
	body = settled(t, server, coverAt)
	for _, source := range []string{"Cover Art Archive", "Im Ordner", "In einem Titel"} {
		if len(offered(t, body, "cover", source)) != 1 {
			t.Errorf("not offered once: %s\n%s", source, body)
		}
	}
	if len(sources.deezered) != 0 {
		t.Errorf("Deezer asked although the archive has a cover: %q", sources.deezered)
	}
	if strings.Contains(body, "http://") || strings.Contains(body, `src="https://`) {
		t.Errorf("a foreign address on the page:\n%s", body)
	}

	// A second search asks no service again.
	sent(t, server, "/albumcover-suchen/Ann/Fog", nil)
	settled(t, server, coverAt)
	if len(sources.listed) != 1 || len(sources.loaded) != 1 {
		t.Errorf("asked again: %q %q", sources.listed, sources.loaded)
	}

	pick := url.Values{"cover": offered(t, body, "cover", "Cover Art Archive")}
	body = written(t, server, coverAt, pick)
	there(t, filepath.Join(dir, "cover.png"), fresh)
	gone(t, filepath.Join(dir, "Folder.png"))
	if picturesIn(t, filepath.Join(dir, "1.flac"))+picturesIn(t, filepath.Join(dir, "2.flac")) != 0 {
		t.Error("the tracks kept their pictures")
	}

	undone(t, server, folders[model.RootLibrary], body, before)
}

// Embedded pictures that differ are not thrown away, and an upload is checked.
func TestCoverUpload(t *testing.T) {
	server, folders, write := pictureSite(t, &services{}, func(folders files.Folders) {
		dir := filepath.Join(folders[model.RootLibrary], "Ann", "Fog")
		fogTrack(t, filepath.Join(dir, "1.flac"), model.Tags{"TITLE": {"One"}}, square(t, 1))
		fogTrack(t, filepath.Join(dir, "2.flac"), model.Tags{"TITLE": {"Two"}}, square(t, 2))
	})
	dir := filepath.Join(folders[model.RootLibrary], "Ann", "Fog")
	write()

	if _, at := upload(t, server, "/albumcover-hochladen/Ann/Fog", []byte("<svg/>")); at != coverAt+"?fehler=bild" {
		t.Errorf("no picture: %s", at)
	}
	if _, at := upload(t, server, "/albumcover-hochladen/Ann/Fog", square(t, 3)); at != coverAt {
		t.Errorf("a picture: %s", at)
	}
	if code, _ := upload(t, server, "/albumcover-hochladen/No/Album", square(t, 3)); code != http.StatusNotFound {
		t.Errorf("no album: %d", code)
	}
	if at := sent(t, server, "/albumcover-waehlen/Ann/Fog", nil); at != coverAt+"?fehler=wahl" {
		t.Errorf("nothing picked: %s", at)
	}

	body := settled(t, server, coverAt)
	written(t, server, coverAt, url.Values{"cover": offered(t, body, "cover", "Hochgeladen")})
	there(t, filepath.Join(dir, "cover.png"), square(t, 3))
	if picturesIn(t, filepath.Join(dir, "1.flac")) != 1 {
		t.Error("a picture of its own was thrown away")
	}
}

// Without a cover at the archive, Deezer is asked by the ISRC of a track.
func TestCoverDeezer(t *testing.T) {
	sources := &services{deezer: coverart.Album{Title: "Fog", Cover: "d"}, pictures: map[string][]byte{"d": square(t, 7)}}
	server, _, write := pictureSite(t, sources, func(folders files.Folders) {
		fogTrack(t, filepath.Join(folders[model.RootLibrary], "Ann", "Fog", "1.flac"), model.Tags{"ISRC": {pictureISRC}}, nil)
	})
	write()

	for range 2 {
		sent(t, server, "/albumcover-suchen/Ann/Fog", nil)
		body := settled(t, server, coverAt)
		if len(offered(t, body, "cover", "Deezer")) != 1 {
			t.Fatalf("not offered:\n%s", body)
		}
	}
	if !slices.Equal(sources.deezered, []string{pictureISRC}) {
		t.Errorf("asked %q", sources.deezered)
	}
}

// An archive that does not answer has not said it has no cover: Deezer is
// asked only on the owner's word.
func TestCoverArchiveDown(t *testing.T) {
	sources := &services{down: true, deezer: coverart.Album{Title: "Fog", Cover: "d"}, pictures: map[string][]byte{"d": square(t, 7)}}
	server, _, write := pictureSite(t, sources, func(folders files.Folders) {
		fogTrack(t, filepath.Join(folders[model.RootLibrary], "Ann", "Fog", "1.flac"), model.Tags{"ISRC": {pictureISRC}}, nil)
	})
	write()

	sent(t, server, "/albumcover-suchen/Ann/Fog", nil)
	body := settled(t, server, coverAt)
	if len(sources.deezered) != 0 {
		t.Errorf("asked %q", sources.deezered)
	}
	if !strings.Contains(body, "nicht richtig geantwortet") || !strings.Contains(body, `action="/albumcover-deezer/Ann/Fog"`) {
		t.Errorf("no word of it, or no way to Deezer:\n%s", body)
	}

	sent(t, server, "/albumcover-deezer/Ann/Fog", nil)
	body = settled(t, server, coverAt)
	if len(offered(t, body, "cover", "Deezer")) != 1 {
		t.Errorf("not offered:\n%s", body)
	}
}

// A file that changed since it was shown is not written.
func TestCoverReadAnew(t *testing.T) {
	server, folders, write := pictureSite(t, &services{}, func(folders files.Folders) {
		dir := filepath.Join(folders[model.RootLibrary], "Ann", "Fog")
		fogTrack(t, filepath.Join(dir, "1.flac"), model.Tags{}, nil)
		if err := os.WriteFile(filepath.Join(dir, "back.png"), square(t, 1), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	dir := filepath.Join(folders[model.RootLibrary], "Ann", "Fog")
	write()
	sent(t, server, "/albumcover-suchen/Ann/Fog", nil)
	body := settled(t, server, coverAt)
	if strings.Contains(body, "gross=1") {
		t.Errorf("a whole picture of the disk is offered:\n%s", body)
	}
	if err := os.WriteFile(filepath.Join(dir, "back.png"), square(t, 2), 0o644); err != nil {
		t.Fatal(err)
	}

	sent(t, server, "/albumcover-waehlen/Ann/Fog", url.Values{"cover": offered(t, body, "cover", "Im Ordner")})
	body = settled(t, server, coverAt)
	if !strings.Contains(body, "nicht mehr so da") || changeInput.MatchString(body) {
		t.Errorf("a preview of another picture:\n%s", body)
	}
}

// Each disc gets its picture; the archive's comment picks only when clear.
func TestCoverDiscs(t *testing.T) {
	one, two, other := square(t, 1), square(t, 2), square(t, 3)
	sources := &services{
		lists: map[string][]coverart.Image{coverart.Release: {
			{Address: "1", Medium: true, Comment: "CD 1"}, {Address: "2", Medium: true, Comment: "CD 2"}, {Address: "3", Medium: true, Comment: "Disc 2"},
		}},
		pictures: map[string][]byte{"1": one, "2": two, "3": other},
	}
	server, folders, write := pictureSite(t, sources, func(folders files.Folders) {
		dir := filepath.Join(folders[model.RootLibrary], "Ann", "Fog")
		fogTrack(t, filepath.Join(dir, "1.flac"), model.Tags{"DISCNUMBER": {"1"}, "TRACKNUMBER": {"1"}}, nil)
		fogTrack(t, filepath.Join(dir, "2.flac"), model.Tags{"DISCNUMBER": {"2"}, "TRACKNUMBER": {"1"}}, nil)
		if err := os.WriteFile(filepath.Join(dir, "cd2.png"), square(t, 9), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	dir := filepath.Join(folders[model.RootLibrary], "Ann", "Fog")
	write()

	sent(t, server, "/albumcover-suchen/Ann/Fog", nil)
	body := settled(t, server, coverAt)
	first, second := offered(t, body, "disc.1", "Cover Art Archive"), offered(t, body, "disc.2", "Cover Art Archive")
	if len(first) != 3 || len(second) != 3 {
		t.Fatalf("%d and %d offers:\n%s", len(first), len(second), body)
	}
	if !strings.Contains(body, `value="`+first[0]+`" checked`) || strings.Contains(body, `value="`+second[1]+`" checked`) || strings.Contains(body, `value="`+second[2]+`" checked`) {
		t.Errorf("suggested the wrong picture:\n%s", body)
	}

	written(t, server, coverAt, url.Values{"disc.1": {first[0]}, "disc.2": {second[1]}})
	there(t, filepath.Join(dir, "disc1.png"), one)
	there(t, filepath.Join(dir, "disc2.png"), two)
	gone(t, filepath.Join(dir, "cd2.png"))
	gone(t, filepath.Join(dir, "cover.png"))
}

const portraitAt = "/kuenstlerbild/" + pictureArtist

// An artist with a folder of its own gets artist.* there.
func TestPortraitInFolder(t *testing.T) {
	old := square(t, 4)
	server, folders, write := pictureSite(t, &services{}, func(folders files.Folders) {
		dir := filepath.Join(folders[model.RootLibrary], "Ann")
		fogTrack(t, filepath.Join(dir, "Fog", "1.flac"), model.Tags{"TITLE": {"One"}}, nil)
		if err := os.WriteFile(filepath.Join(dir, "Artist.png"), old, 0o644); err != nil {
			t.Fatal(err)
		}
	})
	dir := filepath.Join(folders[model.RootLibrary], "Ann")
	write()
	before := testkit.Tree(t, folders[model.RootLibrary])

	if _, page := get(t, server, "/kuenstler/"+pictureArtist, "de"); !strings.Contains(page, `href="`+portraitAt+`"`) {
		t.Errorf("the artist has no link to the picture:\n%s", page)
	} else if n := strings.Count(page, "btn-accent"); n != 1 {
		t.Errorf("%d yellow buttons on the page of the artist", n)
	}
	sent(t, server, portraitAt+"/suchen", nil)
	body := settled(t, server, portraitAt)
	if len(offered(t, body, "cover", "Vorhanden")) != 1 {
		t.Errorf("the picture there is not shown:\n%s", body)
	}
	upload(t, server, portraitAt+"/hochladen", square(t, 5))
	body = settled(t, server, portraitAt)
	body = written(t, server, portraitAt, url.Values{"cover": offered(t, body, "cover", "Hochgeladen")})
	there(t, filepath.Join(dir, "artist.png"), square(t, 5))
	gone(t, filepath.Join(dir, "Artist.png"))

	undone(t, server, folders[model.RootLibrary], body, before)
}

// An artist without a folder gets <ID>.* in the folder of artist pictures.
func TestPortraitInImageFolder(t *testing.T) {
	server, folders, write := pictureSite(t, &services{}, func(folders files.Folders) {
		fogTrack(t, filepath.Join(folders[model.RootLibrary], "Soundtracks", "Fog", "1.flac"), model.Tags{"TITLE": {"One"}}, nil)
		if err := os.WriteFile(filepath.Join(folders[model.RootArtists], "ann.png"), square(t, 4), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	write()
	images := folders[model.RootArtists]
	before := testkit.Tree(t, images)

	upload(t, server, portraitAt+"/hochladen", square(t, 5))
	body := settled(t, server, portraitAt)
	body = written(t, server, portraitAt, url.Values{"cover": offered(t, body, "cover", "Hochgeladen")})
	there(t, filepath.Join(images, pictureArtist+".png"), square(t, 5))
	gone(t, filepath.Join(images, "ann.png"))
	if _, history := get(t, server, "/verlauf", "de"); !strings.Contains(history, "Bild von Ann ersetzt") {
		t.Errorf("the history does not say so:\n%s", history)
	}

	undone(t, server, images, body, before)
	for _, id := range []string{"x", "..%2F..", "33333333-3333-3333-3333-333333333333"} {
		if code, _ := get(t, server, "/kuenstlerbild/"+id, "de"); code != http.StatusNotFound {
			t.Errorf("%s: %d", id, code)
		}
	}
}

// A folder that holds another artist's album is not the artist's own, and an
// ID from the tags that is none never becomes a file name.
func TestPortraitPlaces(t *testing.T) {
	server, _, _ := pictureSite(t, &services{}, func(folders files.Folders) {
		dir := filepath.Join(folders[model.RootLibrary], "Ann")
		fogTrack(t, filepath.Join(dir, "Fog", "1.flac"), model.Tags{}, nil)
		testkit.Audio(t, filepath.Join(dir, "Guest", "1.flac"), model.Tags{"ALBUM": {"Guest"}, "ALBUMARTIST": {"Bo"}})
		testkit.Audio(t, filepath.Join(folders[model.RootLibrary], "Evil", "1.flac"),
			model.Tags{"ALBUM": {"Evil"}, "ALBUMARTIST": {"Evil"}, "MUSICBRAINZ_ALBUMARTISTID": {"../x"}})
	})

	_, body := get(t, server, portraitAt, "de")
	if !strings.Contains(body, "<code>Künstlerbilder</code>") {
		t.Errorf("a shared folder taken for the artist's:\n%s", body)
	}
	if code, _ := get(t, server, "/kuenstlerbild/..%2Fx", "de"); code != http.StatusNotFound {
		t.Errorf("an ID that is none: %d", code)
	}
}

// Where there is no place for the picture of an artist, the pictures found are
// shown, with nothing to pick.
func TestPortraitNoPlace(t *testing.T) {
	server, _, write := pictureSite(t, &services{}, func(folders files.Folders) {
		delete(folders, model.RootArtists)
		dir := filepath.Join(folders[model.RootLibrary], "Soundtracks", "Fog")
		fogTrack(t, filepath.Join(dir, "1.flac"), model.Tags{"TITLE": {"One"}}, nil)
		if err := os.WriteFile(filepath.Join(dir, "artist.png"), square(t, 1), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	write()
	page := "/kuenstlerbild/" + pictureArtist

	sent(t, server, page+"/suchen", nil)
	body := settled(t, server, page)
	if strings.Contains(body, "Vorschau zeigen") || !strings.Contains(body, "Soundtracks/Fog/artist.png") {
		t.Errorf("nothing to pick, or nothing shown:\n%s", body)
	}
}
