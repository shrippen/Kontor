// Package health tells whether the collection and Kontor itself are well.
//
//	Measure (hourly) ─► disks, trash, backup ─┐
//	Scanned, Heard, JobFailed ────────────────┼─► kontor.db ─► Report ─► page
//	functions of other services ──────────────┘                Warnings ─► menu
//
// Report, Warnings and Preview read the database alone: a page waits for no
// disk. See digest.go for the report that is sent.
package health

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
)

const (
	// low is the free space below which a disk is warned about.
	low = 50 * 1000 * 1000 * 1000
	// patience is how long a disk may take to answer.
	patience = 2 * time.Second
	// stale is the age from which the newest backup is warned about.
	stale = 48 * time.Hour
	// keptDays is how long the history goes back.
	keptDays = 365
)

// Names in health_days and health_notes.
const (
	freePrefix  = "free:"
	trashPrefix = "trash:"
	shutPrefix  = "shut:" // folders of a trash its last count could not read
	failedJobs  = "failed"
	backupNote  = "backup"
	copyNote    = "copy"
)

// PlaceKind is what a folder is to Kontor.
type PlaceKind string

const (
	KindLibrary PlaceKind = "library"
	KindInbox   PlaceKind = "inbox"
	KindTrash   PlaceKind = "trash"
	KindBackup  PlaceKind = "backup"
	KindConfig  PlaceKind = "config"
	KindCopy    PlaceKind = "copy" // second folder for copies of the database
)

// Place is a folder Kontor works in.
type Place struct {
	Kind    PlaceKind
	Library string // of audiobooks; "" for the music and what all share
	Path    string
	// Away says whether the folder is but the empty mount point of its disk; nil:
	// that cannot be told.
	Away func() bool
}

// name is that of the place in the database.
func (p Place) name() string {
	if p.Library == "" {
		return string(p.Kind)
	}
	return string(p.Kind) + "/" + p.Library
}

// Sources are what other blocks know.
type Sources struct {
	// Shut are the folders of a library nobody may look into; "" is the music.
	Shut    func(library string) (model.Shut, error)
	Damaged func() (map[string][]model.Damaged, error)
	// Trash counts the bytes in the trash of a library, and the folders there is
	// no right to read, which the bytes lack. A trash not made yet holds nothing.
	Trash   func(ctx context.Context, library string) (bytes int64, shut int, err error)
	NotOver func() (model.NotOver, error)
	Failed  func() (map[string]model.NotOver, error)
	// Backup is when the newest backup of the database was written; zero: never.
	Backup func() (time.Time, error)
	// Copy is Backup for the second folder; nil: there is none.
	Copy func() (time.Time, error)
	// Happened and Waiting are for the report that is sent.
	Happened func(from, to time.Time) (model.Happened, error)
	Waiting  []func() (model.Count, error) // the inboxes; they add up
	Plugins  func() int                    // plugins with a newer version

	// The rest is for Verdict and Holdups.

	// Block is what keeps the music from being imported by itself, and why.
	Block func() (Block, string, error)
	// LanesShut are the lanes of the inbox of the music nobody may look into.
	LanesShut func() model.Shut
	// Scan says whether the music is being read, and why that failed the last
	// time, or "".
	Scan func() (running bool, failed string)
	// Unmoved counts the folders of the inbox of the music whose import failed.
	Unmoved func() (int, error)
	// BookGaps, BookHalts and Failing are of a library of audiobooks.
	BookGaps  func(library string) (model.Gaps, error)
	BookHalts func(library string) ([]model.Halt, error)
	Failing   func(library string) (model.Failing, error)
}

// Parts are what the service is made of.
type Parts struct {
	Store     *repos.Health
	Places    []Place
	Libraries []string // of audiobooks
	Outside   []model.OutsideService
	Misset    []model.OutsideService // those of Outside without a usable address or a login
	From      Sources
	Every     model.ReportEvery // how often the report is sent
	// Send sends a message; nil: there is no address.
	Send func(ctx context.Context, title, text string) error
}

// Service measures and reports.
type Service struct {
	parts Parts
	diag  Diagnosis // see UseDiagnosis
	now   func() time.Time
	slept func(from, to time.Time) time.Duration // faked by tests
	room  func(dir string) (files.Room, error)
	wait  time.Duration

	mu       sync.Mutex
	busy     map[string]bool // folders with a probe or a walk that has not ended
	heard    map[model.OutsideService]heard
	sizing   sync.WaitGroup
	measured atomic.Pointer[time.Time] // last; nil: not since the start

	// Of the report; only Tell uses them.
	began   time.Time // first call
	ahead   time.Time // since when the mark lies ahead of the clock
	waiting time.Time // since when the report waits for a measuring
	tried   time.Time // of the last try to send
	unnoted time.Time // of a report that went and is yet to be noted
}

// New returns the service; nothing is measured yet.
func New(parts Parts) *Service {
	return &Service{parts: parts, now: time.Now, slept: sleptBetween, room: roomAt, wait: patience,
		busy: map[string]bool{}, heard: map[model.OutsideService]heard{}}
}

func roomAt(dir string) (files.Room, error) {
	const root = model.Root("health")
	return files.Folders{root: dir}.Room(root)
}

// JobFailed counts a failed job of today.
func (s *Service) JobFailed() {
	warn("count a failed job", s.parts.Store.CountDay(failedJobs, s.today()))
}

// Scanned keeps how a scan of a library ended; err may be nil.
func (s *Service) Scanned(scan model.HealthScan, err error) {
	scan.Ended = s.now()
	if err != nil {
		scan.Problem = err.Error()
	}
	warn("keep the end of a scan", s.parts.Store.SetScan(scan))
}

func (s *Service) today() string { return s.now().Format(model.DateFormat) }
