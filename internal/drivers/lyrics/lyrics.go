// Package lyrics fetches song lyrics with wrtag's clients, keeps their
// answers and tells what each says about what it found.
//
//	Each ─► for each source, in order: memory ─► else ask ─► keep ─► see
package lyrics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"go.senan.xyz/wrtag/lyrics"
	"golang.org/x/time/rate"

	"kontor/internal/model"
)

const (
	// perSecond is what each source gets at most (REVIEW.md: one a second).
	perSecond = 1
	// timeout ends a request: a preview waits for it.
	timeout = 10 * time.Second
	// answerPrefix names the kept answers; raise the number when Kontor reads
	// them differently.
	answerPrefix = "lyrics 1 "
)

// Memory keeps what the sources answered, "" for nothing (A-14).
type Memory interface {
	Recall(service, request string) (answer string, ok bool, err error)
	Keep(service, request, answer string) error
}

// Client asks the sources.
type Client struct {
	sources map[model.LyricSource]lyrics.Source
	memory  Memory // nil: nothing is kept
}

// New returns a client. A nil http is a plain one with a timeout per source,
// else all sources use the one given.
func New(client *http.Client) *Client {
	c := &Client{sources: map[model.LyricSource]lyrics.Source{}}
	for _, name := range model.LyricSources {
		source, err := lyrics.NewSource(string(name))
		if err != nil {
			panic(err) // wrtag no longer knows a name of model.LyricSources
		}
		setUp(source, client)
		c.sources[name] = source
	}
	return c
}

// setUp gives a source Kontor's limit, its end of requests, the guard of what
// it asks and reads and, for LRCLIB, the ear for what its client leaves out.
func setUp(source lyrics.Source, client *http.Client) {
	limiter := rate.NewLimiter(rate.Limit(perSecond), 1)
	use := func(own *http.Client) *http.Client {
		if client != nil {
			copied := *client
			own = &copied
		} else {
			own.Timeout = timeout
		}
		own.Transport = guarded{own.Transport}
		return own
	}

	switch s := source.(type) {
	case *lyrics.LRCLib:
		s.HTTPClient, s.Limiter = use(s.HTTPClient), limiter
		s.HTTPClient.Transport = listening{s.HTTPClient.Transport}
	case *lyrics.LRCRed:
		s.HTTPClient, s.Limiter = use(s.HTTPClient), limiter
	case *lyrics.Lrcmux:
		s.HTTPClient, s.Limiter = use(s.HTTPClient), limiter
	case *lyrics.Unison:
		s.HTTPClient, s.Limiter = use(s.HTTPClient), limiter
	case *lyrics.Genius:
		s.HTTPClient, s.Limiter = use(s.HTTPClient), limiter
	case *lyrics.Musixmatch:
		s.HTTPClient, s.Limiter = use(s.HTTPClient), limiter
	}
}

// Remember has the client keep the answers. Call it before the first request.
func (c *Client) Remember(memory Memory) { c.memory = memory }

// Naming keeps of the sources those that name the album and the length of
// what they find: only such a text can be sure without the owner.
func Naming(sources []model.LyricSource) (out []model.LyricSource) {
	for _, source := range sources {
		if source == model.SourceLRCLIB {
			out = append(out, source)
		}
	}
	return out
}

// Run is one go through many songs: a source that failed once is not asked
// again in it.
type Run struct {
	client *Client
	order  []model.LyricSource
	down   []model.LyricSource
}

// Start begins a run that asks these sources, in this order.
func (c *Client) Start(order []model.LyricSource) *Run { return &Run{client: c, order: order} }

// Down names the sources that did not answer in this run.
func (r *Run) Down() []model.LyricSource { return r.down }

// Each asks one source after the other about a song and hands what each has to
// see, until see says enough. Only a cancel is an error.
func (r *Run) Each(ctx context.Context, q model.LyricQuery, see func(model.Lyric) (enough bool)) error {
	for _, source := range r.order {
		if r.isDown(source) {
			continue
		}
		found, err := r.client.ask(ctx, source, q)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			slog.Warn("find lyrics, asking this source no more", "source", source, "artist", q.Artist, "title", q.Title, "err", err)
			r.down = append(r.down, source)
			continue
		}
		if found.Text != "" && see(found) {
			return nil
		}
	}
	return nil
}

func (r *Run) isDown(source model.LyricSource) bool {
	for _, down := range r.down {
		if down == source {
			return true
		}
	}
	return false
}

// ask answers from memory, else asks the source and keeps what it says.
func (c *Client) ask(ctx context.Context, source model.LyricSource, q model.LyricQuery) (model.Lyric, error) {
	service := answerPrefix + string(source)
	request := fmt.Sprintf("%q %q %.0f", q.Artist, q.Title, q.Length.Seconds())
	if found, ok := c.recall(service, request); ok {
		return found, nil
	}

	found, err := c.fetch(ctx, source, q)
	if err != nil || ctx.Err() != nil || c.memory == nil {
		return found, err
	}
	answer := ""
	if found.Text != "" {
		data, err := json.Marshal(found)
		if err != nil {
			return found, err
		}
		answer = string(data)
	}
	if err := c.memory.Keep(service, request, answer); err != nil {
		slog.Warn("keep an answer", "service", service, "err", err)
	}
	return found, nil
}

func (c *Client) recall(service, request string) (model.Lyric, bool) {
	var out model.Lyric
	if c.memory == nil {
		return out, false
	}
	answer, ok, err := c.memory.Recall(service, request)
	if ok && answer != "" {
		err = json.Unmarshal([]byte(answer), &out)
	}
	if err != nil {
		slog.Warn("read a kept answer", "service", service, "err", err)
		return model.Lyric{}, false
	}
	return out, ok
}

// fetch asks a source: synced if it has that, else plain. A song it does not
// know, or one without lyrics, has the text "".
func (c *Client) fetch(ctx context.Context, source model.LyricSource, q model.LyricQuery) (model.Lyric, error) {
	out := model.Lyric{Source: source}
	client, ok := c.sources[source]
	if !ok {
		return out, fmt.Errorf("unknown source %q", source)
	}

	heard := &said{}
	text, err := client.Search(context.WithValue(ctx, saidKey{}, heard), q.Artist, q.Title, q.Length)
	if errors.Is(err, lyrics.ErrTrackNotFound) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	out.Text = text
	out.Album, out.Length = heard.album()
	return out, nil
}
