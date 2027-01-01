// Package settings reads kontor.yaml. Secrets never go there.
package settings

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"kontor/internal/model"
)

// FileName is the settings file in the config folder.
const FileName = "kontor.yaml"

const (
	defaultScanEvery = 6 * time.Hour
	// shortestScanEvery keeps scans from running back to back: one over
	// the network takes a minute even when nothing changed.
	shortestScanEvery = 10 * time.Minute

	// defaultSure is the match in percent from which an album in auto
	// imports itself (E-05); below lowestSure a guess would import.
	defaultSure = 95
	lowestSure  = 80

	// defaultQuiet is how long nothing may have been written to an inbox
	// folder before it is touched (E-06); below shortestQuiet the pause
	// between two files of a download would pass for its end.
	defaultQuiet  = 30 * time.Second
	shortestQuiet = 10 * time.Second

	// shortestAgain keeps the waiting place from asking MusicBrainz for the
	// same albums all day.
	shortestAgain = time.Hour

	// defaultTarget is the loudness beets' tags in the library lead to, in
	// LUFS; ReplayGain 2.0 says -18.
	defaultTarget  = -23.0
	quietestTarget = -31.0
	loudestTarget  = -10.0

	// Other services are asked again after a week, "nothing there" after
	// a day: what is missing may be added soon.
	defaultAnswersFor = 7 * 24 * time.Hour
	defaultMissesFor  = 24 * time.Hour
)

// The errors name no address: it may hold a password.
var (
	errAddress = fault(faultNavidrome, errors.New("navidrome: need an address such as http://navidrome:4533, without query"), "navidrome")
	errLogin   = fault(faultLogin, errors.New("navidrome: the address must not hold a user or password; they come from KONTOR_NAVIDROME_USER and KONTOR_NAVIDROME_PASSWORD"), "navidrome")
)

// Settings is the content of kontor.yaml.
type Settings struct {
	Inbox   string `yaml:"inbox"`
	Library string `yaml:"library"`
	// Trash must be outside of the library; on another file system it needs
	// rsync.
	Trash string `yaml:"trash"`
	// Backup holds the originals of audiobooks, "" for none; see checkBackup.
	Backup string `yaml:"backup"`
	// DatabaseCopy is a second folder for the daily copies of kontor.db, "" for
	// none; see checkDatabaseCopy.
	DatabaseCopy string `yaml:"database_copy"`
	// ArtistImages is Navidrome's ArtistImageFolder (C-02), "" for none: the
	// pictures of artists without a folder of their own go there.
	ArtistImages string `yaml:"artist_images"`
	// Libraries are those besides the music (G-01).
	Libraries []Library `yaml:"libraries"`
	// ReadOnly keeps every music file as it is. On until switched off.
	ReadOnly bool   `yaml:"read_only"`
	Listen   string `yaml:"listen"`
	// TrustedProxies are those whose X-Forwarded-For names who is signing
	// in; none by default.
	TrustedProxies []Proxy `yaml:"trusted_proxies"`
	// OIDC signs in at a provider beside the password (A-08).
	OIDC OIDC `yaml:"oidc"`
	// ScanEvery is how often the server reads what changed in the library.
	ScanEvery time.Duration `yaml:"scan_every"`
	// CheckHours is when the server checks the files of the library for
	// damage: "02:00-06:00"; empty: never.
	CheckHours Hours `yaml:"check_hours"`
	// Sure is the match in percent from which an album in auto imports
	// itself.
	Sure int `yaml:"sure"`
	// QuietFor is how long nothing may have been written to an inbox
	// folder before it is searched or imported.
	QuietFor time.Duration `yaml:"quiet_for"`
	// SearchAgain is how long an album in prepare waits after each search
	// for the next; the last one repeats.
	SearchAgain []time.Duration `yaml:"search_again"`
	// ArtistLanguage says which name artists get on import, by country.
	ArtistLanguage ArtistLanguage `yaml:"artist_language"`
	// PreferRelease picks among editions that match equally well.
	PreferRelease PreferRelease `yaml:"prefer_release"`
	// Lyrics asks for the lyrics of each track on import; only sure ones are
	// written (Y-01).
	Lyrics bool `yaml:"lyrics"`
	// LyricsSources are the services asked for lyrics, in this order.
	LyricsSources []model.LyricSource `yaml:"lyrics_sources"`
	// Loudness has ffmpeg decode each track on import, once, for its
	// loudness tags (E-17).
	Loudness bool `yaml:"loudness"`
	// Tempo has ffmpeg tell the BPM of each imported track without one (E-17).
	Tempo bool `yaml:"tempo"`
	// Key has keyfinder-cli tell the key of each imported track without one
	// (E-17).
	Key bool `yaml:"key"`
	// Genres asks Last.fm for the genres of imported tracks without one
	// (E-17); the key for it comes from the environment.
	Genres bool `yaml:"genres"`
	// Fingerprint asks AcoustID by the sound of the files when their tags
	// lead to no sure release (E-16); the keys for it come from the
	// environment.
	Fingerprint bool `yaml:"fingerprint"`
	// CheckSound asks AcoustID in the quiet hours whether the files of the
	// library sound like the recordings their tags name (#290); fingerprint
	// and length of each file leave the machine. It needs the keys of
	// Fingerprint.
	CheckSound bool `yaml:"check_sound"`
	// Discover suggests music the library lacks (#285): it asks ListenBrainz,
	// Deezer, Last.fm with a key, and MusicBrainz for artists of the library.
	Discover bool `yaml:"discover"`
	// Concerts shows concerts near a place of artists of the owner (#378); nil:
	// none are asked for.
	Concerts *Concerts `yaml:"concerts,omitempty"`
	// LoudnessTarget is what ReplayGain leads to, in LUFS. The whole library
	// must share it, or new albums play louder than old ones.
	LoudnessTarget float64 `yaml:"loudness_target"`
	// Tidy empties the comment of each imported track and removes its
	// embedded pictures when the album keeps its cover as a file, its own
	// or one taken out of the tracks (E-18).
	Tidy bool `yaml:"tidy"`
	// Navidrome is the address of the server told about changes; empty: none.
	Navidrome string `yaml:"navidrome"`
	// NavidromeLibrary is Navidrome's number of the music library.
	NavidromeLibrary int `yaml:"navidrome_library"`
	// Report is how often a short message tells what came in, waits and
	// failed; "": never.
	Report model.ReportEvery `yaml:"report"`
	// MusicBrainz is the server asked for releases, the public one or a
	// mirror of one's own.
	MusicBrainz MusicBrainz `yaml:"musicbrainz"`
	// AnswersFor and MissesFor say how long an answer of MusicBrainz,
	// LRCLIB, Last.fm or AcoustID is kept, the second one "nothing there"; 0 keeps none.
	AnswersFor time.Duration `yaml:"answers_for"`
	MissesFor  time.Duration `yaml:"misses_for"`
	Paths      Paths         `yaml:"paths"`
	Tags       Tags          `yaml:"tags"`
}

