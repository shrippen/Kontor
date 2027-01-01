// Command kontor is the program: it wires the parts and starts the server.
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"kontor/internal/db"
	"kontor/internal/drivers/plugin"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/settings"
	"kontor/internal/web"
)

// version is set by the build.
var version = "dev"

const (
	healthTimeout = 4 * time.Second
	backupLook    = time.Hour
	cutLook       = time.Minute
	webAddress    = ":http" // for listen: "", as for http.Server
)

// seal keeps other programs of the same user, plugins among them, from
// reading the memory and the environment of Kontor with its keys. Programs it
// starts are not sealed.
func seal() error {
	return unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0)
}

func main() {
	// Before anything asks: see outside.go.
	http.DefaultTransport = overheard{http.DefaultTransport}

	// Started as the sandbox of a plugin it goes no further.
	plugin.Confine()
	if err := seal(); err != nil {
		slog.Warn("others of this user may read the keys of Kontor", "err", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Names of others reach both: none may steer the terminal.
	out, errs := &visible{out: os.Stdout}, &visible{out: os.Stderr}
	err := cmp.Or(run(ctx, os.Args[1:], out), out.flush())
	if errors.Is(err, errAgain) {
		err = startAgain()
	}
	if err != nil {
		fmt.Fprintln(errs, "kontor:", err)
		os.Exit(1)
	}
}

// serve repairs what a crash left behind, then answers until told to stop. It
// returns once what it started is over, or stopTimeout after that.
func (a *app) serve(ctx context.Context) error {
	// First the port: if it is taken, nothing is begun, no repair either. Until
	// the server runs, a connection gets no answer: not healthy.
	listener, err := net.Listen("tcp", cmp.Or(a.set.Listen, webAddress))
	if err != nil {
		return err
	}
	release, err := a.lockConfig()
	if err != nil {
		listener.Close()
		return err
	}
	defer release()
	a.noteKeys()
	a.inbox.OnPass(a.chores.of(model.ChoreInbox))
	a.books.OnPass(a.chores.of(model.ChoreBooks))
	a.artists.OnPass(a.chores.of(model.ChoreArtists))
	a.repairFirst(ctx, repairWait, a.changes.Repair)

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if ctx.Err() == nil {
		a.repairOthers()
	}
	pulse := repos.NewPulse(a.db)
	defer pulse.Close()
	server := newServer(a.set.Listen, a.pages(pulse))
	// Converted tracks end at once, and with them their ffmpeg.
	server.RegisterOnShutdown(a.library.Hush)
	a.restoreJobs()
	ears.Store(&ear{to: a.health, hosts: hostsOf(a)})
	defer ears.Store(nil)

	// Before the plugins are read.
	if err := a.supply.Repair(); err != nil {
		slog.Error("repair the folder of the plugins", "err", err)
	}
	tell := a.tellNavidrome(ctx)
	for _, work := range []func(context.Context){
		a.fetch.Serve, a.supply.Serve, a.lookForPlugins, a.noteCut, a.backup, a.measure, a.rescan, a.checkSound, a.findDoubles, a.findFakes, a.checkTags, a.checkRevised,
		a.watchInbox, a.books.Watch, a.artists.Run, a.suggest, a.findConcerts, a.renewVolumes, a.askMachine, a.report,
	} {
		a.start(ctx, work)
	}
	a.serveQueues(ctx)

	failed := make(chan error, 1)
	go func() { failed <- server.Serve(listener) }()
	if err := settings.Settle(a.config); err != nil {
		slog.Error("the saved settings stay on trial", "err", err)
	}
	slog.Info("kontor runs", "version", version, "listen", a.set.Listen, "read_only", a.set.ReadOnly)

	select {
	case err = <-failed:
	case <-ctx.Done():
	case <-a.again:
		err = a.untilQuiet(ctx)
	}
	cancel()
	return cmp.Or(err, a.stop(server, tell))
}

// repairWait is how long the start waits for the repair of the music: the
// pages should find it done, but a disk that hangs must not hold them up.
const repairWait = 10 * time.Second

// repairFirst repairs the music; what takes longer than wait goes on beside the
// server. It holds the lock of the writer, so nothing else writes meanwhile, and
// what the owner asked for waits for it (queueTable).
func (a *app) repairFirst(ctx context.Context, wait time.Duration, repair func() error) {
	a.repaired = make(chan struct{})
	a.running.Go(func() {
		defer close(a.repaired)
		defer a.chores.begin(model.ChoreRepair)()
		if err := repair(); err != nil {
			slog.Error("repair unfinished changes", "err", err)
		}
	})
	select {
	case <-a.repaired:
	case <-ctx.Done():
	case <-time.After(wait):
		slog.Warn("the repair of unfinished changes takes long; does a disk hang?")
	}
}

// repairOthers starts repairing the libraries besides the music, each beside
// the server: a folder that does not answer must not hold up the rest. Until
// it is done, an unfinished change holds its inbox folder.
func (a *app) repairOthers() {
	for name, service := range a.libraries {
		if name == model.MusicLibrary {
			continue
		}
		a.running.Go(func() {
			defer a.chores.begin(model.ChoreRepair)()
			if err := service.Repair(); err != nil {
				slog.Error("repair unfinished changes", "library", name, "err", err)
			}
		})
	}
}

// healthy asks the running server for its sign of life (Docker).
func healthy(ctx context.Context, listen string) error {
	_, port, err := net.SplitHostPort(listen)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost:"+port+web.HealthPath, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New(resp.Status)
	}
	return nil
}

// backup copies kontor.db once a day while the server runs (A-04). It looks
// each hour, so a server started at night still makes the day's copy. Each
// look also drops the answers of other services that expired (A-14) and has
// measure look at the disks.
func (a *app) backup(ctx context.Context) {
	tick := time.NewTicker(backupLook)
	defer tick.Stop()
	second := a.newMirror()
	for ctx.Err() == nil {
		done := a.chores.begin(model.ChoreBackup)
		// Before the copy, so that it holds no pictures whose time is over.
		if err := a.library.ExpirePictures(); err != nil {
			slog.Error("delete expired pictures", "err", err)
		}
		// Ticketmaster's rows expire, also when no search runs.
		if err := a.concerts.Expire(time.Now()); err != nil {
			slog.Error("delete expired concerts", "err", err)
		}
		if err := db.Backup(a.db, a.backups, time.Now()); err != nil {
			slog.Error("backup kontor.db", "dir", a.backups, "err", err)
		}
		// Also after an error: the copy may be there all the same.
		second.run()
		if err := a.prep.Forget(ctx); err != nil && ctx.Err() == nil {
			slog.Error("delete expired answers", "err", err)
		}
		a.tellBackup()
		done()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
