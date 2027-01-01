package settings

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"kontor/internal/model"
)

// FieldKind says how a setting is entered.
type FieldKind string

const (
	KindText     FieldKind = "text"
	KindFolder   FieldKind = "folder"
	KindSwitch   FieldKind = "switch"
	KindNumber   FieldKind = "number"
	KindDuration FieldKind = "duration"
	KindChoice   FieldKind = "choice"
	KindList     FieldKind = "list" // written with commas
)

// Topic is a page of the settings.
type Topic string

const (
	TopicFolders  Topic = "ordner"
	TopicImport   Topic = "import"
	TopicBooks    Topic = "hoerbuecher"
	TopicServices Topic = "dienste"
	TopicRuns     Topic = "zeiten"
	TopicAccess   Topic = "anmeldung"
)

// Watch says whether a change asks for the password again.
type Watch int

const (
	Free    Watch = iota
	Guarded       // folders, what may be written, who may sign in, who gets a secret or is asked for tags
)

// Field is one setting of kontor.yaml with an entry on a page.
type Field struct {
	Path    string // "concerts.latitude"
	Topic   Topic
	Kind    FieldKind
	Watch   Watch
	Choices []string // of KindChoice and, as a hint, of KindList
}

// Key is the section of kontor.yaml the field is in.
func (f Field) Key() string { return KeyOf(f.Path) }

// KeyOf is the section a path is in: "concerts" of "concerts.latitude".
func KeyOf(path string) string {
	key, _, _ := strings.Cut(path, ".")
	return key
}

// Fields are all settings but those with a page of their own (PathsKey,
// TagsKey, ArtistsKey) and the libraries (BookFields); a test wants each.
func Fields() []Field {
	sources := make([]string, len(model.LyricSources))
	for i, source := range model.LyricSources {
		sources[i] = string(source)
	}
	on := func(topic Topic, kind FieldKind, paths ...string) (out []Field) {
		for _, path := range paths {
			out = append(out, Field{Path: path, Topic: topic, Kind: kind})
		}
		return out
	}
	guarded := func(fields []Field) []Field {
		for i := range fields {
			fields[i].Watch = Guarded
		}
		return fields
	}
	return slices.Concat(
		guarded(on(TopicFolders, KindFolder, "library", "inbox", "trash", "artist_images", "backup", "database_copy")),
		guarded(on(TopicFolders, KindSwitch, "read_only")),

		on(TopicImport, KindNumber, "sure"),
		on(TopicImport, KindDuration, "quiet_for"),
		on(TopicImport, KindList, "search_again"),
		on(TopicImport, KindSwitch, "tidy", "genres", "tempo", "key", "loudness"),
		on(TopicImport, KindNumber, "loudness_target"),
		on(TopicImport, KindSwitch, "lyrics"),
		[]Field{{Path: "lyrics_sources", Topic: TopicImport, Kind: KindList, Choices: sources}},
		on(TopicImport, KindSwitch, "fingerprint"),
		[]Field{
			{Path: "prefer_release.status", Topic: TopicImport, Kind: KindList, Choices: releaseStates},
			{Path: "prefer_release.country", Topic: TopicImport, Kind: KindList},
			{Path: "prefer_release.format", Topic: TopicImport, Kind: KindList},
			{Path: "prefer_release.date", Topic: TopicImport, Kind: KindChoice, Choices: []string{string(DateEarliest), string(DateLatest)}},
		},

		guarded(on(TopicServices, KindText, "navidrome")), // gets the password of its account
		on(TopicServices, KindNumber, "navidrome_library"),
		on(TopicServices, KindSwitch, "discover"),
		on(TopicServices, KindNumber, "concerts.latitude", "concerts.longitude", "concerts.radius_km"),
		guarded(on(TopicServices, KindText, "musicbrainz.url")), // what it answers becomes tags
		on(TopicServices, KindNumber, "musicbrainz.per_second"),
		on(TopicServices, KindDuration, "answers_for", "misses_for"),

		on(TopicRuns, KindDuration, "scan_every"),
		on(TopicRuns, KindText, "check_hours"),
		on(TopicRuns, KindSwitch, "check_sound"),
		[]Field{{Path: "report", Topic: TopicRuns, Kind: KindChoice, Choices: []string{"", string(model.ReportDaily), string(model.ReportWeekly)}}},

		guarded(on(TopicAccess, KindText, "listen")),
		guarded(on(TopicAccess, KindList, "trusted_proxies")),
		guarded(on(TopicAccess, KindText, "oidc.issuer", "oidc.client_id", "oidc.url")),
		guarded(on(TopicAccess, KindList, "oidc.allowed")),
	)
}

// LibrariesKey is the section of the libraries besides the music.
const LibrariesKey = "libraries"

// NamesLibrary says whether a path is the name of a library: "libraries.2.name".
func NamesLibrary(path string) bool {
	return strings.HasPrefix(path, LibrariesKey+".") && strings.HasSuffix(path, ".name")
}

