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
	"kontor/internal/services/menu"
	"kontor/internal/web"
)

// version is set by the build.
var version = "dev"

const (
	configEnv     = "KONTOR_CONFIG"
	secretEnv     = "KONTOR_SECRET_KEY"
	pluginDir     = "plugins" // in the config folder
	stagingDir    = "staging" // in the config folder
	workDir       = "work"    // in the config folder; see model.RootWork
	defaultConfig = "/config"

	headerTimeout = 10 * time.Second
	// idleTimeout closes an unused connection. Longer than Caddy (2 min) and
	// Traefik (90 s) keep one, so the proxy closes first: a request it sends
	// on a connection just closed here would end in a 502.
	idleTimeout   = 3 * time.Minute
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
	if err := a.changes.Repair(); err != nil {
		slog.Error("repair unfinished changes", "err", err)
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if ctx.Err() == nil {
		a.repairOthers()
	}

	tell := a.tellNavidrome(ctx)
	for _, work := range []func(context.Context){
		a.fetch.Serve, a.noteCut, a.backup, a.rescan, a.checkSound, a.checkRevised,
		a.watchInbox, a.books.Watch, a.work, a.workBooks, a.artists.Run,
	} {
		a.start(ctx, work)
	}

	pulse := repos.NewPulse(a.db)
	defer pulse.Close()
	a.library.UseJobs(a.examples, pulse.Beat)
	counts := menu.New(pulse, menu.Sources{
		Inbox:  []menu.Counter{a.inbox.Waiting, a.books.Waiting},
		News:   []menu.Counter{a.artists.Fresh},
		Upkeep: []menu.Counter{a.library.Found},
		Books:  a.books.Found,
		Unsure: func() string { return a.inbox.Unsure() + a.books.Unsure() },
	})
	server := newServer(a.set.Listen, web.Handler(a.library, a.books, a.inbox, a.history, a.artists, a.fetch, a.entries, a.auth, counts, a.set.Proxies()))
	failed := make(chan error, 1)
	go func() { failed <- server.Serve(listener) }()
	slog.Info("kontor runs", "version", version, "listen", a.set.Listen, "read_only", a.set.ReadOnly)

	select {
	case err = <-failed:
	case <-ctx.Done():
	}
	cancel()
	return cmp.Or(err, a.stop(server, tell))
}

// newServer is the web server of the program.
func newServer(address string, pages http.Handler) *http.Server {
	return &http.Server{Addr: address, Handler: pages, ReadHeaderTimeout: headerTimeout, IdleTimeout: idleTimeout}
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
// look also drops the answers of other services that expired (A-14).
func (a *app) backup(ctx context.Context) {
	tick := time.NewTicker(backupLook)
	defer tick.Stop()
	for ctx.Err() == nil {
		if err := db.Backup(a.db, a.backups, time.Now()); err != nil {
			slog.Error("backup kontor.db", "dir", a.backups, "err", err)
		}
		if err := a.inbox.Forget(); err != nil {
			slog.Error("delete expired answers", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
