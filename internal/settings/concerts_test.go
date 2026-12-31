package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/model"
)

// loaded reads a kontor.yaml with the usual folders and more.
func loaded(t *testing.T, more string) (Settings, error) {
	t.Helper()
	dir := t.TempDir()
	text := "inbox: /m/inbox\nlibrary: /m/library\ntrash: /m/trash\n" + more
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return decoded(dir)
}

func TestConcerts(t *testing.T) {
	for _, more := range []string{"", "concerts:\n"} {
		if set, err := loaded(t, more); err != nil || set.Concerts != nil {
			t.Error(more, set.Concerts, err)
		}
	}

	set, err := loaded(t, "concerts:\n  latitude: 0\n  longitude: -10.5\n")
	if err != nil || set.Concerts.Home() != (model.Point{Lat: 0, Lon: -10.5}) || set.Concerts.RadiusKm() != defaultRadiusKm {
		t.Fatal(set.Concerts, err)
	}
	set, err = loaded(t, "concerts: {latitude: 10, longitude: 20, radius_km: 25}\n")
	if err != nil || set.Concerts.RadiusKm() != 25 {
		t.Error(set.Concerts, err)
	}
}

// What is wrong is named, but never the place itself: errors go to the log.
func TestConcertsRefused(t *testing.T) {
	for _, more := range []string{
		"{}", "{latitude: 12.345}", "{longitude: 12.345}", "{latitude: 91.2345, longitude: 0}",
		"{latitude: 0, longitude: -181.2345}", "{latitude: .nan, longitude: 12.345}", "{latitude: '12,345', longitude: 0}",
		"{latitude: 0, longitude: 0, radius_km: -1}", "{latitude: 0, longitude: 0, radius_km: 30000}",
		"{latitude: 0, longitude: 0, city: x}",
	} {
		_, err := loaded(t, "concerts: "+more+"\n")
		if err == nil || strings.Contains(err.Error(), "345") {
			t.Errorf("%s: %v", more, err)
		}
	}
}

// The log gets what Load returns, so a section of the wrong shape is not quoted.
func TestConcertsNotQuoted(t *testing.T) {
	for _, more := range []string{
		`"51.2345,7.6543"`, "51.234567 7.654321", "[51.2345, 7.6543]", "{51.2345: 7.6543}",
		"{latitude: 1, longitude: 2, at51.2345: 7.6543}", "{latitude: 1, longitude: 2, radius_km: 51.2345 km}",
		"{latitude: 1, latitude: 51.2345, longitude: 2}",
	} {
		dir := t.TempDir()
		text := "inbox: /m/inbox\nlibrary: /m/library\ntrash: /m/trash\nconcerts: " + more + "\n"
		if err := os.WriteFile(filepath.Join(dir, FileName), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := Load(dir)
		if err == nil {
			t.Error(more, "taken")
			continue
		}
		said := strings.ReplaceAll(err.Error(), dir, "")
		if !strings.Contains(said, "line 4: concerts") || strings.Contains(said, "234") || strings.Contains(said, "654") {
			t.Errorf("%s: %s", more, said)
		}
	}
}
