package crypto

import "kontor/internal/model"

// ErrNoKey means nothing can be sealed or opened, for lack of a good key.
var ErrNoKey = model.Unavailable("set KONTOR_SECRET_KEY to a key made with \"openssl rand -base64 32\"")

// State says what the key of the owner is good for.
type State string

const (
	KeyOK      State = ""
	KeyMissing State = "missing"
	KeyWeak    State = "weak"
	KeyWrong   State = "wrong" // what is stored does not open with it; told by who opens it
)

// Locks says whether nothing can be stored.
func (s State) Locks() bool { return s == KeyMissing || s == KeyWeak }

// Area is who a vault belongs to. It is part of the name a secret is sealed
// under, so none passes for that of another area. Never change one: what is
// stored under it would not open again.
type Area string

const (
	Plugins Area = "plugin/"  // the access of each plugin
	Supply  Area = "supply/"  // the Git server the plugins come from
	Keys    Area = "service/" // the keys of other services
)

// Vault seals and opens the secrets of one area. It is there without a usable
// key too, and then says so.
type Vault struct {
	area  Area
	box   *sealer // nil without a usable key
	state State
}

// NewVault returns the vault of an area. secret is KONTOR_SECRET_KEY.
func NewVault(area Area, secret string) Vault {
	if secret == "" {
		return Vault{area: area, state: KeyMissing}
	}
	box, err := newSealer(secret)
	if err != nil {
		return Vault{area: area, state: KeyWeak}
	}
	return Vault{area: area, box: box}
}

// State says whether the key is usable.
func (v Vault) State() State { return v.state }

// Seal encrypts a text under a name of the area.
func (v Vault) Seal(name, text string) ([]byte, error) {
	if v.box == nil {
		return nil, ErrNoKey
	}
	return v.box.Seal(string(v.area)+name, text), nil
}

// Open decrypts what Seal made under this name; ErrOpen if that was with
// another key.
func (v Vault) Open(name string, sealed []byte) (string, error) {
	if v.box == nil {
		return "", ErrNoKey
	}
	return v.box.Open(string(v.area)+name, sealed)
}
