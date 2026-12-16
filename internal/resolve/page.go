package resolve

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

type page struct {
	base *url.URL
	doc  *html.Node
	file *File
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return strings.TrimSpace(a.Val)
		}
	}
	return ""
}

func hasClass(n *html.Node, class string) bool {
	return slices.Contains(strings.Fields(attr(n, "class")), class)
}

func text(n *html.Node) string {
	var b strings.Builder
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			b.WriteByte(' ')
		}
		if n.Type == html.ElementNode && (n.Data == "script" || n.Data == "style") {
			return
		}
		for child := range n.ChildNodes() {
			visit(child)
		}
	}
	visit(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

func (s *session) page(target *url.URL, form url.Values, domains ...string) (*page, error) {
	resp, err := s.request(target.String(), form, domains...)
	if err != nil {
		return nil, err
	}
	p := &page{base: resp.Request.URL}
	kind, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	disposition, params, _ := mime.ParseMediaType(resp.Header.Get("Content-Disposition"))
	if disposition == "attachment" || kind == "application/octet-stream" || kind == "application/zip" ||
		strings.HasPrefix(kind, "image/") || strings.HasPrefix(kind, "video/") || strings.HasPrefix(kind, "audio/") {
		// Stop at the headers; the download engine owns the actual transfer.
		resp.Body.Close()
		p.file = &File{URL: p.base.String(), Name: params["filename"], Size: resp.ContentLength, SHA256: headerHash(resp.Header)}
		return p, nil
	}
	data, err := readMetadata(resp)
	if err != nil {
		return nil, err
	}
	p.doc, err = html.Parse(bytes.NewReader(data))
	if err != nil {
		return nil, browser("could not parse share page")
	}
	for n := range p.doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		markers := strings.ToLower(attr(n, "id") + " " + attr(n, "class") + " " + attr(n, "name"))
		if strings.Contains(markers, "captcha") || strings.Contains(markers, "cf-turnstile") ||
			strings.Contains(markers, "challenge-form") || (n.Data == "iframe" && strings.Contains(attr(n, "src"), "captcha")) {
			return nil, browser("CAPTCHA or verification required")
		}
		if n.Data == "input" && strings.EqualFold(attr(n, "type"), "password") {
			return nil, browser("password or login required")
		}
	}
	return p, nil
}

func headerHash(h http.Header) string {
	for _, key := range []string{"Repr-Digest", "Content-Digest", "Digest"} {
		for _, field := range strings.Split(h.Get(key), ",") {
			alg, value, ok := strings.Cut(strings.TrimSpace(field), "=")
			if ok && strings.EqualFold(alg, "sha-256") {
				b, err := base64.StdEncoding.DecodeString(strings.Trim(strings.TrimSpace(value), ":"))
				if err != nil || len(b) != 32 {
					return "invalid"
				}
				return hex.EncodeToString(b)
			}
		}
	}
	return h.Get("X-Checksum-Sha256")
}

func (p *page) download(link *html.Node, domains ...string) (File, error) {
	v, err := destination(p.base, attr(link, "href"), domains...)
	if err != nil {
		return File{}, err
	}
	if v.String() == p.base.String() {
		return File{}, errors.New("page links to itself instead of a download")
	}
	f := File{URL: v.String(), Name: attr(link, "download"), SHA256: attr(link, "data-sha256"), Size: -1}
	for n := range p.doc.Descendants() {
		if n.Type != html.ElementNode || n.Data != "meta" {
			continue
		}
		switch strings.ToLower(attr(n, "name")) {
		case "sha256", "sha-256":
			hash := attr(n, "content")
			if f.SHA256 != "" && !strings.EqualFold(hash, f.SHA256) {
				return File{}, errors.New("conflicting SHA-256 metadata")
			}
			f.SHA256 = hash
		}
	}
	return f, nil
}
