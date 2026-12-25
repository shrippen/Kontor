package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// version is the protocol Kontor speaks.
const version = 1

// maxReleases is how many hits one answer may hold.
const maxReleases = 1000

// Capability is a command a plugin offers.
type Capability string

// The commands a plugin may offer; describe every plugin answers.
const (
	CanAuth     Capability = "auth"
	CanReleases Capability = "releases"
	CanSearch   Capability = "search"
	CanFetch    Capability = "fetch"

	describe Capability = "describe"
)

var (
	errVersion  = errors.New("speaks another protocol version")
	errTooMany  = errors.New("too many releases")
	errNoResult = errors.New("done without a session")
)

// Description is what a plugin says about itself.
type Description struct {
	Name         string       `json:"name"`
	Version      string       `json:"version"`
	Capabilities []Capability `json:"capabilities"`
	Fields       []Field      `json:"fields"`
}

// Field is a setting the plugin wants from the user.
type Field struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Secret bool   `json:"secret"`
}

// UnmarshalJSON takes a field for a secret unless the plugin says no.
func (f *Field) UnmarshalJSON(data []byte) error {
	type plain Field
	read := plain{Secret: true}
	if err := json.Unmarshal(data, &read); err != nil {
		return err
	}
	*f = Field(read)
	return nil
}

// Access goes along with a request: what auth delivered and the settings.
// Both are secrets, except the settings named in Open. Hidden are further
// secrets of the request that no error may show; the plugin is not sent them.
type Access struct {
	Session  string            `json:"session,omitempty"`
	Settings map[string]string `json:"settings,omitempty"`
	Open     []string          `json:"-"`
	Hidden   []string          `json:"-"`
}

// Prompt is what the user needs to sign in.
type Prompt struct {
	URL  string `json:"url"`
	Code string `json:"code"`
}

// Query is what to search an album by.
type Query struct {
	Artist  string `json:"artist,omitempty"`
	Title   string `json:"title,omitempty"`
	Barcode string `json:"barcode,omitempty"`
	Tracks  int    `json:"tracks,omitempty"`
	// URL is an address the user gave instead of the rest.
	URL string `json:"url,omitempty"`
}

// Release is an album a plugin knows. Ref is what Fetch takes.
type Release struct {
	Ref     string `json:"ref"`
	Title   string `json:"title"`
	Artist  string `json:"artist"`
	Date    string `json:"date"`
	Tracks  int    `json:"tracks"`
	Quality string `json:"quality"`
	URL     string `json:"url"`
	Barcode string `json:"barcode"`
}

// Order says what to fetch and where to: Dir is an absolute path.
type Order struct {
	Ref     string `json:"ref,omitempty"`
	Quality string `json:"quality,omitempty"`
	Dir     string `json:"dir,omitempty"`
}

// Download is what a plugin says it fetched. Kontor has to check it.
type Download struct {
	Files     int    `json:"files"`
	SourceURL string `json:"source_url"`
}

// request is the one line Kontor writes.
type request struct {
	Cmd Capability `json:"cmd"`
	ID  string     `json:"id"`
	Access
	Query
	Order
}

// Describe asks what the plugin is; another protocol version is refused.
func (p Plugin) Describe(ctx context.Context) (Description, error) {
	var done json.RawMessage
	if err := p.run(ctx, request{Cmd: describe}, nil, &done); err != nil {
		return Description{}, err
	}
	// The version first: another one may give the rest another shape.
	var answer struct {
		Protocol int `json:"protocol"`
	}
	if err := p.decode(describe, done, &answer); err != nil {
		return Description{}, err
	}
	if answer.Protocol != version {
		return Description{}, fmt.Errorf("plugin %s: %w: %d, not %d", p.Name, errVersion, answer.Protocol, version)
	}

	var description Description
	err := p.decode(describe, done, &description)
	return description, err
}

// Auth signs in. show gets what the user has to do; the session that comes
// back is opaque and goes into Access from then on.
func (p Plugin) Auth(ctx context.Context, access Access, show func(Prompt)) (string, error) {
	var done json.RawMessage
	err := p.run(ctx, request{Cmd: CanAuth, Access: access}, func(line reply) {
		var prompt Prompt
		if json.Unmarshal(line.Prompt, &prompt) == nil {
			show(prompt)
		}
	}, &done)
	if err != nil {
		return "", err
	}

	var answer struct {
		Session string `json:"session"`
	}
	// The decoder's error is dropped: it may quote the session.
	if json.Unmarshal(done, &answer) != nil || answer.Session == "" {
		return "", fmt.Errorf("plugin %s %s: %w", p.Name, CanAuth, errNoResult)
	}
	return answer.Session, nil
}

// Releases asks for the new releases of an artist.
func (p Plugin) Releases(ctx context.Context, access Access, artist string) ([]Release, error) {
	return p.list(ctx, request{Cmd: CanReleases, Access: access, Query: Query{Artist: artist}})
}

// Search looks for an album.
func (p Plugin) Search(ctx context.Context, access Access, query Query) ([]Release, error) {
	return p.list(ctx, request{Cmd: CanSearch, Access: access, Query: query})
}

// Fetch loads an album into order.Dir and reports how far it is.
func (p Plugin) Fetch(ctx context.Context, access Access, order Order, progress func(done, total int)) (Download, error) {
	var download Download
	err := p.run(ctx, request{Cmd: CanFetch, Access: access, Order: order}, func(line reply) {
		var at struct {
			Done  int `json:"done"`
			Total int `json:"total"`
		}
		if json.Unmarshal(line.Progress, &at) == nil {
			progress(at.Done, at.Total)
		}
	}, &download)
	return download, err
}

// list runs a command that answers with releases.
func (p Plugin) list(ctx context.Context, ask request) ([]Release, error) {
	var answer struct {
		Releases []Release `json:"releases"`
	}
	if err := p.run(ctx, ask, nil, &answer); err != nil {
		return nil, err
	}
	if len(answer.Releases) > maxReleases {
		return nil, fmt.Errorf("plugin %s %s: %w: %d, at most %d", p.Name, ask.Cmd, errTooMany, len(answer.Releases), maxReleases)
	}
	return answer.Releases, nil
}

// decode reads what came with done.
func (p Plugin) decode(cmd Capability, done json.RawMessage, into any) error {
	if err := json.Unmarshal(done, into); err != nil {
		return fmt.Errorf("plugin %s %s: the answer does not fit: %w", p.Name, cmd, err)
	}
	return nil
}
