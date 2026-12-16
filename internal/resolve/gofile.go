package resolve

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

type goItem struct {
	ID, Type, Name, Link, SHA256 string
	PasswordStatus               string
	Public                       *bool
	Size                         *int64
	Children                     map[string]goItem
	ChildrenCount                int
}

func goFileHandler(password string) func(*session, *url.URL) ([]File, error) {
	var digest string
	if password != "" {
		digest = fmt.Sprintf("%x", sha256.Sum256([]byte(password)))
	}
	return func(s *session, u *url.URL) ([]File, error) {
		if strings.HasPrefix(u.Path, "/download/") {
			return direct(s, u)
		}
		id := strings.TrimSuffix(strings.TrimPrefix(u.Path, "/d/"), "/")
		if !webHost(u, "gofile.io") || !strings.HasPrefix(u.Path, "/d/") || !idPattern.MatchString(id) {
			return nil, browser("expected a /d/ share or a direct GoFile link")
		}
		list := goListing{s: s, digest: digest, seen: make(map[string]bool)}
		if err := list.folder(id); err != nil {
			return nil, err
		}
		return list.files, nil
	}
}

type goListing struct {
	s      *session
	digest string
	seen   map[string]bool
	files  []File
}

func goAccess(status string) error {
	switch strings.ToLower(status) {
	case "", "ok", "passwordok", "nopassword", "passwordnotrequired":
		return nil
	case "error-passwordrequired", "error-passwordwrong", "error-wrongpassword", "error-password",
		"error-invalidpassword", "passwordrequired", "passwordwrong", "wrongpassword", "passwordko":
		return ErrPassword
	case "error-notfound":
		return errors.New("file or folder not found")
	case "error-token", "error-notpremium", "error-premiumrequired", "error-notauthorized", "error-unauthorized", "error-authtoken":
		return browser("GoFile API listing requires authorized access or Premium")
	default:
		return browser("public listing denied or unavailable")
	}
}

func (l *goListing) folder(id string) error {
	if !idPattern.MatchString(id) || l.seen[id] {
		return errors.New("invalid or cyclic folder listing")
	}
	l.seen[id] = true
	received := 0
	for page := 1; ; page++ {
		target := "https://api.gofile.io/contents/" + id
		q := url.Values{"page": {strconv.Itoa(page)}, "pageSize": {"100"}}
		if l.digest != "" {
			q.Set("password", l.digest)
		}
		target += "?" + q.Encode()
		var reply struct {
			Status   string
			Data     goItem
			Metadata struct{ Page, TotalPages int }
		}
		if err := l.s.json(target, &reply); err != nil {
			return err
		}
		if reply.Status == "" {
			return browser("missing API status")
		}
		if err := goAccess(reply.Status); err != nil {
			return err
		}
		if reply.Metadata.Page != 0 && reply.Metadata.Page != page {
			return browser("unexpected folder page")
		}
		received += len(reply.Data.Children)
		if err := l.visit(reply.Data, true); err != nil {
			return err
		}
		if page >= reply.Metadata.TotalPages {
			if reply.Data.ChildrenCount > received {
				return browser("incomplete folder listing")
			}
			return nil
		}
	}
}

func (l *goListing) visit(item goItem, loaded bool) error {
	if item.Public != nil && !*item.Public {
		return browser("private content")
	}
	if err := goAccess(item.PasswordStatus); err != nil {
		return err
	}
	switch item.Type {
	case "file":
		if len(l.files) >= maxFiles {
			return errors.New("folder too large; choose a smaller subfolder")
		}
		v, err := parseURL(item.Link)
		if err != nil || !trusted(v, "gofile.io") || !strings.HasPrefix(v.Path, "/download/") {
			return browser("missing or untrusted GoFile download URL")
		}
		size := int64(-1)
		if item.Size != nil {
			size = *item.Size
		}
		l.files = append(l.files, File{URL: v.String(), Name: item.Name, Size: size, SHA256: item.SHA256})
	case "folder":
		if !loaded && (item.Children == nil || item.ChildrenCount > len(item.Children)) {
			return l.folder(item.ID)
		}
		// Stable order matters when the user selects by number in the CLI.
		keys := make([]string, 0, len(item.Children))
		for k := range item.Children {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			a, b := item.Children[keys[i]].Name, item.Children[keys[j]].Name
			if a == b {
				return keys[i] < keys[j]
			}
			return a < b
		})
		for _, k := range keys {
			child := item.Children[k]
			if child.ID == "" {
				child.ID = k
			}
			if err := l.visit(child, false); err != nil {
				return err
			}
		}
	default:
		return browser("unsupported API response")
	}
	return nil
}
