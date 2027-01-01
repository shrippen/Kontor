package supply

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"

	"kontor/internal/drivers/forge"
	"kontor/internal/drivers/plugin"
)

const (
	maxPackage = 500 << 20
	maxSum     = 1 << 10
	// installTime ends a job, with the wait for plugins at work.
	installTime = 2 * time.Hour
)

var (
	// ErrSum means the package is not the one the checksum is of.
	ErrSum = errors.New("the package does not fit its checksum")
	// ErrOther means the plugin names itself otherwise than its package does.
	ErrOther = errors.New("the plugin in the package is another than its name says")
)

// State is how far a job is.
type State string

const (
	Idle    State = ""
	Loading State = "loading"
	Testing State = "testing"
	Waiting State = "waiting" // until no plugin works, then the swap
	Done    State = "done"
	Failed  State = "failed"
)

// Job is the last plugin that was put in place, or is being.
type Job struct {
	Name, Version string
	State         State
	Why           string
	Stuck         bool // the place is empty until Kontor starts again
}

// Busy says whether it is at work.
func (j Job) Busy() bool { return j.State == Loading || j.State == Testing || j.State == Waiting }

// begin claims the one place for a job; s.mu is held.
func (s *Service) begin(job Job, work func(context.Context) error) error {
	if s.shelfErr != nil {
		return s.shelfErr
	}
	if s.job.Busy() {
		return ErrBusy
	}
	s.job = job
	s.beside.Start(func(ctx context.Context) {
		ctx, stop := context.WithTimeout(ctx, installTime)
		defer stop()
		err := work(ctx)
		if err != nil {
			slog.Error("put a plugin in place", "plugin", job.Name, "version", job.Version, "err", err)
		} else {
			slog.Info("a plugin was put in place", "plugin", job.Name, "version", job.Version)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.job.State = Done
		if err != nil {
			s.job.State, s.job.Why = Failed, err.Error()
			s.job.Stuck = errors.Is(err, plugin.ErrStuck)
		}
	})
	return nil
}

func (s *Service) step(state State) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.job.State = state
}

// Install puts the newest version of a plugin in place, beside the caller.
func (s *Service) Install(name string) error {
	client, err := s.client()
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	at := slices.IndexFunc(s.offers, func(o offer) bool { return o.name == name })
	if at < 0 {
		return ErrNoOffer
	}
	found := s.offers[at]
	return s.begin(Job{Name: found.name, Version: found.version, State: Loading}, func(ctx context.Context) error {
		return s.install(ctx, client, found)
	})
}

func (s *Service) install(ctx context.Context, client *forge.Client, o offer) error {
	file, err := s.fetch(ctx, client, o)
	if err != nil {
		return err
	}
	defer file.Close()

	s.step(Testing)
	defer func() {
		if err := s.shelf.Discard(o.name); err != nil {
			slog.Warn("remove what was unpacked", "plugin", o.name, "err", err)
		}
	}()
	unpacked, err := s.shelf.Unpack(o.name, file)
	if err != nil {
		return err
	}
	about, err := unpacked.Describe(ctx)
	if err != nil {
		return err
	}
	if about.Name != o.name || about.Version != o.version {
		return ErrOther
	}

	s.step(Waiting)
	return s.swap(ctx, func() error { return s.shelf.Put(o.name) })
}

// swap changes folders while no plugin works, and has them read again.
func (s *Service) swap(ctx context.Context, work func() error) error {
	err := s.plugins.Still(ctx, work)
	s.plugins.Reload()
	if err := s.shelf.Sweep(); err != nil {
		slog.Warn("remove the version before the last", "err", err)
	}
	return err
}

// fetch loads the package into a file without a name, once it fits its
// checksum.
func (s *Service) fetch(ctx context.Context, client *forge.Client, o offer) (*os.File, error) {
	sum := &bytes.Buffer{}
	if err := client.Load(ctx, o.sum, sum, maxSum); err != nil {
		return nil, fmt.Errorf("the checksum: %w", err)
	}
	want, err := readSum(sum.String(), o.file.Name)
	if err != nil {
		return nil, err
	}

	file, err := os.CreateTemp("", "kontor-plugin-")
	if err != nil {
		return nil, err
	}
	err = os.Remove(file.Name())
	hash := sha256.New()
	if err == nil {
		err = client.Load(ctx, o.file, io.MultiWriter(file, hash), maxPackage)
	}
	if err == nil && hex.EncodeToString(hash.Sum(nil)) != want {
		err = ErrSum
	}
	if err == nil {
		_, err = file.Seek(0, io.SeekStart)
	}
	if err != nil {
		return nil, errors.Join(err, file.Close())
	}
	return file, nil
}

// readSum reads what sha256sum writes: the sum, then the name of the file.
func readSum(text, name string) (string, error) {
	parts := strings.Fields(text)
	const both = 2
	if len(parts) != both || strings.TrimPrefix(parts[1], "*") != name {
		return "", ErrSum
	}
	if sum, err := hex.DecodeString(parts[0]); err != nil || len(sum) != sha256.Size {
		return "", ErrSum
	}
	return strings.ToLower(parts[0]), nil
}

// Back puts the version before in place again, beside the caller.
func (s *Service) Back(name string) error {
	if !s.shelf.HasBefore(name) {
		return ErrNoOffer
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.begin(Job{Name: name, State: Waiting}, func(ctx context.Context) error {
		return s.swap(ctx, func() error { return s.shelf.Back(name) })
	})
}
