package health

// The diagnosis report is what a user hands on with a bug report. Nothing is
// taken out by patterns: only what is named here goes in. No name, path,
// address, key or free text is among it; errors are told by their kind.
//
//	Diagnosis (cmd/kontor) ─┐
//	kontor.db ──────────────┼─► Diagnose ─► YAML ─► page, download
//	Report ─────────────────┘

import (
	"fmt"
	"math"
	"path"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"kontor/internal/model"
	"kontor/internal/settings"
)

// recent is how far back failed changes and jobs are counted.
const recent = 30 * 24 * time.Hour

const diagnosisHead = "# Kontor diagnosis report. No names, paths, addresses, keys or error texts.\n" +
	"# Read it before you pass it on. Kontor sends it nowhere.\n"

// Diagnosis is what the report needs and other blocks know.
type Diagnosis struct {
	Version  string // of Kontor
	Settings settings.Settings
	Env      map[string]bool   // by the name of each variable: is it set
	Keys     map[string]string // by the same names: where a key of another service comes from
	// Machine is what was found on this computer; false: not looked yet.
	Machine func() (Machine, bool)
	Jobs    func() []Job // those that wait, run or failed
	Known   []error      // errors of Kontor whose words may be told
}

// Machine is what Kontor found on the computer it runs on.
type Machine struct {
	Container bool
	Programs  []Program
}

// ProgramState is whether a program answered.
type ProgramState string

const (
	ProgramPresent ProgramState = "present"
	ProgramMissing ProgramState = "missing"
	ProgramSilent  ProgramState = "no answer" // there, but it told nothing
)

// Program is a program Kontor calls.
type Program struct {
	Name  string
	State ProgramState
	Says  string // its own words on its version; only the number is told
}

// JobState is where a job stands.
type JobState string

const (
	JobWaiting JobState = "waiting"
	JobRunning JobState = "running"
	JobFailed  JobState = "failed"
)

// Job is one job of a queue.
type Job struct {
	Kind  string // a name of the program, never of the user
	State JobState
	Err   error // of JobFailed
}

// UseDiagnosis has Diagnose work. Call it before the server runs.
func (s *Service) UseDiagnosis(d Diagnosis) { s.diag = d }

type diagnosis struct {
	Made        string            `yaml:"made"`
	Program     diagProgram       `yaml:"kontor"`
	Database    diagDatabase      `yaml:"database"`
	Programs    any               `yaml:"programs"`
	Settings    map[string]any    `yaml:"settings"`
	Environment map[string]bool   `yaml:"environment_set"`
	Keys        map[string]string `yaml:"keys_from"`
	Counts      diagCounts        `yaml:"counts"`
	Health      diagHealth        `yaml:"health"`
	Trouble     diagTrouble       `yaml:"trouble"`
}

type diagProgram struct {
	Version   string `yaml:"version"`
	Go        string `yaml:"go"`
	Platform  string `yaml:"platform"`
	Container any    `yaml:"container"`
}

type diagDatabase struct {
	Migrations int   `yaml:"migrations"`
	SizeMB     int64 `yaml:"size_mb"`
}

// Diagnose writes the report. It reads the database alone.
func (s *Service) Diagnose() ([]byte, error) {
	out := diagnosis{
		Made: hour(s.now()),
		Program: diagProgram{Version: s.diag.Version, Go: runtime.Version(),
			Platform: runtime.GOOS + "/" + runtime.GOARCH, Container: "unknown"},
		Programs:    "not looked yet",
		Settings:    told(reflect.ValueOf(s.diag.Settings), ""),
		Environment: s.diag.Env,
		Keys:        s.diag.Keys,
	}
	if s.diag.Machine != nil {
		if found, ok := s.diag.Machine(); ok {
			out.Program.Container, out.Programs = found.Container, toldPrograms(found.Programs)
		}
	}

	for _, fill := range []func(*diagnosis) error{s.diagData, s.diagCounts, s.diagHealth, s.diagTrouble} {
		if err := fill(&out); err != nil {
			return nil, err
		}
	}
	text, err := yaml.Marshal(out)
	return append([]byte(diagnosisHead), text...), err
}

// versionNumber finds "6.1.1" right after "version" in the first line, as in
// "ffmpeg version n6.1.1-3 Copyright ...". A build from git has none there:
// "version N-117842-g1a2b3c"; numbers further on are those of a compiler.
var versionNumber = regexp.MustCompile(`^[^\n]*?\bversion +[nv]?(\d+(?:\.\d+)+)`)

// The names the report may tell; cmd/kontor has a test for a forgotten one.
var (
	programNames  = []string{"ffmpeg", "fpcalc", "rsync", "keyfinder-cli"}
	programStates = []ProgramState{ProgramPresent, ProgramMissing, ProgramSilent}
)

func toldPrograms(programs []Program) map[string]string {
	out := map[string]string{}
	for _, p := range programs {
		told := oneOf(p.State, programStates)
		if number := versionNumber.FindStringSubmatch(p.Says); p.State == ProgramPresent && number != nil {
			told = number[1]
		}
		out[oneOf(p.Name, programNames)] = told
	}
	return out
}

func (s *Service) diagData(out *diagnosis) error {
	version, err := s.parts.Store.Schema()
	if err != nil {
		return err
	}
	size, err := s.parts.Store.Size()
	const mb = 1000 * 1000
	out.Database = diagDatabase{Migrations: version, SizeMB: (size + mb - 1) / mb}
	return err
}

// hour is a time to the hour, "" for never: the minute says when the user was
// at it.
func hour(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return at.UTC().Truncate(time.Hour).Format(time.RFC3339)
}

// rounded keeps the two leading digits of a number of bytes, as GB.
func rounded(bytes int64) int64 {
	const gb, kept = 1000 * 1000 * 1000, 100
	n := bytes / gb
	scale := int64(1)
	for n/scale >= kept {
		scale *= 10
	}
	return int64(math.Round(float64(n)/float64(scale))) * scale
}

// libraryName tells a library by its place in kontor.yaml, never by its name.
func (s *Service) libraryName(name string) string {
	if name == model.MusicLibrary {
		return "music"
	}
	if i := slices.Index(s.parts.Libraries, name); i >= 0 {
		return fmt.Sprintf("audiobooks %d", i+1)
	}
	return "other"
}

// lanes of the inbox; its folders are told only by the one they lie in.
var lanes = []string{model.LaneAuto, model.LanePreview, "prepare", "bootleg"}

func laneOf(folder string) string {
	lane, _, _ := strings.Cut(path.Clean(folder), "/")
	return oneOf(lane, lanes)
}
