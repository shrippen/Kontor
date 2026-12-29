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
	// The limiter is shared with what asks: change it, do not replace it.
	(*field[*rate.Limiter](client, "limiter")).SetLimit(rate.Inf)
	*field[time.Duration](client, "pause") = 0
	return client
}

// field reaches a private field of a client.
func field[T any](client *musicbrainz.Client, name string) *T {
	found := reflect.ValueOf(client).Elem().FieldByName(name)
	return (*T)(unsafe.Pointer(found.UnsafeAddr()))
}
