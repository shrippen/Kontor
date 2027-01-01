package supply

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"kontor/internal/crypto"
	"kontor/internal/drivers/forge"
)

// sumEnd is what the name of a package's checksum adds.
const sumEnd = ".sha256"

// packageFile is how a package is named: "one_1.2.0_linux_amd64.tar.gz".
var packageFile = regexp.MustCompile(`^([a-z0-9][a-z0-9-]{0,39})_([0-9A-Za-z][0-9A-Za-z.+-]{0,39})_linux_([0-9a-z]+)\.tar\.gz$`)

// offer is the newest package of a plugin.
type offer struct {
	name, version string
	file, sum     forge.File
}

// offersOf finds them: the newest release that has one for this machine, with
// its checksum beside it. releases are ordered, the newest first.
func offersOf(releases []forge.Release, arch string) (out []offer) {
	for _, release := range releases {
		for _, file := range release.Files {
			parts := packageFile.FindStringSubmatch(file.Name)
			if parts == nil || parts[3] != arch || slices.ContainsFunc(out, func(o offer) bool { return o.name == parts[1] }) {
				continue
			}
			sum := slices.IndexFunc(release.Files, func(f forge.File) bool { return f.Name == file.Name+sumEnd })
			if sum < 0 {
				slog.Warn("a package has no checksum", "file", file.Name)
				continue
			}
			out = append(out, offer{name: parts[1], version: parts[2], file: file, sum: release.Files[sum]})
		}
	}
	slices.SortFunc(out, func(a, b offer) int { return strings.Compare(a.name, b.name) })
	return out
}

// newer compares versions part by part: "1.10.0" is newer than "1.9".
func newer(a, b string) bool {
	split := func(version string) []string {
		return strings.FieldsFunc(strings.TrimPrefix(version, "v"), func(r rune) bool { return r == '.' || r == '-' || r == '+' })
	}
	left, right := split(a), split(b)
	for i := range max(len(left), len(right)) {
		one, two := "0", "0"
		if i < len(left) {
			one = left[i]
		}
		if i < len(right) {
			two = right[i]
		}
		if one == two {
			continue
		}
		x, errX := strconv.Atoi(one)
		y, errY := strconv.Atoi(two)
		if errX != nil || errY != nil {
			return one > two
		}
		if x != y {
			return x > y
		}
	}
	return false
}

// Look asks the repository for new versions and waits for the answer. Without
// a source it does nothing. What a source says that is no longer named does not
// count.
func (s *Service) Look(ctx context.Context) error {
	s.mu.Lock()
	turn := s.turn
	s.mu.Unlock()
	client, err := s.client()
	if errors.Is(err, ErrNoSource) {
		return nil
	}
	var releases []forge.Release
	if err == nil {
		releases, err = client.Releases(ctx)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.turn != turn {
		return nil
	}
	s.looked, s.failed = s.now(), ""
	if err != nil {
		s.failed = err.Error()
		return err
	}
	s.offers = offersOf(releases, s.arch)
	return nil
}

// AskNow is Look beside the caller, for the page.
func (s *Service) AskNow() error {
	if _, err := s.client(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.looking {
		return nil
	}
	s.looking = true
	turn := s.turn
	s.beside.Start(func(ctx context.Context) {
		if err := s.Look(ctx); err != nil {
			slog.Warn("look for new plugins", "err", err)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.turn == turn {
			s.looking = false
		}
	})
	return nil
}

// Offer is a plugin the repository has.
type Offer struct {
	Name, Version string
	There         string // the version in place, "" if none
	Newer         bool   // than that, or there is none
}

// View is what the page shows. It holds no secret.
type View struct {
	CanKeep  bool // KONTOR_SECRET_KEY is good for it
	Lost     bool // stored, but sealed with another key
	Named    bool
	Source   Source // without its secrets
	HasToken bool
	HasLogin bool // a client secret is stored
	SignedIn bool
	Plain    bool // the access goes over the network unencrypted
	Looked   time.Time
	Looking  bool
	Failed   string
	Offers   []Offer
	Before   map[string]bool // plugins with a version to go back to
	Job      Job
}

// View reads memory and the stored source; the server is not asked.
func (s *Service) View() (View, error) {
	source, err := s.source()
	out := View{CanKeep: !s.vault.State().Locks(), Named: err == nil, Before: map[string]bool{}}
	switch {
	case errors.Is(err, crypto.ErrOpen) || errors.Is(err, ErrNoKey):
		out.Lost = true
	case err != nil && !errors.Is(err, ErrNoSource):
		return out, err
	}
	out.HasToken, out.HasLogin, out.SignedIn = source.Token != "", source.Secret != "", source.Grant.Access != ""
	if repo, err := forge.ParseRepo(source.Kind, source.Address); err == nil {
		out.Plain = repo.Plain() && source.How != Open
	}
	source.Token, source.Secret, source.Grant = "", "", forge.Grant{}
	out.Source = source

	there := s.plugins.Versions()
	for name := range there {
		out.Before[name] = s.shelf.HasBefore(name)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out.Looked, out.Looking, out.Failed, out.Job = s.looked, s.looking, s.failed, s.job
	for _, o := range s.offers {
		version, has := there[o.name]
		out.Offers = append(out.Offers, Offer{Name: o.name, Version: o.version, There: version, Newer: !has || newer(o.version, version)})
	}
	return out, nil
}

// News counts the plugins in place that have a newer version.
func (s *Service) News() int {
	there := s.plugins.Versions()
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for _, o := range s.offers {
		if version, has := there[o.name]; has && newer(o.version, version) {
			count++
		}
	}
	return count
}
