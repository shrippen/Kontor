package setup

import (
	"log/slog"

	"kontor/internal/crypto"
	"kontor/internal/model"
)

const (
	// sealName keeps a key from passing for another's, or for a plugin's.
	sealName = "service/"
	// maxKey is how long a key may be, in bytes.
	maxKey = 4 << 10
)

// ErrBadKey means this cannot be a key, or belongs to none.
var ErrBadKey = model.BadInput("this is no key Kontor can take")

// From says where a key comes from.
type From string

const (
	FromNowhere From = "none"
	FromEnv     From = "env"   // the environment; it goes before a stored one
	FromStore   From = "store" // kontor.db
	FromLost    From = "lost"  // stored, but sealed with another KONTOR_SECRET_KEY
)

// Ring holds the keys of other services as they were when Kontor started.
type Ring struct {
	names  []string // those of the environment variables
	values map[string]string
	from   map[string]From
	box    *crypto.Box // nil: none can be stored
}

// NewRing reads the keys with these names. secret is KONTOR_SECRET_KEY. Stored
// keys that cannot be read count as not there.
func NewRing(names []string, env func(string) string, secret string, store Store) *Ring {
	out := &Ring{names: names, values: map[string]string{}, from: map[string]From{}, box: openBox(secret)}
	sealed, err := store.All()
	if err != nil {
		slog.Error("read the stored keys", "err", err)
	}
	for _, name := range names {
		out.values[name], out.from[name] = out.read(name, env(name), sealed[name])
		if out.from[name] == FromLost {
			slog.Warn("a stored key cannot be read: is KONTOR_SECRET_KEY another than before?", "key", name)
		}
	}
	return out
}

func (r *Ring) read(name, fromEnv string, sealed []byte) (string, From) {
	switch {
	case fromEnv != "":
		return fromEnv, FromEnv
	case len(sealed) == 0:
		return "", FromNowhere
	case r.box == nil:
		return "", FromLost
	}
	value, err := r.box.Open(sealName+name, sealed)
	if err != nil {
		return "", FromLost
	}
	return value, FromStore
}

// Origins tells of each key where it comes from.
func (r *Ring) Origins() map[string]string {
	out := map[string]string{}
	for name, from := range r.from {
		out[name] = string(from)
	}
	return out
}

// Get is a key, or "".
func (r *Ring) Get(name string) string { return r.values[name] }
