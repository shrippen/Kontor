// Package forge reads the releases of a repository on a Git server (#478):
// Gitea or Forgejo, GitHub, GitLab. Asked as the owner, so that it may be a
// private one (access.go).
//
//	Releases ─► the API: releases, newest first, each with its files
//	Load ─────► a file, maybe by a redirect to where the server keeps it
//
// The access goes to the host of the server alone.
package forge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"kontor/internal/drivers/outside"
	"kontor/internal/model"
)

// Kind is a kind of Git server.
type Kind string

const (
	Gitea  Kind = "gitea" // Forgejo too
	GitHub Kind = "github"
	GitLab Kind = "gitlab"
)

// Kinds are all there are.
var Kinds = []Kind{Gitea, GitHub, GitLab}

const (
	agent     = "Kontor/1.0"
	perSecond = 5
	timeout   = 30 * time.Second
	maxList   = 8 << 20 // bytes of a list of releases
	perPage   = 50      // the most Gitea gives
	maxPages  = 4
	// loadTimeout ends a download that takes forever.
	loadTimeout  = 30 * time.Minute
	maxRedirects = 3

	gitHubHost = "github.com"
	gitHubAPI  = "https://api.github.com"
)

var (
	// ErrAddress means this is no address of a repository.
	ErrAddress = model.BadInput("this is no address of a repository, like https://git.example.org/name/plugins")
	// ErrNoRepo means the server does not show the repository. It does not say
	// whether there is none or the access does not reach it.
	ErrNoRepo = errors.New("the Git server shows no such repository")
	// ErrAnswer means something answered, but not as a Git server of this kind.
	ErrAnswer = errors.New("the Git server answers in an unknown way")
	// ErrTooBig means a file is bigger than allowed.
	ErrTooBig = errors.New("the file is too big")

	// errPlain is a file by http from a server asked by https.
	errPlain    = errors.New("the Git server offers a file without encryption")
	errRedirect = errors.New("the Git server redirects to where nobody should follow")
)

// Repo is a repository on a server.
type Repo struct {
	Kind Kind
	base string // "https://git.example.org", with a folder if the server has one
	path string // "owner/name"; at GitLab groups may be nested
}

// ParseRepo reads the address of the page of a repository.
func ParseRepo(kind Kind, address string) (Repo, error) {
	at, err := url.Parse(strings.TrimSpace(address))
	if err != nil || at.Host == "" || at.User != nil || at.RawQuery != "" || at.Fragment != "" {
		return Repo{}, ErrAddress
	}
	if at.Scheme != "https" && at.Scheme != "http" || !slices.Contains(Kinds, kind) {
		return Repo{}, ErrAddress
	}

	parts := strings.Split(strings.Trim(strings.TrimSuffix(strings.TrimRight(at.Path, "/"), ".git"), "/"), "/")
	const least = 2 // owner and name
	if len(parts) < least || slices.ContainsFunc(parts, func(part string) bool { return part == "" || part == "." || part == ".." }) {
		return Repo{}, ErrAddress
	}
	repo := Repo{Kind: kind, base: at.Scheme + "://" + at.Host}
	if kind != GitLab && len(parts) > least {
		cut := len(parts) - least
		repo.base += "/" + strings.Join(parts[:cut], "/")
		parts = parts[cut:]
	}
	repo.path = strings.Join(parts, "/")
	return repo, nil
}

// Address is that of the page of the repository.
func (r Repo) Address() string { return r.base + "/" + r.path }

// Plain tells whether the access would go over the network unencrypted.
func (r Repo) Plain() bool { return strings.HasPrefix(r.base, "http://") }