// Library is one more library beside the music. It shares the inbox and has a
// trash of its own.
type Library struct {
	// Name stays with every change of the library in kontor.db: under
	// another name it is another library.
	Name    string `yaml:"name"`
	Kind    string `yaml:"kind"`
	Library string `yaml:"library"`
	Trash   string `yaml:"trash"`
	// Audible is the country whose shop is asked for its books; Shop has the
	// default.
	Audible string `yaml:"audible"`
	// Paths are its rules for folder and file names, with the fields of a book.
	Paths Paths `yaml:"paths"`
}

// Inbox is the folder of the inbox whose folders are books for this library.
// It has the name of the library's own folder:
//
//	library: /audio/Audiobooks ─► auto/Audiobooks
func (l Library) Inbox() string {
	return path.Join(model.LaneAuto, filepath.Base(filepath.Clean(l.Library)))
}

// PreviewInbox is the folder like Inbox whose books are never taken in by themselves:
//
//	library: /audio/Audiobooks ─► preview/Audiobooks
func (l Library) PreviewInbox() string {
	return path.Join(model.LanePreview, filepath.Base(filepath.Clean(l.Library)))
}

// Shop is the country of Audible for the books of this library.
func (l Library) Shop() string { return cmp.Or(l.Audible, model.AudibleShop) }

// kindAudiobook is the only kind of library besides the music so far.
const kindAudiobook = "audiobook"

// Paths are the rules for folder and file names (package paths).
type Paths struct {
	Rules   []PathRule    `yaml:"rules"`
	Replace []Replacement `yaml:"replace,omitempty"`
	MaxName int           `yaml:"max_name,omitempty"`
}

// ReadPaths reads rules as they stand below "paths:" in kontor.yaml, with
// that line or without it.
func ReadPaths(text string) (Paths, error) {
	var file struct {
		Paths Paths `yaml:"paths"`
	}
	if err := decodeSection(text, PathsKey, &file, &file.Paths); err != nil {
		return Paths{}, err
	}
	return file.Paths, nil
}

