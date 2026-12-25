package testkit

import (
	"reflect"
	"time"
	"unsafe"

	"golang.org/x/time/rate"

	"kontor/internal/drivers/musicbrainz"
)

// Unpaced lifts what a MusicBrainz client waits between requests, one a
// second and longer for a busy service, for a client that asks a server of
// the test: the tests spent most of their time on it. TestNewLimits of the
// driver covers both waits. It offers no way to set them, so this reaches
// for the fields and panics if one is gone.
func Unpaced(client *musicbrainz.Client) *musicbrainz.Client {
	set(client, "limiter", rate.NewLimiter(rate.Inf, 1))
	set(client, "pause", time.Duration(0))
	return client
}

// set writes a private field of a client.
func set(client *musicbrainz.Client, name string, value any) {
	field := reflect.ValueOf(client).Elem().FieldByName(name)
	reflect.NewAt(field.Type(), unsafe.Pointer(field.UnsafeAddr())).Elem().Set(reflect.ValueOf(value))
}
