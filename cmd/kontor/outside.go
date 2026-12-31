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
	"net/url"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"kontor/internal/model"
)

// hearer is who wants to know; health.Service is one.
type hearer interface {
	Heard(name model.OutsideService, problem model.OutsideProblem, status int)
}

// ears is what the running server hears with; nil: nobody.
var ears atomic.Pointer[ear]

type ear struct {
	to hearer
	// hosts are exact, ".suffix" or "prefix.", or begin an address: "host/path/".
	hosts map[string]model.OutsideService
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
	name, ok := heard.name(req.URL)
	if !ok {
		return resp, err
	}

	if err != nil {
		heard.to.Heard(name, problemOf(req.Context(), err), 0)
		return resp, err
	}
	if failedStatus(resp.StatusCode) {
		heard.to.Heard(name, model.OutsideStatus, resp.StatusCode)
		return resp, err
	}
	heard.to.Heard(name, model.OutsideAnswered, 0)
	return resp, err
}

// heardPro tells the page on health why Last.fm refused: its status, heard
// above, does not say.
func heardPro() {
	if heard := ears.Load(); heard != nil {
		heard.to.Heard(model.ServiceLastfm, model.OutsidePro, http.StatusForbidden)
	}
}

// heardRefused is heardPro for a key Last.fm does not take; it may say so
// with status 200.
func heardRefused() {
	if heard := ears.Load(); heard != nil {
		heard.to.Heard(model.ServiceLastfm, model.OutsideKey, http.StatusForbidden)
	}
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
func problemOf(ctx context.Context, err error) model.OutsideProblem {
	// A client whose time is up may only say "canceled".
	if limit, ok := ctx.Deadline(); ok && !time.Now().Before(limit) {
		return model.OutsideTimeout
	}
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

// name finds the service an address belongs to. Two of the owner may share a
// host: the longest beginning counts.
func (e *ear) name(at *url.URL) (model.OutsideService, bool) {
	host := at.Host
	longest := ""
	for begin := range e.hosts {
		if strings.HasPrefix(host+at.Path+"/", begin) && strings.Contains(begin, "/") && len(begin) > len(longest) {
			longest = begin
		}
	}
	if longest != "" {
		return e.hosts[longest], true
	}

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

// hostsOf maps the hosts the drivers ask to their services; those of the owner
// only if set up.
func hostsOf(a *app) map[string]model.OutsideService {
	out := map[string]model.OutsideService{
		"coverartarchive.org": model.ServiceCoverArt, "archive.org": model.ServiceCoverArt, ".archive.org": model.ServiceCoverArt,
		"api.deezer.com": model.ServiceDeezer, "labs.api.listenbrainz.org": model.ServiceListenBrainz,
		".dzcdn.net": model.ServiceDeezer,
		"lrclib.net": model.ServiceLyrics, "lrc.red": model.ServiceLyrics, "api.lrcmux.dev": model.ServiceLyrics,
		"unison.boidu.dev": model.ServiceLyrics, "genius.com": model.ServiceLyrics, "www.musixmatch.com": model.ServiceLyrics,
		"ws.audioscrobbler.com": model.ServiceLastfm,
		"app.ticketmaster.com":  model.ServiceTicketmaster,
		"api.acoustid.org":      model.ServiceAcoustID,
		"api.discogs.com":       model.ServiceDiscogs,
		"api.audible.":          model.ServiceAudible, "api.audnex.us": model.ServiceAudible,
		"m.media-amazon.com": model.ServiceAudible, ".ssl-images-amazon.com": model.ServiceAudible,
	}
	for name, address := range a.outside.at {
		out[beginOf(address)] = name
	}
	delete(out, "")
	return out
}