// escaped is the path with each part escaped.
func (r Repo) escaped() string {
	parts := strings.Split(r.path, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

// Release is one release with its files.
type Release struct {
	Tag   string
	Time  time.Time
	Files []File
}

// File is one file of a release.
type File struct {
	Name    string
	address string
}

// Access gives what proves who asks, "" for nobody. It may ask the server for
// a new one first.
type Access func(ctx context.Context) (string, error)

// Client reads one repository.
type Client struct {
	repo   Repo
	access Access
	api    *outside.Client
	load   *http.Client
}

// New returns a client. A nil http is a plain one.
func New(repo Repo, access Access, client *http.Client) *Client {
	load := &http.Client{Timeout: loadTimeout}
	if client != nil {
		load.Transport = client.Transport
	}
	load.CheckRedirect = follow
	return &Client{repo: repo, access: access, load: load,
		api: outside.New(client, outside.Rules{Agent: agent, PerSecond: perSecond, Timeout: timeout, Most: maxList})}
}

// follow goes where the server keeps its files, often a host of its own. The
// access stays behind: net/http would take it along to a host below the first.
func follow(next *http.Request, via []*http.Request) error {
	first := via[0].URL
	if len(via) > maxRedirects || first.Scheme == "https" && next.URL.Scheme != "https" {
		return errRedirect
	}
	if next.URL.Host != first.Host {
		next.Header.Del("Authorization")
	}
	next.Header.Del("Referer")
	return nil
}

// Releases lists what is released, the newest first: no drafts and no
// versions to try out.
func (c *Client) Releases(ctx context.Context) ([]Release, error) {
	var out []Release
	for page := 1; page <= maxPages; page++ {
		found, all, err := c.page(ctx, page)
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
		if all < perPage {
			break
		}
	}
	slices.SortStableFunc(out, func(a, b Release) int { return b.Time.Compare(a.Time) })
	return out, nil
}

// page is one page of the list, and how many releases it had.
func (c *Client) page(ctx context.Context, page int) ([]Release, int, error) {
	address, query := c.repo.base, url.Values{"page": {strconv.Itoa(page)}, "per_page": {strconv.Itoa(perPage)}}
	switch c.repo.Kind {
	case GitHub:
		if address += "/api/v3"; strings.EqualFold(strings.TrimPrefix(c.repo.base, "https://"), gitHubHost) {
			address = gitHubAPI
		}
		address += "/repos/" + c.repo.escaped() + "/releases"
	case GitLab:
		address += "/api/v4/projects/" + url.PathEscape(c.repo.path) + "/releases"
	default:
		address += "/api/v1/repos/" + c.repo.escaped() + "/releases"
		query.Set("limit", strconv.Itoa(perPage))
	}

	header, err := c.header(ctx)
	if err != nil {
		return nil, 0, err
	}
	data, status, err := c.api.Get(ctx, address+"?"+query.Encode(), header)
	if err != nil {
		return nil, 0, err
	}
	if err := failed(status); err != nil {
		return nil, 0, err
	}
	var list []release
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, 0, ErrAnswer
	}
	var out []Release
	for _, r := range list {
		if !r.Draft && !r.Prerelease && !r.Upcoming {
			out = append(out, c.read(r))
		}
	}
	return out, len(list), nil
}

// release is one of an answer, whatever the kind of server.
type release struct {
	Tag        string    `json:"tag_name"`
	Draft      bool      `json:"draft"`
	Prerelease bool      `json:"prerelease"`
	Published  time.Time `json:"published_at"` // Gitea, GitHub

	Released time.Time       `json:"released_at"` // GitLab
	Upcoming bool            `json:"upcoming_release"`
	Assets   json.RawMessage `json:"assets"` // a list; at GitLab an object
}

type asset struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

func (c *Client) read(r release) Release {
	out := Release{Tag: r.Tag, Time: r.Published}
	var assets []asset
	if c.repo.Kind == GitLab {
		out.Time = r.Released
		var held struct {
			Links []asset `json:"links"`
		}
		if json.Unmarshal(r.Assets, &held) == nil {
			assets = held.Links
		}
	} else if json.Unmarshal(r.Assets, &assets) != nil {
		return out
	}

	for _, a := range assets {
		file := File{Name: a.Name, address: a.URL}
		if c.repo.Kind == Gitea {
			// The address in the answer is built from the server's own name,
			// which may not be the one it is asked by.
			file.address = c.repo.base + "/" + c.repo.escaped() + "/releases/download/" + url.PathEscape(r.Tag) + "/" + url.PathEscape(a.Name)
		}
		if a.Name == path.Base(a.Name) && file.address != "" {
			out.Files = append(out.Files, file)
		}
	}
	return out
}

// Load writes a file of at most so many bytes to out.
func (c *Client) Load(ctx context.Context, file File, out io.Writer, most int64) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, file.address, nil)
	if err != nil {
		return ErrAnswer
	}
	if strings.HasPrefix(c.repo.base, "https:") && req.URL.Scheme != "https" {
		return errPlain
	}
	header, err := c.header(ctx)
	if err != nil {
		return err
	}
	// A link of GitLab may lead anywhere.
	if !c.own(req.URL) {
		header.Del("Authorization")
	}
	req.Header = header
	req.Header.Set("Accept", "application/octet-stream") // GitHub: the file, not what is known of it
	req.Header.Set("User-Agent", agent)

	res, err := c.load.Do(req)
	if err != nil {
		return withoutAddress(err)
	}
	defer res.Body.Close()
	if err := failed(res.StatusCode); err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(res.Body, most+1))
	if err != nil {
		return withoutAddress(err)
	}
	if n > most {
		return ErrTooBig
	}
	return nil
}

// own tells whether an address is of the server itself.
func (c *Client) own(at *url.URL) bool {
	base, err := url.Parse(c.repo.base)
	if err != nil || at.Scheme != base.Scheme {
		return false
	}
	return strings.EqualFold(at.Host, base.Host) || gitHubAPI == at.Scheme+"://"+at.Host && strings.EqualFold(base.Host, gitHubHost)
}

func (c *Client) header(ctx context.Context) (http.Header, error) {
	out := http.Header{}
	if c.access == nil {
		return out, nil
	}
	token, err := c.access(ctx)
	if err == nil && token != "" {
		out.Set("Authorization", "Bearer "+token)
	}
	return out, err
}

func failed(status int) error {
	switch status {
	case http.StatusOK:
		return nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("the Git server: %w", model.ErrKeyRefused)
	case http.StatusNotFound:
		return ErrNoRepo
	case http.StatusTooManyRequests:
		return fmt.Errorf("the Git server: %w", model.ErrTooMany)
	}
	return fmt.Errorf("the Git server: status %d", status)
}

// withoutAddress drops the address net/http quotes: one a file is redirected
// to may carry a key.
func withoutAddress(err error) error {
	if quoting := (*url.Error)(nil); errors.As(err, &quoting) {
		// A redirect that is no address is quoted once more, as text.
		if strings.Contains(quoting.Err.Error(), "Location header") {
			return errRedirect
		}
		return quoting.Err
	}
	return err
}