// BookFields are the settings of the library of audiobooks with this number.
func BookFields(number int) []Field {
	at := func(name string) string { return LibrariesKey + "." + strconv.Itoa(number) + "." + name }
	return []Field{
		{Path: at("name"), Topic: TopicBooks, Kind: KindText, Watch: Guarded},
		{Path: at("library"), Topic: TopicBooks, Kind: KindFolder, Watch: Guarded},
		{Path: at("trash"), Topic: TopicBooks, Kind: KindFolder, Watch: Guarded},
		{Path: at("audible"), Topic: TopicBooks, Kind: KindChoice, Choices: model.AudibleShops},
	}
}

const radiusPath = "concerts.radius_km"

// Whole completes the values of a form: without a place the radius goes too, as
// the section may not stand without one.
func Whole(values map[string]string) {
	latitude, a := values["concerts.latitude"]
	longitude, b := values["concerts.longitude"]
	if a && b && strings.TrimSpace(latitude+longitude) == "" {
		values[radiusPath] = ""
	}
}

// Value is a setting as its field shows it; "" for none.
func (s Settings) Value(path string) string {
	v := reflect.ValueOf(s)
	for _, name := range strings.Split(path, ".") {
		if v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return ""
			}
			v = v.Elem()
		}
		if v = below(v, name); !v.IsValid() {
			return ""
		}
	}
	if path == radiusPath && v.IsZero() {
		return "" // not given; 0 is no radius
	}
	if strings.HasSuffix(path, ".audible") && v.IsZero() {
		return model.AudibleShop // what holds then
	}
	return written(v)
}

// below is a field by its name in kontor.yaml, or an entry by its number.
func below(v reflect.Value, name string) reflect.Value {
	if v.Kind() == reflect.Slice {
		if at, err := strconv.Atoi(name); err == nil && at < v.Len() {
			return v.Index(at)
		}
		return reflect.Value{}
	}
	for i := range v.NumField() {
		if yamlName(v.Type().Field(i)) == name {
			return v.Field(i)
		}
	}
	return reflect.Value{}
}

// written is a value as it is entered: a list with commas, 6h and not 6h0m0s.
func written(v reflect.Value) string {
	switch value := v.Interface().(type) {
	case time.Duration:
		return shortTime(value)
	case fmt.Stringer:
		return value.String()
	}
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return ""
		}
		return written(v.Elem())
	case reflect.Slice:
		out := make([]string, v.Len())
		for i := range out {
			out[i] = written(v.Index(i))
		}
		return strings.Join(out, ", ")
	case reflect.Float64:
		return strconv.FormatFloat(v.Float(), 'f', -1, 64)
	}
	return fmt.Sprint(v.Interface())
}

func shortTime(d time.Duration) string {
	text := d.String()
	if strings.HasSuffix(text, "m0s") {
		text = strings.TrimSuffix(text, "0s")
	}
	if strings.HasSuffix(text, "h0m") {
		text = strings.TrimSuffix(text, "0m")
	}
	return text
}

// Node is what a field's text becomes in kontor.yaml; nil takes the setting
// out, so that its default holds. The hours of the checks may be none at all,
// which is not their default.
func (f Field) Node(text string) *yaml.Node {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if f.Kind == KindList {
		list := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Style: yaml.FlowStyle}
		for _, one := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == '\n' }) {
			if one = strings.TrimSpace(one); one != "" {
				list.Content = append(list.Content, scalar(one))
			}
		}
		return list
	}
	switch {
	case text == "" && f.Path != "check_hours":
		return nil
	case f.Kind == KindSwitch, f.Kind == KindNumber, f.Kind == KindDuration:
		// As it stands: what is no number is refused when it is read.
		return &yaml.Node{Kind: yaml.ScalarNode, Value: strings.Replace(text, ",", ".", 1)}
	}
	return scalar(text)
}

// scalar is a text, in quotes where YAML would read something else.
func scalar(text string) *yaml.Node {
	node := &yaml.Node{}
	node.SetString(text)
	return node
}

// Section is what the settings hold under a key of kontor.yaml.
func (s Settings) Section(key string) any {
	v := below(reflect.ValueOf(s), key)
	if !v.IsValid() {
		return nil
	}
	return v.Interface()
}

// booksEntry is a new library of audiobooks, with the rules of
// kontor.example.yaml.
const booksEntry = `kind: audiobook
paths:
  rules:
    - when: { inseries: "1" }
      path: '$author/$series/%if{$haspart,Band $part - }%if{$year,$year - }$title%if{$narrator, {$narrator$}}/$title'
    - path: '$author/%if{$year,$year - }$title%if{$narrator, {$narrator$}}/$title'
  replace:
    - { find: '^\.', put: _ }
    - { find: '[\x00-\x1f]', put: _ }
    - { find: '[<>:"\?\*\|\\]', put: _ }
    - { find: '\.$', put: _ }
    - { find: '\s+$', put: '' }
`

// NewBooks is the entry of a new library of audiobooks.
func NewBooks(name, folder, trash string) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(booksEntry), &doc); err != nil {
		return nil, err
	}
	entry := doc.Content[0]
	head := []*yaml.Node{scalar("name"), scalar(name), scalar("library"), scalar(folder), scalar("trash"), scalar(trash)}
	entry.Content = append(head, entry.Content...)
	return entry, nil
}
