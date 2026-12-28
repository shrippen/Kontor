package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// openedWithKey is the program with a Last.fm key.
func openedWithKey(t *testing.T) *app {
	t.Helper()
	config(t, testkit.Folders(t), false)
	t.Setenv(lastfmKeyEnv, "key")
	path := filepath.Join(os.Getenv(configEnv), "kontor.yaml")
	genres := bytes.Replace(readFile(t, path), []byte("genres: false"), []byte("genres: true"), 1)
	if err := os.WriteFile(path, genres, 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.db.Close() })
	return a
}

// private reads a field nothing exports, also through pointers and interfaces.
func private(of any, path ...string) reflect.Value {
	v := reflect.ValueOf(of)
	for _, name := range path {
		for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
			v = v.Elem()
		}
		v = v.FieldByName(name)
	}
	return v
}

// sourceOf is the source of suggestions of this service.
func sourceOf(t *testing.T, a *app, service model.OutsideService) reflect.Value {
	t.Helper()
	sources := private(a.finds, "parts", "Sources")
	for i := range sources.Len() {
		if model.OutsideService(sources.Index(i).FieldByName("Name").String()) == service {
			return sources.Index(i).FieldByName("Source").Elem()
		}
	}
	t.Fatal("no source", service)
	return reflect.Value{}
}

// Each service gets one request a second: whoever asks it shares the pace.
func TestSharedPace(t *testing.T) {
	a := openedWithKey(t)

	pictures := private(a.library, "pictures", "Sources", "deezerAPI", "limiter")
	suggestions := sourceOf(t, a, model.ServiceDeezer).Elem().FieldByName("service").Elem().FieldByName("pace")
	if pictures.Pointer() != suggestions.Pointer() {
		t.Error("Deezer has a pace for covers and another for suggestions")
	}

	if genres := private(a.prep, "genres").Elem(); genres.Pointer() != sourceOf(t, a, model.ServiceLastfm).Pointer() {
		t.Error("Last.fm has a client for genres and another for suggestions")
	}
}
