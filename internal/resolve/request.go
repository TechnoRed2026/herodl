package resolve

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	maxMetadata = 4 << 20
	maxRequests = 64
	maxFiles    = 4096
)

// Each resolution has its own request budget, deadline and redirect policy.
// Retain the supplied transport (including proxies), never its cookie jar.
type session struct {
	ctx       context.Context
	client    http.Client
	remaining int
}

func newSession(ctx context.Context, c *http.Client) *session {
	client := *c
	client.Jar = nil
	if client.Timeout <= 0 || client.Timeout > 20*time.Second {
		client.Timeout = 20 * time.Second
	}
	return &session{ctx: ctx, client: client, remaining: maxRequests}
}

func (s *session) request(target string, form url.Values, redirects ...string) (*http.Response, error) {
	if err := s.ctx.Err(); err != nil {
		return nil, err
	}
	if s.remaining == 0 {
		return nil, browser("share exceeds the metadata request limit; try a smaller subfolder")
	}
	s.remaining--
	method := http.MethodGet
	var body io.Reader
	if form != nil {
		method, body = http.MethodPost, strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(s.ctx, method, target, body)
	if err != nil {
		return nil, errors.New("invalid metadata request")
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	c := s.client
	var blocked bool
	c.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= 5 || !trusted(next.URL, redirects...) || next.Method != http.MethodGet {
			blocked = true
			return http.ErrUseLastResponse
		}
		// Do not leak signed query parameters in Referer, even to a CDN.
		next.Header = make(http.Header)
		if s.client.CheckRedirect != nil {
			return s.client.CheckRedirect(next, via)
		}
		return nil
	}
	resp, err := c.Do(req)
	if err != nil {
		// *url.Error can contain a share key or a password digest.
		if s.ctx.Err() != nil {
			return nil, s.ctx.Err()
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("metadata request timed out: %w", context.DeadlineExceeded)
		}
		return nil, errors.New("metadata request failed; check connectivity and proxy settings")
	}
	if blocked || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		resp.Body.Close()
		switch {
		case blocked || resp.StatusCode == 401 || resp.StatusCode == 403 || resp.StatusCode == 451:
			return nil, browser("access restricted or sign-in required")
		case resp.StatusCode == 404 || resp.StatusCode == 410:
			return nil, errors.New("share not found or expired")
		case resp.StatusCode == 429:
			return nil, errors.New("download rate limited; try again later")
		default:
			return nil, fmt.Errorf("metadata request returned HTTP %d", resp.StatusCode)
		}
	}
	return resp, nil
}

func readMetadata(resp *http.Response) ([]byte, error) {
	defer resp.Body.Close()
	buf, err := io.ReadAll(io.LimitReader(resp.Body, maxMetadata+1))
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, context.Canceled
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, context.DeadlineExceeded
		}
		return nil, errors.New("incomplete metadata response")
	}
	if len(buf) > maxMetadata {
		return nil, browser("metadata response too large")
	}
	return buf, nil
}

func (s *session) json(target string, result any) error {
	resp, err := s.request(target, nil)
	if err != nil {
		return err
	}
	buf, err := readMetadata(resp)
	if err != nil {
		return err
	}
	if json.Unmarshal(buf, result) != nil {
		return browser("invalid API response or verification required")
	}
	return nil
}
