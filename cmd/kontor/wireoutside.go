package main

// The wiring of outside services, with the keys of the environment.

import (
	"database/sql"
	"log/slog"
	"slices"

	"kontor/internal/drivers/acoustid"
	"kontor/internal/drivers/deezer"
	"kontor/internal/drivers/lastfm"
	"kontor/internal/drivers/listenbrainz"
	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/drivers/navidrome"
	"kontor/internal/drivers/notify"
	"kontor/internal/drivers/oidc"
	"kontor/internal/drivers/ticketmaster"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/auth"
	"kontor/internal/services/concerts"
	"kontor/internal/services/discover"
	"kontor/internal/services/fetch"
	"kontor/internal/services/inbox"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/services/prepare"
	"kontor/internal/services/setup"
	"kontor/internal/services/volumes"
	"kontor/internal/services/watch"
	"kontor/internal/settings"
)

// outsideSearch looks outside for what the owner may want.
type outsideSearch struct {
	artists *watch.Service
	// follows takes the owner's requests about those watched.
	follows  *jobs.Queue
	finds    *discover.Service
	concerts *concerts.Service
	// concertAsks asks for concerts; it only reads, also while read-only.
	concertAsks *jobs.Queue
	volumes     *volumes.Service // of the series of audiobooks
	// volumeAsks asks Audible about series; it only reads, also while
	// read-only.
	volumeAsks *jobs.Queue
	// searches asks for suggestions; it only reads, also while read-only.
	searches *jobs.Queue
}

// outsideServices are the services of model that the wiring set up, with the
// addresses of the owner. The page on health and the transport (outside.go)
// read it, once all is wired.
type outsideServices struct {
	// at holds each service set up, with its address; "" for those whose hosts
	// are fixed.
	at     map[model.OutsideService]string
	misset []model.OutsideService // their address is none, or their login lacks
}

// use notes that name is set up; address is that of kontor.yaml or the
// environment, if it has one.
func (o *outsideServices) use(name model.OutsideService, address string) {
	if o.at == nil {
		o.at = map[model.OutsideService]string{}
	}
	o.at[name] = address
}

// useWrong notes a service that is set up with an address that is none, or
// without its login.
func (o *outsideServices) useWrong(name model.OutsideService) {
	o.use(name, "") // the address is not kept: it may hold a secret
	o.misset = append(o.misset, name)
}

// names are those set up, in the order the page on health shows them.
func (o *outsideServices) names() []model.OutsideService {
	order := []model.OutsideService{model.ServiceMusicBrainz, model.ServiceCoverArt, model.ServiceDeezer, model.ServiceLyrics,
		model.ServiceListenBrainz, model.ServiceLastfm, model.ServiceAcoustID, model.ServiceDiscogs, model.ServiceAudible,
		model.ServiceTicketmaster, model.ServiceNavidrome, model.ServiceNotify}
	return slices.DeleteFunc(order, func(name model.OutsideService) bool {
		_, used := o.at[name]
		return !used
	})
}

// noteBuiltIn notes the services no setting turns off; all others are noted
// where they are wired.
func (a *app) noteBuiltIn() {
	a.outside.use(model.ServiceMusicBrainz, a.set.MusicBrainz.URL)
	a.outside.use(model.ServiceCoverArt, "")
	a.outside.use(model.ServiceDeezer, "")
}

// wireArtists wires the watched artists and the plugins that get their albums.
func wireArtists(b *base, in *inbox.Service) (*fetch.Service, *watch.Service) {
	set, outside := b.set, b.outside
	supply := newFetch(b)
	artists := newWatch(b.db, b.mb, in, supply, b.keys, outside)
	// An address without a login is shown on health, not left out.
	switch client := newNavidrome(set, b.keys); {
	case client != nil:
		artists.UseFavourites(client)
		outside.use(model.ServiceNavidrome, set.Navidrome)
	case set.Navidrome != "":
		outside.useWrong(model.ServiceNavidrome)
	}
	return supply, artists
}

// newAuth wires the sign-in; it asks the provider nothing yet.
func newAuth(d *sql.DB, set settings.OIDC, keys *setup.Ring) *auth.Service {
	out := auth.New(repos.NewAuth(d))
	if !set.On() {
		return out
	}
	if len(set.Allowed) == 0 {
		slog.Warn("oidc.allowed is empty: nobody may sign in at the provider")
	}
	out.UseProvider(oidc.New(oidc.Config{Issuer: set.Issuer, ClientID: set.ClientID, Secret: keys.Get(oidcSecretEnv), Return: set.Return()}), set.Allowed)
	return out
}

// newAcoustID is the one client of AcoustID, so all share its limit; nil
// without both keys.
func newAcoustID(keys *setup.Ring) *acoustid.Client {
	key, user := keys.Get(acoustidKeyEnv), keys.Get(acoustidUserEnv)
	if key == "" || user == "" {
		return nil // see noteKeys
	}
	return acoustid.New(nil, key, user)
}

