package resolve

import (
	"errors"
	"net/url"
	"path"
	"strings"

	"golang.org/x/net/html"
)

// Expand only links rendered by public pages, never private APIs or scripts.
func linkedFiles(s *session, p *page, domain string, match func(*url.URL) bool, resolve func(*session, *url.URL) ([]File, error)) ([]File, error) {
	var links []*url.URL
	seen := map[string]bool{}
	for n := range p.doc.Descendants() {
		if n.Type != html.ElementNode || n.Data != "a" {
			continue
		}
		v, err := destination(p.base, attr(n, "href"), domain)
		if err != nil || !match(v) || seen[v.String()] {
			continue
		}
		seen[v.String()] = true
		links = append(links, v)
		if len(links) > maxFiles || (domain != "dropbox.com" && len(links) > s.remaining) {
			return nil, errors.New("too many links; choose a smaller folder")
		}
	}
	if len(links) == 0 {
		return nil, browser("no public file links in the folder; the listing may require JavaScript")
	}
	var files []File
	for _, v := range links {
		items, err := resolve(s, v)
		if err != nil {
			return nil, err
		}
		files = append(files, items...)
	}
	return files, nil
}

func drive(s *session, u *url.URL) ([]File, error) {
	if host(u) != "drive.google.com" {
		return nil, browser("unsupported Drive host")
	}
	if strings.Contains(u.Path, "/folders/") || u.Path == "/folderview" {
		p, err := s.page(u, nil, "drive.google.com")
		if err != nil {
			return nil, err
		}
		if p.file != nil {
			return []File{*p.file}, nil
		}
		return linkedFiles(s, p, "drive.google.com", func(v *url.URL) bool {
			return host(v) == "drive.google.com" && strings.HasPrefix(v.Path, "/file/d/") && !strings.Contains(v.Path, "/folders/")
		}, drive)
	}
	q := u.Query()
	id := q.Get("id")
	if tail, ok := strings.CutPrefix(u.Path, "/file/d/"); ok {
		id, _, _ = strings.Cut(tail, "/")
	} else if u.Path != "/open" && u.Path != "/uc" {
		return nil, browser("expected a Drive /file/d/, /open or /uc share")
	}
	if !idPattern.MatchString(id) {
		return nil, errors.New("invalid Google Drive file ID")
	}
	params := url.Values{"id": {id}, "export": {"download"}}
	if k := q.Get("resourcekey"); k != "" {
		params.Set("resourcekey", k)
	}
	target := &url.URL{Scheme: "https", Host: "drive.usercontent.google.com", Path: "/download", RawQuery: params.Encode()}
	p, err := s.page(target, nil, "drive.usercontent.google.com", "drive.google.com", "googleusercontent.com")
	if err != nil {
		return nil, err
	}
	if p.file == nil {
		return nil, browser("Google Drive requires confirmation, sign-in or permission")
	}
	return []File{*p.file}, nil
}

func dropbox(s *session, u *url.URL) ([]File, error) {
	if !webHost(u, "dropbox.com") {
		return nil, browser("unsupported Dropbox host")
	}
	if strings.HasPrefix(u.Path, "/sh/") || strings.HasPrefix(u.Path, "/scl/fo/") {
		p, err := s.page(u, nil, "dropbox.com", "dropboxusercontent.com")
		if err != nil {
			return nil, err
		}
		if p.file != nil {
			return []File{*p.file}, nil
		}
		return linkedFiles(s, p, "dropbox.com", func(v *url.URL) bool {
			return webHost(v, "dropbox.com") && dropboxFile(v)
		}, dropbox)
	}
	if !dropboxFile(u) {
		return nil, browser("expected a Dropbox file or folder share")
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, errors.New("invalid Dropbox sharing parameters")
	}
	q.Del("raw")
	q.Set("dl", "1")
	u.RawQuery = q.Encode()
	return []File{{URL: u.String(), Name: path.Base(u.Path), Size: -1}}, nil
}

func dropboxFile(u *url.URL) bool {
	for _, prefix := range []string{"/s/", "/scl/fi/"} {
		if rest, ok := strings.CutPrefix(u.Path, prefix); ok {
			key, name, found := strings.Cut(rest, "/")
			return found && idPattern.MatchString(key) && name != ""
		}
	}
	return false
}
