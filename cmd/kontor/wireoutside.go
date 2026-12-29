package main

// The wiring of outside services, with the keys of the environment.

import (
	"database/sql"
	"log/slog"
	"os"

	"kontor/internal/drivers/acoustid"
	"kontor/internal/drivers/deezer"
	"kontor/internal/drivers/lastfm"
	"kontor/internal/drivers/listenbrainz"
	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/drivers/navidrome"
	"kontor/internal/drivers/notify"
	"kontor/internal/drivers/oidc"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/auth"
	"kontor/internal/services/discover"
	"kontor/internal/services/inbox"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/services/prepare"
	"kontor/internal/services/watch"
	"kontor/internal/settings"

	"golang.org/x/time/rate"
)

// newAuth wires the sign-in; it asks the provider nothing yet.
func newAuth(d *sql.DB, set settings.OIDC) *auth.Service {
	out := auth.New(repos.NewAuth(d))
	if !set.On() {
		return out
	}
	if len(set.Allowed) == 0 {
		slog.Warn("oidc.allowed is empty: nobody may sign in at the provider")
	}
	out.UseProvider(oidc.New(oidc.Config{Issuer: set.Issuer, ClientID: set.ClientID, Secret: os.Getenv(oidcSecretEnv), Return: set.Return()}), set.Allowed)
	return out
}

// newAcoustID is the one client of AcoustID, so all share its limit; nil
// without both keys.
func newAcoustID() *acoustid.Client {
	key, user := os.Getenv(acoustidKeyEnv), os.Getenv(acoustidUserEnv)
	if key == "" || user == "" {
		return nil // see noteKeys
	}
	return acoustid.New(nil, key, user)
}

// noteKeys tells what imports go without for lack of a key. Only the server
// says it: ahead of the answer of a command it is noise.
func (a *app) noteKeys() {
	if a.set.Genres && os.Getenv(lastfmKeyEnv) == "" {
		slog.Info("importing without genres: " + lastfmKeyEnv + " is not set")
	}
	keys := os.Getenv(acoustidKeyEnv) != "" && os.Getenv(acoustidUserEnv) != ""
	if a.set.Fingerprint && !keys {
		slog.Info("searching without fingerprints: " + acoustidKeyEnv + " and " + acoustidUserEnv + " are not both set")
	}
	if a.set.CheckSound && !keys {
		slog.Info("not checking tags against the sound: " + acoustidKeyEnv + " and " + acoustidUserEnv + " are not both set")
	}
}

// wireDiscover wires what suggests music the library lacks, with a queue of
// its own, as asking takes long. Switched off, it has nobody to ask.
func (a *app) wireDiscover(d *sql.DB, mb *musicbrainz.Client, deezerPace *rate.Limiter, fm *lastfm.Client) {
	a.searches = jobs.New()
	parts := discover.Parts{Store: repos.NewDiscover(d), Watched: repos.NewWatched(d), Albums: repos.NewAlbums(d), Catalogue: mb, Queue: a.searches}
	if a.set.Discover {
		related := deezer.New(nil, version)
		related.Pace(deezerPace) // the covers ask Deezer too
		parts.Sources = []discover.Named{
			{Name: model.ServiceListenBrainz, Source: listenbrainz.New(nil, version)},
			{Name: model.ServiceDeezer, Source: related},
		}
		if fm != nil {
			parts.Sources = append(parts.Sources, discover.Named{Name: model.ServiceLastfm, Source: fm})
		}
		if client := newNavidrome(a.set); client != nil {
			parts.Player = client
		}
	}
	a.finds = discover.New(parts)
}

// newLastfm is the one client of Last.fm, so all share its limit; nil without
// a key.
func newLastfm() *lastfm.Client {
	key := os.Getenv(lastfmKeyEnv)
	if key == "" {
		return nil // see noteKeys
	}
	client := lastfm.New(nil, key)
	client.OnPro(heardPro)
	return client
}

// useGenres has the planner ask Last.fm for genres, as far as the settings ask
// for them and there is a key.
func useGenres(prep *prepare.Planner, set settings.Settings, fm *lastfm.Client) {
	if !set.Genres || fm == nil {
		return
	}
	prep.UseGenres(fm)
}

// newWatch watches artists and sends the messages, also about what the inbox
// found. Its run (artists.Run) asks every artist once a day, also while
// read-only: it changes no music.
func newWatch(d *sql.DB, mb *musicbrainz.Client, in *inbox.Service, getter watch.Getter) *watch.Service {
	var sender watch.Sender
	if address := os.Getenv(notifyEnv); address != "" {
		client, err := notify.New(address, nil)
		if err != nil {
			slog.Warn("no messages are sent", "variable", notifyEnv, "err", err)
		} else {
			sender = client
		}
	}
	artists := watch.New(repos.NewWatched(d), repos.NewAlbums(d), mb, sender, getter)
	if sender != nil {
		in.OnHit(artists.Report)
	}
	return artists
}

// newRefresh tells Navidrome about changes (A-07), or is nil: no address,
// no login, or read-only, where nothing changes.
func newRefresh(set settings.Settings) *library.Refresh {
	client := newNavidrome(set)
	if set.ReadOnly || client == nil {
		return nil
	}
	return library.NewRefresh(client)
}

// newNavidrome is nil without an address or a login.
func newNavidrome(set settings.Settings) *navidrome.Client {
	user, password := os.Getenv(navidromeUserEnv), os.Getenv(navidromePasswordEnv)
	if set.Navidrome == "" || user == "" || password == "" {
		return nil
	}
	return navidrome.New(set.Navidrome, user, password, set.NavidromeLibrary)
}
