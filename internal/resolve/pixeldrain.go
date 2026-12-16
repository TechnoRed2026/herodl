package resolve

import (
	"errors"
	"net/url"
	"strings"
)

type pixelItem struct {
	ID, Name, Availability string
	Size                   *int64
	HashSHA256             string `json:"hash_sha256"`
	Success                *bool
	CanDownload            *bool  `json:"can_download"`
	AbuseType              string `json:"abuse_type"`
}

func pixelDrain(s *session, u *url.URL) ([]File, error) {
	if strings.HasPrefix(u.Path, "/api/file/") || strings.HasPrefix(u.Path, "/api/filesystem/") {
		return direct(s, u)
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 || !idPattern.MatchString(parts[1]) {
		return nil, browser("expected a /u/ file, /l/ album or /d/ share")
	}
	api := "https://pixeldrain.com/api/"
	if within(u, "pixeldrain.net") {
		api = "https://pixeldrain.net/api/"
	}
	if parts[0] == "d" && parts[1] != "me" {
		target := api + "filesystem"
		for _, part := range parts[1:] {
			if !pixelPathPart(part) {
				return nil, errors.New("invalid filesystem path")
			}
			target += "/" + url.PathEscape(part)
		}
		var files []File
		if err := pixelStat(s, target, &files); err != nil {
			return nil, err
		}
		return files, nil
	}
	if len(parts) != 2 {
		return nil, errors.New("invalid share path")
	}
	var items []pixelItem
	switch parts[0] {
	case "u":
		var item pixelItem
		if err := s.json(api+"file/"+parts[1]+"/info", &item); err != nil {
			return nil, err
		}
		if item.ID != parts[1] {
			return nil, browser("file metadata unavailable or mismatched")
		}
		items = []pixelItem{item}
	case "l":
		var list struct {
			Files   []pixelItem
			Success *bool
		}
		if err := s.json(api+"list/"+parts[1], &list); err != nil {
			return nil, err
		}
		if list.Success != nil && !*list.Success {
			return nil, browser("album unavailable")
		}
		items = list.Files
	default:
		return nil, browser("unsupported Pixeldrain share")
	}
	if len(items) > maxFiles {
		return nil, errors.New("album too large")
	}
	var files []File
	for _, item := range items {
		if !idPattern.MatchString(item.ID) || (item.Success != nil && !*item.Success) ||
			(item.CanDownload != nil && !*item.CanDownload) || item.AbuseType != "" || item.Availability != "" {
			return nil, browser("file unavailable or download restricted")
		}
		size := int64(-1)
		if item.Size != nil {
			size = *item.Size
		}
		files = append(files, File{URL: api + "file/" + item.ID + "?download", Name: item.Name, Size: size, SHA256: item.HashSHA256})
	}
	return files, nil
}

type pixelNode struct {
	Name, Type string
	Size       *int64 `json:"file_size"`
	Hash       string `json:"sha256_sum"`
	AbuseType  string `json:"abuse_type"`
}

func pixelPathPart(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\\x00")
}

func pixelStat(s *session, target string, files *[]File) error {
	var stat struct {
		Path, Children []pixelNode
		Permissions    *struct{ Read bool }
	}
	if err := s.json(target+"?stat", &stat); err != nil {
		return err
	}
	if len(stat.Path) == 0 || (stat.Permissions != nil && !stat.Permissions.Read) {
		return browser("filesystem listing unavailable")
	}
	node := stat.Path[len(stat.Path)-1]
	if node.AbuseType != "" {
		return browser("restricted file or folder")
	}
	switch node.Type {
	case "file":
		return pixelFile(target, node, files)
	case "dir":
		for _, child := range stat.Children {
			if !pixelPathPart(child.Name) || child.AbuseType != "" {
				return browser("invalid or restricted folder entry")
			}
			link := target + "/" + url.PathEscape(child.Name)
			if child.Type == "dir" {
				if err := pixelStat(s, link, files); err != nil {
					return err
				}
			} else if err := pixelFile(link, child, files); err != nil {
				return err
			}
		}
		return nil
	default:
		return errors.New("invalid filesystem response")
	}
}

func pixelFile(target string, n pixelNode, files *[]File) error {
	if n.Type != "file" || len(*files) >= maxFiles {
		return browser("unsupported entry or directory too large")
	}
	size := int64(-1)
	if n.Size != nil {
		size = *n.Size
	}
	*files = append(*files, File{URL: target + "?attach", Name: n.Name, Size: size, SHA256: n.Hash})
	return nil
}
