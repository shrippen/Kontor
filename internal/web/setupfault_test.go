package web_test

import (
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var markedInput = regexp.MustCompile(`<(?:input|select) [^>]*\bid="([^"]+)"[^>]*aria-invalid="true"`)

// marked are the ids of the entries a page marks as wrong.
func marked(body string) (out []string) {
	for _, found := range markedInput.FindAllStringSubmatch(body, -1) {
		out = append(out, found[1])
	}
	slices.Sort(out)
	return out
}

// An error marks every field it is about, and says it in words.
func TestSetupWrongFields(t *testing.T) {
	second := "  - { name: Kinder, kind: audiobook, library: /k/kids, trash: /k/trash, paths: { rules: [{ path: $author/$title }] } }\n"
	for name, c := range map[string]struct {
		topic string
		sent  []string
		said  string
		want  []string
	}{
		"hours":       {"zeiten", []string{"f.check_hours", "02:00-02:00"}, "zwei verschiedene Uhrzeiten", []string{"f-check_hours"}},
		"hour":        {"zeiten", []string{"f.check_hours", "2 to 6"}, "zwei verschiedene Uhrzeiten", []string{"f-check_hours"}},
		"answers":     {"dienste", []string{"f.answers_for", "-1h"}, "nicht unter 0", []string{"f-answers_for", "f-misses_for"}},
		"nested":      {"ordner", []string{"f.trash", "/m/lib/trash"}, "in einem anderen", []string{"f-library", "f-trash"}},
		"relative":    {"ordner", []string{"f.inbox", "in"}, "vollen Pfad", []string{"f-inbox"}},
		"artists":     {"ordner", []string{"f.artist_images", "/m/lib/art"}, "in einem anderen", []string{"f-artist_images", "f-library"}},
		"copy":        {"ordner", []string{"f.database_copy", "/m/lib/copy"}, "zweite Sicherung", []string{"f-database_copy", "f-library"}},
		"backup":      {"ordner", []string{"f.backup", "/m/lib/backup"}, "Ordner der Originale", []string{"f-backup", "f-library"}},
		"place":       {"dienste", []string{"f.concerts.latitude", "50"}, "Breitengrad und Längengrad", []string{"f-concerts.latitude", "f-concerts.longitude"}},
		"sign-in":     {"anmeldung", []string{"f.oidc.issuer", "https://auth.example.org"}, "alle drei oder keins", []string{"f-oidc.client_id", "f-oidc.issuer", "f-oidc.url"}},
		"shop":        {"hoerbuecher", []string{"f.libraries.0.audible", "xx"}, "bei Audible nicht", []string{"f-libraries.0.audible"}},
		"book folder": {"hoerbuecher", []string{"f.libraries.1.library", "/b/books/kids"}, "in einem anderen", []string{"f-libraries.0.library", "f-libraries.1.library"}},
		"same name":   {"hoerbuecher", []string{"f.libraries.1.name", "Bücher"}, "schon eine andere", []string{"f-libraries.0.name", "f-libraries.1.name"}},
		"same inbox":  {"hoerbuecher", []string{"f.libraries.1.library", "/k/books"}, "verschiedenen Namen", []string{"f-libraries.0.library", "f-libraries.1.library"}},
	} {
		t.Run(name, func(t *testing.T) {
			b := newSetupBench(t, folderLines+shelfLines+second)
			form := append(c.sent, sentBeside(c.topic, c.sent)...)
			body := b.send("/einstellungen/"+c.topic, http.StatusBadRequest, form...)
			b.holdsWrong(body, c.said, c.want)
		})
	}
}

// sentBeside are the entries the page sends along, as they stand.
func sentBeside(topic string, sent []string) (out []string) {
	standing := map[string][]string{
		"zeiten":      {"f.check_hours", "02:00-06:00"},
		"dienste":     {"f.answers_for", "168h", "f.misses_for", "24h", "f.concerts.latitude", "", "f.concerts.longitude", ""},
		"ordner":      {"f.inbox", "/m/in", "f.library", "/m/lib", "f.trash", "/m/trash", "f.backup", "", "f.database_copy", ""},
		"anmeldung":   {"f.oidc.issuer", "", "f.oidc.client_id", "", "f.oidc.url", ""},
		"hoerbuecher": {"f.libraries.0.name", "Bücher", "f.libraries.0.library", "/b/books", "f.libraries.0.audible", "de", "f.libraries.1.name", "Kinder", "f.libraries.1.library", "/k/kids", "f.libraries.1.audible", "de"},
	}[topic]
	for i := 0; i+1 < len(standing); i += 2 {
		if !slices.Contains(sent, standing[i]) {
			out = append(out, standing[i], standing[i+1])
		}
	}
	return out
}

func (b setupBench) holdsWrong(body, said string, want []string) {
	b.t.Helper()
	if !strings.Contains(body, said) {
		b.t.Errorf("does not say %q", said)
	}
	if got := marked(body); !slices.Equal(got, want) {
		b.t.Errorf("marked %q, want %q", got, want)
	}
}

// A new library that does not work marks what was entered for it.
func TestSetupWrongNewLibrary(t *testing.T) {
	b := newSetupBench(t, folderLines+shelfLines)
	for _, c := range []struct {
		name, library, trash, said string
		want                       []string
	}{
		{"a/b", "/x/a", "/x/t", "kein „/“", []string{"neu-name"}},
		{"Neu", "/x/a", "/x/a/t", "in einem anderen", []string{"neu-library", "neu-trash"}},
		{"Neu", "/x/a", "t", "vollen Pfad", []string{"neu-trash"}},
	} {
		body := b.send("/einstellungen/bibliothek", http.StatusBadRequest, "name", c.name, "library", c.library, "trash", c.trash)
		b.holdsWrong(body, c.said, c.want)
		if got := strings.Count(body, "field-hint is-error"); got != len(c.want) {
			t.Errorf("%d hints stand out, want %d", got, len(c.want))
		}
	}
}

// The key of the sign-in has its place on the page of the sign-in.
func TestSetupSignInKey(t *testing.T) {
	b := newSetupBench(t, folderLines)
	const entry = `value="KONTOR_OIDC_SECRET"`
	b.shows("/einstellungen/anmeldung", "de", entry)
	if body := b.shows("/einstellungen/dienste", "de"); strings.Contains(body, entry) {
		t.Error("the services show the key of the sign-in")
	}
}
