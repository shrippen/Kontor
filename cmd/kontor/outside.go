package main

// What Kontor asks of other services passes here, so that the page on health
// knows the last answer and failure of each. It adds no request.
//
//	driver ─► http.DefaultTransport = overheard ─► the network
//	                                     └─► health.Heard(service, problem)

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"syscall"

	"kontor/internal/model"
	"kontor/internal/settings"
)

// hearer is who wants to know; health.Service is one.
type hearer interface {
	Heard(name model.OutsideService, problem model.OutsideProblem, status int)
}

// ears is what the running server hears with; nil: nobody.
var ears atomic.Pointer[ear]

type ear struct {
	to    hearer
	hosts map[string]model.OutsideService // exact, or ".suffix", or "prefix."
}

// overheard is the transport all drivers end in.
type overheard struct{ next http.RoundTripper }

func (o overheard) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := o.next.RoundTrip(req)
	heard := ears.Load()
	// Called off by Kontor itself: that says nothing of the service.
	if heard == nil || errors.Is(err, context.Canceled) {
		return resp, err
	}
	name, ok := heard.name(req.URL.Host)
	if !ok {
		return resp, err
	}

	if err != nil {
		heard.to.Heard(name, problemOf(err), 0)
		return resp, err
	}
	if failedStatus(resp.StatusCode) {
		heard.to.Heard(name, model.OutsideStatus, resp.StatusCode)
		return resp, err
	}
	heard.to.Heard(name, model.OutsideAnswered, 0)
	return resp, err
}

// failedStatus: the service did not serve. "Not found" is an answer.
func failedStatus(status int) bool {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests, http.StatusFailedDependency:
		return true
	}
	return status >= http.StatusInternalServerError
}

// problemOf says why a request failed. The error itself is not kept: it names
// the address, with keys and what was asked for.
func problemOf(err error) model.OutsideProblem {
	var refused syscall.Errno
	var unknown *net.DNSError
	var certificate *tls.CertificateVerificationError
	var slow net.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded) || errors.As(err, &slow) && slow.Timeout():
		return model.OutsideTimeout
	case errors.As(err, &unknown):
		return model.OutsideUnknownHost
	case errors.As(err, &certificate):
		return model.OutsideCertificate
	case errors.As(err, &refused) && refused == syscall.ECONNREFUSED:
		return model.OutsideRefused
	}
	return model.OutsideSilent
}

// name finds the service a host belongs to.
func (e *ear) name(host string) (model.OutsideService, bool) {
	if name, ok := e.hosts[host]; ok {
		return name, true
	}
	for pattern, name := range e.hosts {
		if strings.HasPrefix(pattern, ".") && strings.HasSuffix(host, pattern) ||
			strings.HasSuffix(pattern, ".") && strings.HasPrefix(host, pattern) {
			return name, true
		}
	}
	return "", false
}

// hostsOf maps the hosts the drivers ask to their services; those of the
// settings only if set up.
func hostsOf(set settings.Settings) map[string]model.OutsideService {
	out := map[string]model.OutsideService{
		"coverartarchive.org": model.ServiceCoverArt, "archive.org": model.ServiceCoverArt, ".archive.org": model.ServiceCoverArt,
		"api.deezer.com": model.ServiceDeezer, ".dzcdn.net": model.ServiceDeezer,
		"lrclib.net": model.ServiceLyrics, "lrc.red": model.ServiceLyrics, "api.lrcmux.dev": model.ServiceLyrics,
		"unison.boidu.dev": model.ServiceLyrics, "genius.com": model.ServiceLyrics, "www.musixmatch.com": model.ServiceLyrics,
		"ws.audioscrobbler.com": model.ServiceLastfm,
		"api.acoustid.org":      model.ServiceAcoustID,
		"api.discogs.com":       model.ServiceDiscogs,
		"api.audible.":          model.ServiceAudible, "api.audnex.us": model.ServiceAudible,
		"m.media-amazon.com": model.ServiceAudible, ".ssl-images-amazon.com": model.ServiceAudible,
	}
	out[hostOf(set.MusicBrainz.URL)] = model.ServiceMusicBrainz
	if newNavidrome(set) != nil {
		out[hostOf(set.Navidrome)] = model.ServiceNavidrome
	}
	if address := os.Getenv(notifyEnv); address != "" {
		out[hostOf(address)] = model.ServiceNotify
	}
	delete(out, "")
	return out
}
