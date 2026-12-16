package speed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
)

const directory = "https://www.speedtest.net/api/js/servers?engine=js&https_functional=true&limit=20"

// Server is a nearby Ookla server. Only ID is accepted as a selection by Run.
type Server struct {
	ID, Name string
	base     string
}

var (
	serverIDPattern = regexp.MustCompile(`^[1-9][0-9]{0,9}$`)
	dnsName         = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
)

// Preserve the caller's transport (including proxy and TLS configuration)
// without carrying cookies or following redirects to unlisted hosts.
func testClient(c *http.Client) *http.Client {
	if c == nil {
		c = http.DefaultClient
	}
	return &http.Client{
		Transport: c.Transport,
		Timeout:   c.Timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func serverBase(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil ||
		u.RawQuery != "" || u.Fragment != "" || u.RawPath != "" ||
		(u.Path != "/speedtest/upload.php" && u.Path != "/upload.php") {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if len(host) > 253 || !dnsName.MatchString(host) || net.ParseIP(host) != nil ||
		strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".home.arpa") {
		return ""
	}
	switch u.Port() {
	case "", "443", "8080", "8443":
	default:
		return ""
	}
	// HTTPS-capable entries sometimes advertise an HTTP upload URL.
	return "https://" + u.Host + strings.TrimSuffix(u.Path, "upload.php")
}

// Servers returns usable HTTPS endpoints in the directory's proximity order.
func Servers(ctx context.Context, client *http.Client) ([]Server, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, directory, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := testClient(client).Do(req)
	if err != nil {
		return nil, fmt.Errorf("Ookla directory: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Ookla directory: HTTP %d", resp.StatusCode)
	}
	const maxDirectory = 256 << 10
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxDirectory+1))
	if err != nil {
		return nil, fmt.Errorf("Ookla directory: %w", err)
	}
	if len(data) > maxDirectory {
		return nil, errors.New("Ookla directory too large")
	}
	var entries []struct {
		ID                       json.RawMessage
		Name, Sponsor, URL, Host string
	}
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("Ookla directory: %w", err)
	}
	var servers []Server
	seen := make(map[string]bool)
	for _, entry := range entries {
		// Directory responses have used both quoted and numeric IDs.
		id := strings.Trim(string(entry.ID), `"`)
		base := serverBase(entry.URL)
		// The legacy URL may name an HTTP-only alias. The directory's host
		// field names the TLS endpoint covered by the server certificate.
		if entry.Host != "" && base != "" {
			u, _ := url.Parse(base)
			if strings.ContainsAny(entry.Host, "/@?#\\") {
				continue
			}
			base = serverBase("https://" + entry.Host + u.Path + "upload.php")
		}
		if !serverIDPattern.MatchString(id) || base == "" || seen[id] {
			continue
		}
		name := strings.TrimSpace(entry.Name)
		if sponsor := strings.TrimSpace(entry.Sponsor); sponsor != "" {
			if name != "" {
				name += " - "
			}
			name += sponsor
		}
		if name == "" || len(name) > 256 || strings.IndexFunc(name, unicode.IsControl) != -1 {
			continue
		}
		seen[id] = true
		servers = append(servers, Server{ID: id, Name: name, base: base})
		if len(servers) == 20 {
			break
		}
	}
	if len(servers) == 0 {
		return nil, errors.New("no compatible servers in the Ookla directory")
	}
	return servers, nil
}