// ReadTags reads rules as they stand below "tags:" in kontor.yaml, with that
// line or without it.
func ReadTags(text string) (Tags, error) {
	var file struct {
		Tags Tags `yaml:"tags"`
	}
	if err := decodeSection(text, TagsKey, &file, &file.Tags); err != nil {
		return Tags{}, err
	}
	return file.Tags, nil
}

// decodeSection reads what stands below "key:" in kontor.yaml, with that line or
// without it: with it into file, else into section, a field of file. What is
// not known is refused; an empty text leaves both as they are.
func decodeSection(text, key string, file, section any) error {
	into := section
	if hasKey(text, key) {
		into = file
	}

	if err := strict(text, into); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

// Text writes the rules as they stand in kontor.yaml.
func (t Tags) Text() (string, error) { return sectionText(TagsKey, t) }

// sectionText writes value below the key of its section.
func sectionText(key string, value any) (string, error) {
	var out strings.Builder
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	err := enc.Encode(map[string]any{key: value})
	return out.String(), err
}

// hasKey says whether a text has a key at its top, whatever else is wrong.
func hasKey(text, key string) bool {
	var doc yaml.Node
	if yaml.Unmarshal([]byte(text), &doc) != nil || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return false
	}
	pairs := doc.Content[0].Content
	for i := 0; i < len(pairs); i += 2 { // key, value, key, value
		if pairs[i].Value == key {
			return true
		}
	}
	return false
}

func strict(text string, into any) error {
	if err := checkSpread([]byte(text)); err != nil {
		return err
	}
	dec := yaml.NewDecoder(strings.NewReader(text))
	dec.KnownFields(true)
	return dec.Decode(into)
}

// Text writes the rules as they stand in kontor.yaml.
func (p Paths) Text() (string, error) { return sectionText(PathsKey, p) }

// PathRule is a path format for the albums that fit When.
type PathRule struct {
	When map[string]string `yaml:"when,omitempty"`
	Path string            `yaml:"path"`
}

// Replacement changes what a regular expression finds in a name.
type Replacement struct {
	Find string `yaml:"find"`
	Put  string `yaml:"put"`
}

// Tags says how MusicBrainz' tags meet those a file has (package plan).
type Tags struct {
	Keep   []string `yaml:"keep"`
	Ignore []string `yaml:"ignore"`
	Remove []string `yaml:"remove"`
	Genres Genres   `yaml:"genres,omitempty"`
}

// Genres says which genres become others or are left out (package plan).
type Genres struct {
	Map  map[string]GenreList `yaml:"map,omitempty"`
	Drop []string             `yaml:"drop,omitempty"`
}

// GenreList is what a genre becomes: written as one name or a list.
type GenreList []string

// UnmarshalYAML takes "Rock" as [Rock].
func (l *GenreList) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.ScalarNode {
		return node.Decode((*[]string)(l))
	}
	var one string
	err := node.Decode(&one)
	*l = GenreList{one}
	return err
}

// defaultAgain is 1, 3 and 7 days, then every week: a new release is mostly
// entered soon or not for long.
func defaultAgain() []time.Duration {
	return []time.Duration{day, 3 * day, 7 * day}
}

// Load reads the file in the config folder and checks where the folders lie.
func Load(configDir string) (Settings, error) {
	set, err := decoded(configDir)
	if err != nil {
		return set, err
	}
	if err := errors.Join(set.checkBackup(configDir), set.checkDatabaseCopy(configDir)); err != nil {
		return set, fmt.Errorf("%s: %w", filepath.Join(configDir, FileName), err)
	}
	return set, nil
}

// ListenOf is only the address of the server. It asks no disk but that of the
// config folder: the health check has no time for one that hangs.
func ListenOf(configDir string) (string, error) {
	// Saved settings take effect with the restart, which may wait.
	if on, err := readTrial(configDir); err == nil && on.Before != "" && on.Tried == "" && on.Why == "" {
		data, err := os.ReadFile(on.Before)
		if err != nil {
			return "", err
		}
		set, err := decodedFrom(bytes.NewReader(data))
		return set.Listen, err
	}
	set, err := decoded(configDir)
	return set.Listen, err
}

// Check reads the text of a settings file as Load would from the config folder.
func Check(configDir string, data []byte) (Settings, error) {
	set, err := decodedFrom(bytes.NewReader(data))
	if err != nil {
		return set, err
	}
	return set, errors.Join(set.checkBackup(configDir), set.checkDatabaseCopy(configDir))
}

func decoded(configDir string) (Settings, error) {
	path := filepath.Join(configDir, FileName)
	file, err := os.Open(path)
	if err != nil {
		return defaults(), err
	}
	defer file.Close()

	set, err := decodedFrom(file)
	if err != nil {
		return set, fmt.Errorf("%s: %w", path, err)
	}
	return set, nil
}

