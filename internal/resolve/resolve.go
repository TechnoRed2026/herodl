// Package resolve converts public share links into download candidates.
package resolve

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// ErrPassword means the caller may prompt for a GoFile folder password and
// retry with a new Resolver. Use errors.Is to recognize wrapped errors.
var ErrPassword = errors.New("folder password required or incorrect")

// ErrInvalidURL identifies link syntax errors that can be corrected in the editor.
var ErrInvalidURL = errors.New("invalid HTTP(S) URL")

// File is one selectable download. Size is -1 when unknown. Name is a
// suggested basename, not a path. URLs may contain private share keys.
type File struct {
	URL, Name, SHA256 string
	Size              int64
	Headers           http.Header
}

type Resolver interface {
	Match(rawURL string) bool
	Resolve(rawURL string) ([]File, error)
}

type registry []Resolver

type site struct {
	name    string
	domain  string
	resolve func(*session, *url.URL) ([]File, error)
	ctx     context.Context
	client  *http.Client
}

// New returns an ordered registry. A site error must never fall through to
// the direct handler: that would silently download a login or error page.
func New(ctx context.Context, client *http.Client, password string) Resolver {
	if client == nil {
		client = http.DefaultClient
	}
	gofile := goFileHandler(password)
	var sites registry
	add := func(name, domain string, fn func(*session, *url.URL) ([]File, error)) {
		sites = append(sites, site{name, domain, fn, ctx, client})
	}
	add("GoFile", "gofile.io", gofile)
	add("MediaFire", "mediafire.com", mediaFire)
	add("Pixeldrain", "pixeldrain.com", pixelDrain)
	add("Pixeldrain", "pixeldrain.net", pixelDrain)
	add("Google Drive", "drive.google.com", drive)
	add("Dropbox", "dropbox.com", dropbox)
	add("1fichier", "1fichier.com", fichier)
	add("Catbox", "catbox.moe", catbox)
	add("MEGA", "mega.nz", mega)
	add("MEGA", "mega.co.nz", mega)
	add("Direct", "", direct)
	return sites
}

func (r registry) Match(raw string) bool {
	_, err := parseURL(raw)
	return err == nil
}

func (r registry) Resolve(raw string) ([]File, error) {
	u, err := parseURL(raw)
	if err != nil {
		return nil, err
	}
	for _, plugin := range r {
		if plugin.Match(u.String()) {
			return plugin.Resolve(u.String())
		}
	}
	return nil, errors.New("unsupported URL")
}

func (p site) Match(raw string) bool {
	u, err := parseURL(raw)
	return err == nil && (p.domain == "" || within(u, p.domain))
}

func (p site) Resolve(raw string) ([]File, error) {
	u, err := parseURL(raw)
	if err != nil {
		return nil, err
	}
	if err := p.ctx.Err(); err != nil {
		return nil, err
	}
	if p.domain != "" {
		if !within(u, p.domain) || (u.Port() != "" && u.Port() != "443" && !(u.Scheme == "http" && u.Port() == "80")) {
			return nil, errors.New("unexpected share host or port")
		}
		u.Scheme, u.Host = "https", host(u)
	}
	var hash string
	if key, val, ok := strings.Cut(u.Fragment, "="); ok && strings.EqualFold(key, "sha256") {
		hash = strings.ToLower(val)
		if !validHash(hash) {
			return nil, errors.New("invalid SHA-256 fragment: expected 64 hexadecimal digits")
		}
	}
	u.Fragment, u.RawFragment = "", ""
	ctx, cancel := context.WithTimeout(p.ctx, 2*time.Minute)
	defer cancel()
	s := newSession(ctx, p.client)
	files, err := p.resolve(s, u)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p.name, err)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("%s: no public files found", p.name)
	}
	if hash != "" && len(files) != 1 {
		return nil, errors.New("a SHA-256 fragment requires a single file")
	}
	for i := range files {
		f := &files[i]
		if f.Size < -1 || (f.SHA256 != "" && !validHash(f.SHA256)) {
			return nil, fmt.Errorf("%s: invalid file size or SHA-256", p.name)
		}
		f.Name = basename(f.Name)
		f.SHA256 = strings.ToLower(f.SHA256)
		if hash != "" {
			if f.SHA256 != "" && hash != f.SHA256 {
				return nil, errors.New("share SHA-256 differs from the URL fragment")
			}
			f.SHA256 = hash
		}
	}
	return files, nil
}

func parseURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || strings.ContainsAny(raw, "\\\r\n\t") || strings.ContainsAny(u.Host, "% ") {
		return nil, fmt.Errorf("%w; check for extra text or invalid characters", ErrInvalidURL)
	}
	if u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, fmt.Errorf("%w; use https://host/file", ErrInvalidURL)
	}
	if u.User != nil {
		return nil, errors.New("remove embedded credentials from the HTTP(S) URL")
	}
	return u, nil
}

func host(u *url.URL) string { return strings.TrimSuffix(strings.ToLower(u.Hostname()), ".") }

func within(u *url.URL, domain string) bool {
	h := host(u)
	return h == domain || strings.HasSuffix(h, "."+domain)
}

func webHost(u *url.URL, domain string) bool {
	h := host(u)
	return h == domain || h == "www."+domain
}

// Check every destination supplied by a page or API, not just the input URL.
func destination(base *url.URL, href string, domains ...string) (*url.URL, error) {
	href = strings.TrimSpace(href)
	if href != "" && !strings.ContainsAny(href, "\\\r\n\t") {
		v, err := base.Parse(href)
		if err == nil && trusted(v, domains...) {
			v.Fragment, v.RawFragment = "", ""
			return v, nil
		}
	}
	return nil, errors.New("missing or untrusted download link; open the share in a browser")
}

func trusted(u *url.URL, domains ...string) bool {
	if u.Scheme != "https" || u.User != nil || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	for _, d := range domains {
		if within(u, d) {
			return true
		}
	}
	return false
}

var (
	idPattern  = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,256}$`)
	deviceName = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9]|lpt[0-9])(\.|$)`)
)

func validHash(h string) bool {
	_, err := hex.DecodeString(h)
	return len(h) == 64 && err == nil
}

func basename(name string) string {
	name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	name = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r), unicode.In(r, unicode.Cf):
			return -1
		case strings.ContainsRune(`<>:"/\|?*`, r):
			return '_'
		}
		return r
	}, name)
	name = strings.TrimRight(strings.TrimSpace(name), ". ")
	if deviceName.MatchString(name) {
		return "_" + name
	}
	return name
}

func browser(why string) error {
	return errors.New(why + "; open the share in a browser and paste the direct file link")
}

func direct(_ *session, u *url.URL) ([]File, error) {
	var name string
	if !strings.HasSuffix(u.Path, "/") {
		name = path.Base(u.Path)
	}
	return []File{{URL: u.String(), Name: name, Size: -1}}, nil
}

func mega(_ *session, _ *url.URL) ([]File, error) {
	return nil, browser("encrypted MEGA shares are not supported")
}
