package resolve

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
)

var waitMessage = regexp.MustCompile(`(?i)(?:wait|attendre|patienter)\D{0,80}([0-9]+)\s*(minutes?|min|seconds?|secondes?|sec|s)\b`)

func fichier(s *session, u *url.URL) ([]File, error) {
	if !webHost(u, "1fichier.com") {
		return direct(s, u)
	}
	if strings.HasPrefix(u.Path, "/dir/") {
		p, err := s.page(u, nil, "1fichier.com")
		if err != nil {
			return nil, err
		}
		if p.file != nil {
			return []File{*p.file}, nil
		}
		return linkedFiles(s, p, "1fichier.com", func(v *url.URL) bool {
			return webHost(v, "1fichier.com") && v.Path == "/" && v.RawQuery != ""
		}, fichier)
	}
	if (u.Path != "/" && u.Path != "") || u.RawQuery == "" {
		return nil, browser("expected a 1fichier share")
	}
	var form url.Values
	var waited bool
	for {
		p, err := s.page(u, form, "1fichier.com")
		if err != nil {
			return nil, err
		}
		if p.file != nil {
			return []File{*p.file}, nil
		}
		message := text(p.doc)
		if match := waitMessage.FindStringSubmatch(message); match != nil {
			n, err := strconv.ParseUint(match[1], 10, 32)
			if err != nil {
				return nil, errors.New("invalid free download wait; try again later")
			}
			wait := time.Duration(n) * time.Second
			if strings.HasPrefix(strings.ToLower(match[2]), "min") {
				wait *= 60
			}
			if waited || wait > time.Minute {
				return nil, fmt.Errorf("free download limit; try again in %s", wait)
			}
			timer := time.NewTimer(wait)
			select {
			case <-s.ctx.Done():
				timer.Stop()
				return nil, s.ctx.Err()
			case <-timer.C:
			}
			waited = true
			continue
		}
		var freeForm *html.Node
		for n := range p.doc.Descendants() {
			if n.Type != html.ElementNode {
				continue
			}
			if n.Data == "a" && ((hasClass(n, "btn-orange") && hasClass(n, "ok")) || attr(n, "id") == "download") {
				f, err := p.download(n, "1fichier.com")
				if err != nil {
					return nil, err
				}
				if f.Name == "" {
					v, _ := url.Parse(f.URL)
					f.Name = path.Base(v.Path)
				}
				return []File{f}, nil
			}
			if n.Data == "form" && strings.EqualFold(attr(n, "method"), "post") && (attr(n, "id") == "f1" || attr(n, "id") == "download") {
				freeForm = n
			}
		}
		if form != nil || freeForm == nil {
			return nil, browser("no free download found; check for login, CAPTCHA, quota or a wait notice")
		}
		if action := attr(freeForm, "action"); action != "" {
			target, err := destination(p.base, action, "1fichier.com")
			if err != nil || target.String() != p.base.String() {
				return nil, browser("unsupported free download form")
			}
		}
		u, form = p.base, url.Values{}
		for n := range freeForm.Descendants() {
			if n.Type != html.ElementNode || n.Data != "input" || attr(n, "type") != "hidden" {
				continue
			}
			switch name := attr(n, "name"); name {
			case "token", "csrf", "csrf_token", "file":
				form.Set(name, attr(n, "value"))
			}
		}
	}
}