// defaults are the settings of an empty file.
func defaults() Settings {
	return Settings{ReadOnly: true, Listen: ":8080", ScanEvery: defaultScanEvery, CheckHours: defaultHours, Sure: defaultSure, QuietFor: defaultQuiet, SearchAgain: defaultAgain(), ArtistLanguage: DefaultArtistLanguage(), PreferRelease: defaultPreferRelease(), Lyrics: true, LyricsSources: slices.Clone(model.LyricSources), Loudness: true, Tempo: true, Key: true, Genres: true, Fingerprint: true, Discover: true, LoudnessTarget: defaultTarget, Tidy: true,
		AnswersFor: defaultAnswersFor, MissesFor: defaultMissesFor, NavidromeLibrary: 1, MusicBrainz: defaultMusicBrainz()}
}

func decodedFrom(file io.Reader) (Settings, error) {
	set := defaults()
	text, err := io.ReadAll(file)
	if err != nil {
		return set, err
	}
	if err := checkSpread(text); err != nil {
		return set, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(text))
	dec.KnownFields(true)
	if err := dec.Decode(&set); err != nil && !errors.Is(err, io.EOF) {
		return set, err
	}
	if err := set.check(); err != nil {
		return set, err
	}
	set.MusicBrainz = set.MusicBrainz.slashed()
	return set, nil
}

// Folders returns the three music folders, and that of the artist pictures if
// one is set.
func (s Settings) Folders() map[model.Root]string {
	out := s.FoldersOf(Library{Library: s.Library, Trash: s.Trash})
	if s.ArtistImages != "" {
		out[model.RootArtists] = filepath.Clean(s.ArtistImages)
	}
	return out
}

// FoldersOf returns the folders of one more library; the inbox is that of
// the music.
func (s Settings) FoldersOf(library Library) map[model.Root]string {
	return map[model.Root]string{
		model.RootInbox:   filepath.Clean(s.Inbox),
		model.RootLibrary: filepath.Clean(library.Library),
		model.RootTrash:   filepath.Clean(library.Trash),
	}
}

// check refuses values out of range, as scans back to back, and folders
// that do not fit.
func (s Settings) check() error {
	if s.ScanEvery < shortestScanEvery {
		return fault(faultScan, fmt.Errorf("scan_every: at least %v, got %v", shortestScanEvery, s.ScanEvery), "scan_every")
	}
	if s.Sure < lowestSure || s.Sure > 100 {
		return fault(faultSure, fmt.Errorf("sure: from %d to 100, got %d", lowestSure, s.Sure), "sure")
	}
	if s.QuietFor < shortestQuiet {
		return fault(faultQuiet, fmt.Errorf("quiet_for: at least %v, got %v", shortestQuiet, s.QuietFor), "quiet_for")
	}
	if err := checkAgain(s.SearchAgain); err != nil {
		return err
	}
	for _, part := range []interface{ check() error }{s.ArtistLanguage, s.PreferRelease, s.MusicBrainz, s.OIDC, s.Concerts} {
		if err := part.check(); err != nil {
			return err
		}
	}
	if s.LoudnessTarget < quietestTarget || s.LoudnessTarget > loudestTarget {
		return fault(faultTarget, fmt.Errorf("loudness_target: from %v to %v LUFS, got %v", quietestTarget, loudestTarget, s.LoudnessTarget), "loudness_target")
	}
	if err := checkReport(s.Report); err != nil {
		return err
	}
	if err := checkSources(s.LyricsSources); err != nil {
		return err
	}
	if err := s.checkNavidrome(); err != nil {
		return err
	}
	if s.AnswersFor < 0 || s.MissesFor < 0 {
		return fault(faultAnswers, fmt.Errorf("answers_for, misses_for: not below 0, got %v and %v", s.AnswersFor, s.MissesFor), "answers_for", "misses_for")
	}
	return s.checkLibraries()
}

// checkReport takes daily, weekly or none.
func checkReport(every model.ReportEvery) error {
	if every != "" && every != model.ReportDaily && every != model.ReportWeekly {
		return fault(faultReport, fmt.Errorf("report: %s or %s, got %q", model.ReportDaily, model.ReportWeekly, every), "report")
	}
	return nil
}

// checkNavidrome refuses a library number or an address Navidrome cannot have.
func (s Settings) checkNavidrome() error {
	if s.NavidromeLibrary < 1 {
		return fault(faultNavidromeLibrary, fmt.Errorf("navidrome_library: more than 0, got %d", s.NavidromeLibrary), "navidrome_library")
	}
	return checkAddress(s.Navidrome)
}

