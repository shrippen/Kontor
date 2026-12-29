package main

// What the diagnosis report needs from the program and the computer.

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"os/exec"

	"kontor/internal/drivers/acoustid"
	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/drivers/fpcalc"
	"kontor/internal/drivers/keyfinder"
	"kontor/internal/drivers/lastfm"
	"kontor/internal/drivers/rsync"
	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/files/audio"
	"kontor/internal/files/unzip"
	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/services/health"
	"kontor/internal/services/history"
	"kontor/internal/services/jobs"
)

// envNames are all environment variables; the report says which are set.
var envNames = []string{configEnv, secretEnv, lastfmKeyEnv, acoustidKeyEnv, acoustidUserEnv, discogsEnv,
	notifyEnv, navidromeUserEnv, navidromePasswordEnv, oidcSecretEnv}

// containerMarks are files Docker and Podman put into each container.
var containerMarks = []string{"/.dockerenv", "/run/.containerenv"}

// wireReports wires what tells whether all is well, and hands the diagnosis
// report what it cannot know itself.
func (a *app) wireReports(d *sql.DB, dir string, past *history.Service, fm *lastfm.Client, ac *acoustid.Client) {
	a.noteOutside(fm, ac) // before health reads them
	a.health = a.wireHealth(d, dir, past)
	env := map[string]bool{}
	for _, name := range envNames {
		env[name] = os.Getenv(name) != ""
	}
	a.health.UseDiagnosis(health.Diagnosis{
		Version: version, Settings: a.set, Env: env, Jobs: a.jobStates, Known: knownErrors(),
		Machine: func() (health.Machine, bool) {
			if found := a.machine.Load(); found != nil {
				return *found, true
			}
			return health.Machine{}, false
		},
	})
}

// askMachine looks once, beside the server: no page waits for a program or the disk.
func (a *app) askMachine(ctx context.Context) {
	found := health.Machine{}
	for _, mark := range containerMarks {
		_, err := os.Stat(mark)
		found.Container = found.Container || err == nil
	}
	ask := func(name string, version func(context.Context) (string, error)) {
		says, err := version(ctx)
		found.Programs = append(found.Programs, health.Program{Name: name, State: stateOf(err), Says: says})
	}
	ask(ffmpeg.Program, ffmpeg.Version)
	ask(fpcalc.Program, fpcalc.Version)
	ask(rsync.Program, rsync.Version)
	key := health.Program{Name: keyfinder.Program, State: health.ProgramMissing}
	if keyfinder.Found() {
		key.State = health.ProgramPresent
	}
	found.Programs = append(found.Programs, key)
	a.machine.Store(&found)
}

// stateOf reads how asking a program for its version ended.
func stateOf(err error) health.ProgramState {
	switch {
	// ErrWaitDelay: it ended well, a child of it still holds the output.
	case err == nil, errors.Is(err, exec.ErrWaitDelay):
		return health.ProgramPresent
	case errors.Is(err, exec.ErrNotFound):
		return health.ProgramMissing
	}
	return health.ProgramSilent
}

// jobStates are the jobs of all queues: those that wait, run or failed.
func (a *app) jobStates() (out []health.Job) {
	for _, queue := range a.queues() {
		out = append(out, statesOf(queue)...)
	}
	return out
}

func statesOf(queue *jobs.Queue) (out []health.Job) {
	for _, one := range queue.List() {
		state := health.JobWaiting
		if one.Running {
			state = health.JobRunning
		}
		out = append(out, health.Job{Kind: string(one.Kind), State: state})
	}
	for _, one := range queue.Failures() {
		out = append(out, health.Job{Kind: string(one.Kind), State: health.JobFailed, Err: one.Err})
	}
	return out
}

// knownErrors are those of Kontor whose words the report may tell.
func knownErrors() []error {
	return []error{
		errors.New(model.NoteRestored),
		apply.ErrReadOnly, apply.ErrExists, apply.ErrLink, apply.ErrVerify, apply.ErrPeople, apply.ErrOdd, apply.ErrFolder, apply.ErrBusy,
		change.ErrChanged, change.ErrTaken, change.ErrOccupied, change.ErrState, change.ErrImported, change.ErrLibrary, change.ErrInbox,
		change.ErrUnfinished, change.ErrOutdated, change.ErrSuperseded, change.ErrNoOriginal, change.ErrBlocked, change.ErrCopy, change.ErrNewLibrary,
		change.ErrNoLibrary, change.ErrOneFolder, change.ErrReassigned, change.ErrUsed, change.ErrKept,
		audio.ErrFormat, files.ErrOutside, files.ErrOdd, unzip.ErrDamaged, unzip.ErrLocked, unzip.ErrTooBig,
		ffmpeg.ErrMissing, ffmpeg.ErrStopped, fpcalc.ErrMissing, fpcalc.ErrStopped, keyfinder.ErrMissing, keyfinder.ErrStopped,
		jobs.ErrFull, jobs.ErrGivenUp,
	}
}
