package settings

import "strconv"

// FaultKind is what is wrong with a setting; the pages have a sentence for each,
// "problem.set.<kind>".
type FaultKind string

const (
	faultSure             FaultKind = "sure"
	faultQuiet            FaultKind = "quiet"
	faultScan             FaultKind = "scan"
	faultTarget           FaultKind = "target"
	faultAnswers          FaultKind = "answers"
	faultAgain            FaultKind = "again"
	faultSources          FaultKind = "sources"
	faultReport           FaultKind = "report"
	faultHours            FaultKind = "hours"
	faultStatus           FaultKind = "status"
	faultFormat           FaultKind = "format"
	faultCountry          FaultKind = "country"
	faultDate             FaultKind = "date"
	faultLogin            FaultKind = "navidrome.login"
	faultNavidrome        FaultKind = "navidrome"
	faultNavidromeLibrary FaultKind = "navidrome.library"
	faultMirrorURL        FaultKind = "mb.url"
	faultPublicPace       FaultKind = "mb.public"
	faultPace             FaultKind = "mb.pace"
	faultPlace            FaultKind = "place"
	faultLatitude         FaultKind = "latitude"
	faultLongitude        FaultKind = "longitude"
	faultRadius           FaultKind = "radius"
	faultProxyAll         FaultKind = "proxy.all"
	faultProxy            FaultKind = "proxy"
	faultOIDC             FaultKind = "oidc"
	faultIssuer           FaultKind = "issuer"
	faultURL              FaultKind = "url"
	faultName             FaultKind = "lib.name"
	faultSlash            FaultKind = "lib.slash"
	faultTwice            FaultKind = "lib.twice"
	faultKind             FaultKind = "lib.kind"
	faultAudible          FaultKind = "lib.audible"
	faultInbox            FaultKind = "lib.inbox"
	faultAbsolute         FaultKind = "absolute"
	faultNested           FaultKind = "nested"
	faultInBackup         FaultKind = "in.backup"
	faultCopyFirst        FaultKind = "copy.first"
	faultCopyIn           FaultKind = "copy.in"
	faultSlow             FaultKind = "slow"
)

// Fault is an error about settings, read with errors.As. Its words are for the
// command line and the log; a page goes by Kind and Fields.
type Fault struct {
	Kind FaultKind
	// Fields are the settings it is about, by their paths as in Fields and
	// BookFields: "trash", "libraries.1.name".
	Fields []string
	err    error
}

func (f *Fault) Error() string { return f.err.Error() }

func (f *Fault) Unwrap() error { return f.err }

func fault(kind FaultKind, err error, fields ...string) error {
	return &Fault{Kind: kind, Fields: fields, err: err}
}

// bookPath is the path of a setting of the library with this number.
func bookPath(number int, name string) string {
	return LibrariesKey + "." + strconv.Itoa(number) + "." + name
}

// fieldsOf are the fields of folders, by what the messages call them; the config
// folder has none.
func (s Settings) fieldsOf(names ...string) (out []string) {
	fields := map[string]string{}
	for _, path := range []string{"inbox", "library", "trash", "artist_images", backupKey, "database_copy"} {
		fields[path] = path
	}
	for i, library := range s.Libraries {
		for _, name := range []string{"library", "trash"} {
			fields["libraries: "+library.Name+": "+name] = bookPath(i, name)
		}
	}

	for _, name := range names {
		if path, ok := fields[name]; ok {
			out = append(out, path)
		}
	}
	return out
}