// settingOf is the setting that names a folder of the music.
func settingOf(root model.Root) string {
	if root == model.RootArtists {
		return "artist_images"
	}
	return string(root)
}

// checkLibraries takes libraries told apart by name, all of whose folders lie
// beside each other. Each has a trash of its own: two could put files of the
// same name into a shared one.
func (s Settings) checkLibraries() error {
	folders := map[string]string{}
	for root, path := range s.Folders() {
		folders[settingOf(root)] = path
	}

	names := map[string]int{} // the number of the library of each
	for i, library := range s.Libraries {
		if strings.TrimSpace(library.Name) == "" {
			return fault(faultName, errors.New("libraries: each needs a name"), bookPath(i, "name"))
		}
		if strings.Contains(library.Name, "/") {
			// Addresses and jobs set the name before a /.
			return fault(faultSlash, fmt.Errorf("libraries: %s: a name has no /", library.Name), bookPath(i, "name"))
		}
		if first, twice := names[library.Name]; twice {
			return fault(faultTwice, fmt.Errorf("libraries: two are named %q", library.Name), bookPath(first, "name"), bookPath(i, "name"))
		}
		names[library.Name] = i
		if library.Kind != kindAudiobook {
			return fault(faultKind, fmt.Errorf("libraries: %s: kind: %s, got %q", library.Name, kindAudiobook, library.Kind)) // no field
		}
		if !slices.Contains(model.AudibleShops, library.Shop()) {
			return fault(faultAudible, fmt.Errorf("libraries: %s: audible: one of %s, got %q", library.Name, strings.Join(model.AudibleShops, ", "), library.Audible), bookPath(i, "audible"))
		}
		if other := sharingInbox(library, s.Libraries[:i]); other != "" {
			return fault(faultInbox, fmt.Errorf("libraries: %s and %s: their folders need different names, as both would take their books from %s of the inbox", other, library.Name, library.Inbox()),
				bookPath(names[other], "library"), bookPath(i, "library"))
		}
		for root, path := range s.FoldersOf(library) {
			if root != model.RootInbox {
				folders[fmt.Sprintf("libraries: %s: %s", library.Name, root)] = path
			}
		}
	}
	return s.checkFolders(folders)
}

// sharingInbox is the name of one of others whose folder of the inbox is that of
// library too, or "". Without case and Unicode form: a file system may treat
// both as one folder.
func sharingInbox(library Library, others []Library) string {
	i := slices.IndexFunc(others, func(other Library) bool { return model.SameAnyCase(other.Inbox(), library.Inbox()) })
	if i < 0 {
		return ""
	}
	return others[i].Name
}

// checkSources takes known sources of lyrics, each once.
func checkSources(sources []model.LyricSource) error {
	for i, source := range sources {
		if !slices.Contains(model.LyricSources, source) || slices.Contains(sources[:i], source) {
			return fault(faultSources, fmt.Errorf("lyrics_sources: each once of %v, got %q", model.LyricSources, source), "lyrics_sources")
		}
	}
	return nil
}

// checkAgain takes the waits between the searches of prepare.
func checkAgain(waits []time.Duration) error {
	if len(waits) == 0 {
		return fault(faultAgain, errors.New("search_again: need at least one wait, e.g. [24h, 72h, 168h]"), "search_again")
	}
	for _, wait := range waits {
		if wait < shortestAgain {
			return fault(faultAgain, fmt.Errorf("search_again: each at least %v, got %v", shortestAgain, wait), "search_again")
		}
	}
	return nil
}

// checkFolders refuses folders that lie in one another, as a trash inside
// the library would be scanned as music.
func (s Settings) checkFolders(folders map[string]string) error {
	for name, path := range folders {
		if !filepath.IsAbs(path) {
			return fault(faultAbsolute, fmt.Errorf("%s: need an absolute path, got %q", name, path), s.fieldsOf(name)...)
		}
	}
	for a, outer := range folders {
		for b, inner := range folders {
			if a != b && strings.HasPrefix(inner+"/", outer+"/") {
				return fault(faultNested, fmt.Errorf("%s lies in %s", b, a), s.fieldsOf(b, a)...)
			}
		}
	}
	return nil
}

// checkAddress takes an empty address or one of http or https.
func checkAddress(address string) error {
	if address == "" {
		return nil
	}
	if strings.Contains(address, "@") {
		return errLogin
	}
	found, err := url.Parse(address)
	if err != nil || (found.Scheme != "http" && found.Scheme != "https") || found.Host == "" || strings.ContainsAny(address, "?#") {
		return errAddress
	}
	return nil
}
