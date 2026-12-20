// Command kontor is the program: it wires the parts and starts the server.
package main

import (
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

	"kontor/internal/web"
)

// version is set by the build.
var version = "dev"

const (
	configEnv     = "KONTOR_CONFIG"
	defaultConfig = "/config"

	headerTimeout = 10 * time.Second
	stopTimeout   = 20 * time.Second
	healthTimeout = 4 * time.Second
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "kontor:", err)
		os.Exit(1)
	}
}

// serve repairs what a crash left behind, then answers until told to stop.
func (a *app) serve(ctx context.Context) error {
	if err := a.changes.Repair(); err != nil {
		slog.Error("repair unfinished changes", "err", err)
	}

	server := &http.Server{Addr: a.set.Listen, Handler: web.Handler(), ReadHeaderTimeout: headerTimeout}
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	slog.Info("kontor runs", "version", version, "listen", a.set.Listen, "read_only", a.set.ReadOnly)

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}

	ctx, cancel := context.WithTimeout(context.Background(), stopTimeout)
	defer cancel()
	return server.Shutdown(ctx)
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
