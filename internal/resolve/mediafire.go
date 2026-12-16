package resolve

import (
	"net/url"
	"path"
	"strings"

	"golang.org/x/net/html"
)

func mediaFire(s *session, u *url.URL) ([]File, error) {
	if isMediaCDN(u) {
		return direct(s, u)
	}
	if !webHost(u, "mediafire.com") {
		return nil, browser("unsupported MediaFire host")
	}
	p, err := s.page(u, nil, "mediafire.com", "mediafireusercontent.com")
	if err != nil {
		return nil, err
	}
	if p.file != nil {
		return []File{*p.file}, nil
	}
	if strings.HasPrefix(u.Path, "/folder/") {
		return linkedFiles(s, p, "mediafire.com", func(v *url.URL) bool {
			return webHost(v, "mediafire.com") && strings.HasPrefix(v.Path, "/file/")
		}, mediaFire)
	}
	var button *html.Node
	var name string
	for n := range p.doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		if n.Data == "a" && (attr(n, "id") == "downloadButton" || (button == nil && attr(n, "aria-label") == "Download file")) {
			button = n
		}
		if hasClass(n, "filename") || hasClass(n, "dl-btn-label") {
			name = text(n)
		}
	}
	if button == nil {
		return nil, browser("no public download button found; file may require login or verification")
	}
	f, err := p.download(button, "mediafire.com", "mediafireusercontent.com")
	if err != nil {
		return nil, err
	}
	link, err := parseURL(f.URL)
	if err != nil || !(isMediaCDN(link) || within(link, "mediafireusercontent.com")) {
		return nil, browser("unexpected MediaFire download host")
	}
	if f.Name == "" {
		f.Name = name
	}
	if f.Name == "" {
		f.Name = path.Base(link.Path)
	}
	return []File{f}, nil
}

func isMediaCDN(u *url.URL) bool {
	prefix, domain, ok := strings.Cut(host(u), ".")
	suffix, download := strings.CutPrefix(prefix, "download")
	return ok && domain == "mediafire.com" && download && strings.Trim(suffix, "0123456789") == ""
}
