package resolve

import (
	"errors"
	"net/url"
	"path"
	"strings"

	"golang.org/x/net/html"
)

func catbox(s *session, u *url.URL) ([]File, error) {
	switch host(u) {
	case "files.catbox.moe", "litter.catbox.moe", "litterbox.catbox.moe":
		if strings.Trim(u.Path, "/") != "" {
			return direct(s, u)
		}
	}
	if !webHost(u, "catbox.moe") || !strings.HasPrefix(u.Path, "/c/") {
		return nil, browser("expected a Catbox album or direct Catbox/Litterbox URL")
	}
	p, err := s.page(u, nil, "catbox.moe")
	if err != nil {
		return nil, err
	}
	if p.file != nil {
		return []File{*p.file}, nil
	}
	seen := map[string]bool{}
	var files []File
	for n := range p.doc.Descendants() {
		if n.Type != html.ElementNode || n.Data != "a" {
			continue
		}
		v, err := destination(p.base, attr(n, "href"), "files.catbox.moe")
		if err != nil || host(v) != "files.catbox.moe" || seen[v.String()] {
			continue
		}
		if len(files) >= maxFiles {
			return nil, errors.New("album too large")
		}
		seen[v.String()] = true
		files = append(files, File{URL: v.String(), Name: path.Base(v.Path), Size: -1, SHA256: attr(n, "data-sha256")})
	}
	if len(files) == 0 {
		return nil, browser("empty or inaccessible Catbox album")
	}
	return files, nil
}
