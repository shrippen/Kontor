package model

import "time"

// DownloadState is where a download of a plugin stands.
type DownloadState string

const (
	DownloadWaiting DownloadState = "waiting"
	DownloadPaused  DownloadState = "paused"
	DownloadRunning DownloadState = "running"
	DownloadHeld    DownloadState = "held" // loaded, but it failed the check
	DownloadDone    DownloadState = "done"
	DownloadFailed  DownloadState = "failed"
)

// Download is one album a plugin is to fetch.
type Download struct {
	ID      int64
	Plugin  string // "": one after the other
	Ref     string // what the plugin takes; "": search first
	Artist  string
	Title   string
	Barcode string
	Tracks  int     // 0: unknown
	URL     string  // address the user gave
	Quality Quality // wished for; "": what the hit has
	State   DownloadState
	Note    DownloadNote
	Done    int
	Total   int
	Release Quality // what the hit claims; "": unknown
	Folder  string  // in the inbox, once handed over
	Created time.Time
	Ended   time.Time
}

// DownloadNote is what a download remembers beside its columns.
type DownloadNote struct {
	Anyway  bool   `yaml:"anyway,omitempty"` // fetch although the library has it
	Source  string `yaml:"source,omitempty"` // address of what was loaded (W-02)
	Held    string `yaml:"held,omitempty"`   // the plugin whose files are held
	Reasons []Flaw `yaml:"reasons,omitempty"`
}

// FlawKind says why a source or its download did not do.
type FlawKind string

const (
	FlawCount      FlawKind = "count"      // Number tracks, not Expected
	FlawNone       FlawKind = "none"       // no audio file
	FlawEmpty      FlawKind = "empty"      // File has no length
	FlawDamaged    FlawKind = "damaged"    // File, Damage
	FlawUnreadable FlawKind = "unreadable" // File
	FlawTwice      FlawKind = "twice"      // track Number again in File
	FlawOdd        FlawKind = "odd"        // File is no plain file
	FlawNoHit      FlawKind = "nohit"      // the search found nothing that fits
	FlawPlugin     FlawKind = "plugin"     // Text of the plugin's failure
	FlawUnusable   FlawKind = "unusable"   // no plugin can take it
	FlawKey        FlawKind = "key"        // the stored sign-in cannot be read
	FlawHave       FlawKind = "have"       // the library has it in File
	FlawHandover   FlawKind = "handover"   // Text why it did not reach the inbox
)

// Flaw is one reason, with what a page needs to say it in any language.
type Flaw struct {
	Kind     FlawKind `yaml:"kind"`
	Plugin   string   `yaml:"plugin,omitempty"`
	File     string   `yaml:"file,omitempty"`
	Number   int      `yaml:"number,omitempty"`
	Expected int      `yaml:"expected,omitempty"`
	Damage   Damage   `yaml:"damage,omitempty"`
	Text     string   `yaml:"text,omitempty"`
}

// PluginRow is what the database keeps of a plugin.
type PluginRow struct {
	Name    string
	Place   int // order of the sources, from 0
	Enabled bool
	Access  []byte // sealed session and settings
}