// noteKeys tells what imports go without for lack of a key. Only the server
// says it: ahead of the answer of a command it is noise.
func (a *app) noteKeys() {
	if a.set.Genres && a.keys.Get(lastfmKeyEnv) == "" {
		slog.Info("importing without genres: " + lastfmKeyEnv + " is not set")
	}
	if a.set.Concerts != nil && a.keys.Get(ticketmasterKeyEnv) == "" {
		slog.Info("concerts from MusicBrainz alone: " + ticketmasterKeyEnv + " is not set")
	}
	keys := a.keys.Get(acoustidKeyEnv) != "" && a.keys.Get(acoustidUserEnv) != ""
	if a.set.Fingerprint && !keys {
		slog.Info("searching without fingerprints: " + acoustidKeyEnv + " and " + acoustidUserEnv + " are not both set")
	}
	if a.set.CheckSound && !keys {
		slog.Info("not checking tags against the sound: " + acoustidKeyEnv + " and " + acoustidUserEnv + " are not both set")
	}
}

// wireDiscover wires what suggests music the library lacks, with a queue of
// its own, as asking takes long. Switched off, it has nobody to ask.
func (a *app) wireDiscover(b *base) {
	d, mb, fm := b.db, b.mb, b.lastfm
	a.searches = jobs.New()
	parts := discover.Parts{Store: repos.NewDiscover(d), Watched: repos.NewWatched(d), Albums: repos.NewAlbums(d), Catalogue: mb, Queue: a.searches}
	if a.set.Discover {
		related := deezer.New(nil, version)
		related.Pace(b.covers.DeezerPace()) // the covers ask Deezer too
		a.outside.use(model.ServiceListenBrainz, "")
		parts.Sources = []discover.Named{
			{Name: model.ServiceListenBrainz, Source: listenbrainz.New(nil, version)},
			{Name: model.ServiceDeezer, Source: related},
		}
		if fm != nil {
			parts.Sources = append(parts.Sources, discover.Named{Name: model.ServiceLastfm, Source: fm})
			a.outside.use(model.ServiceLastfm, "")
		}
	}
	// The concerts weigh by the plays too, also without suggestions.
	if client := newNavidrome(a.set, b.keys); client != nil && (a.set.Discover || a.set.Concerts != nil) {
		parts.Player = client
	}
	a.finds = discover.New(parts)
}

// wireFinds wires what looks outside for music, concerts and volumes the owner
// may want. The concerts read the plays of what finds music, so it comes first.
func (a *app) wireFinds(b *base) {
	a.wireDiscover(b)
	a.wireConcerts(b)
	a.wireVolumes(b)
}

// wireConcerts wires what finds concerts of artists (#378), with a queue of its
// own. Without a place in the settings it asks nobody.
func (a *app) wireConcerts(b *base) {
	d, mb := b.db, b.mb
	a.concertAsks = jobs.New()
	parts := concerts.Parts{Store: repos.NewConcerts(d), Watched: repos.NewWatched(d), Plays: repos.NewDiscover(d), ReadPlays: a.finds.ReadPlays,
		Albums: repos.NewAlbums(d), MusicBrainz: mb, Where: a.set.Concerts, Queue: a.concertAsks}
	if key := b.keys.Get(ticketmasterKeyEnv); key != "" && a.set.Concerts != nil {
		parts.Tickets = ticketmaster.New(nil, version, key)
		a.outside.use(model.ServiceTicketmaster, "")
	}
	a.concerts = concerts.New(parts)
}

// newLastfm is the one client of Last.fm, so all share its limit; nil without
// a key.
func newLastfm(keys *setup.Ring) *lastfm.Client {
	key := keys.Get(lastfmKeyEnv)
	if key == "" {
		return nil // see noteKeys
	}
	client := lastfm.New(nil, key)
	client.OnPro(heardPro)
	client.OnKeyRefused(heardRefused)
	return client
}

// useGenres has the planner ask Last.fm for genres, as far as the settings ask
// for them and there is a key.
func useGenres(prep *prepare.Planner, set settings.Settings, fm *lastfm.Client, outside *outsideServices) {
	if !set.Genres || fm == nil {
		return
	}
	prep.UseGenres(fm)
	outside.use(model.ServiceLastfm, "")
}

// newWatch watches artists and sends the messages, also about what the inbox
// found. Its run (artists.Run) asks every artist once a day, also while
// read-only: it changes no music.
func newWatch(d *sql.DB, mb *musicbrainz.Client, in *inbox.Service, getter watch.Getter, keys *setup.Ring, outside *outsideServices) *watch.Service {
	var sender watch.Sender
	if address := keys.Get(notifyEnv); address != "" {
		client, err := notify.New(address, nil)
		if err != nil {
			slog.Warn("no messages are sent", "variable", notifyEnv, "err", err)
			outside.useWrong(model.ServiceNotify)
		} else {
			sender = client
			outside.use(model.ServiceNotify, address)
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
func newRefresh(set settings.Settings, keys *setup.Ring) *library.Refresh {
	client := newNavidrome(set, keys)
	if set.ReadOnly || client == nil {
		return nil
	}
	return library.NewRefresh(client)
}

// newNavidrome is nil without an address or a login.
func newNavidrome(set settings.Settings, keys *setup.Ring) *navidrome.Client {
	user, password := keys.Get(navidromeUserEnv), keys.Get(navidromePasswordEnv)
	if set.Navidrome == "" || user == "" || password == "" {
		return nil
	}
	return navidrome.New(set.Navidrome, user, password, set.NavidromeLibrary)
}
