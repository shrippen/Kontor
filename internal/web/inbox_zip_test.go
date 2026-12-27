package web_test

import (
	"archive/zip"
	"bytes"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// zipOf packs files, each "path=content".
func zipOf(t *testing.T, files ...string) string {
	t.Helper()
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for _, file := range files {
		path, content, _ := strings.Cut(file, "=")
		to, err := w.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := to.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// A ZIP lands as the folder it holds, under its own name or the one given;
// neither the ZIP nor what is hidden in it comes along (E-15).
func TestUploadZIP(t *testing.T) {
	server, folders, _ := uploadSite(t)
	inbox := folders[model.RootInbox]
	for _, c := range []struct {
		body, folder string
		want         []string
	}{
		{formOf("preview", "", "Ann - Fög.ZIP="+zipOf(t, "Fog/CD1/01.flac=one", "Fog/CD2/01.flac=two", ".DS_Store=x", "__MACOSX/Fog/._01.flac=x")),
			"preview/Ann - Fög", []string{"CD1/01.flac", "CD2/01.flac"}},
		{formOf("auto", "Dots", "Dots.zip="+zipOf(t, "Fog/CD1/01.flac=one", "Fog/CD2/...Two.flac=two")), "auto/Dots", []string{"CD1/01.flac", "CD2/...Two.flac"}},
		{formOf("auto", "Box", "Box/01.flac=one", "Box/scans.zip=pic"), "auto/Box", []string{"01.flac", "scans.zip"}},
		{formOf("auto", "Tide", "download.zip="+zipOf(t, "01.flac=one", "cover.jpg=pic")), "auto/Tide", []string{"01.flac", "cover.jpg"}},
	} {
		if code, why := sendForm(t, server, c.body, nil); code != http.StatusSeeOther || why != "done" {
			t.Fatalf("%s: %d %q", c.folder, code, why)
		}
		files := 0
		for path := range testkit.Tree(t, filepath.Join(inbox, c.folder)) {
			if filepath.Ext(path) != "" {
				files++
			}
		}
		if files != len(c.want) {
			t.Errorf("%s: %d files, want %v", c.folder, files, c.want)
		}
		for _, name := range c.want {
			if data, err := os.ReadFile(filepath.Join(inbox, c.folder, name)); err != nil || len(data) != 3 {
				t.Errorf("%s: %q %v", name, data, err)
			}
		}
	}
}

// A ZIP that is refused leaves nothing, and the page says why.
func TestUploadZIPRefuses(t *testing.T) {
	server, folders, _ := uploadSite(t)
	root := filepath.Dir(folders[model.RootInbox])
	before := testkit.Tree(t, root)
	good := zipOf(t, "01.flac=one")
	whole := formOf("auto", "", "Fog.zip="+good)
	for name, c := range map[string]struct{ body, want string }{
		"damaged":         {formOf("auto", "", "Fog.zip=no zip"), "badzip"},
		"two":             {formOf("auto", "", "Fog.zip="+good, "Sea.zip="+good), "onezip"},
		"after music":     {formOf("auto", "A", "01.flac=one", "Bonus.zip="+good), "onezip"},
		"beside a folder": {formOf("auto", "", "Fog/01.flac=one", "Bonus.zip="+good), "onezip"},
		"after all":       {formOf("auto", "", "Cover.jpg=one", "Fog.zip="+good), "onezip"},
		"up":              {formOf("auto", "", "Fog.zip="+zipOf(t, "01.flac=one", "../02.flac=two")), "badname"},
		"all up":          {formOf("auto", "", "Fog.zip="+zipOf(t, "../../02.flac=two")), "badname"},
		"absolute":        {formOf("auto", "", "Fog.zip="+zipOf(t, "/etc/02.flac=two")), "badname"},
		"no music":        {formOf("auto", "", "Fog.zip="+zipOf(t, "a.txt=one")), "nomusic"},
		"empty":           {formOf("auto", "", "Fog.zip="+zipOf(t)), "nomusic"},
		"no name":         {formOf("auto", "", ".zip="+good), "noname"},
		"broken off":      {whole[:len(whole)-30], "broken"},
		"no end":          {strings.TrimSuffix(whole, "--"+boundary+"--\r\n"), "broken"},
	} {
		if code, why := sendForm(t, server, c.body, nil); code != http.StatusSeeOther || why != c.want {
			t.Errorf("%s: %d %q, want %q", name, code, why, c.want)
		}
		if after := testkit.Tree(t, root); !maps.Equal(after, before) {
			t.Errorf("%s left something: %v", name, after)
		}
	}
	for _, why := range []string{"onezip", "badzip", "lockedzip", "bigzip"} {
		for _, lang := range []string{"de", "en"} {
			if _, page := get(t, server, "/eingang?hochgeladen="+why, lang); strings.Contains(page, "inbox.upload.") || !strings.Contains(page, "callout-warn") {
				t.Errorf("no text for %q in %s", why, lang)
			}
		}
	}
}
