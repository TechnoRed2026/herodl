// Package speed measures HTTP payload throughput using the legacy Ookla
// protocol or Cloudflare's public speed test.
package speed

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

type Progress struct {
	Stage    string
	Down, Up int64 // Cumulative transfer payload bytes, including any earlier attempt.
}

type Result struct {
	Time         time.Time
	Server       string
	Backend      string
	Ping, Jitter float64 // Milliseconds.
	Down, Up     float64 // Decimal Mbps.
}

const (
	streams      = 2
	phaseLimit   = 4 * time.Second
	downSize     = 8 << 20
	upSize       = 1 << 20
	cloudflareID = "cloudflare"
)

type measurement struct {
	client   *http.Client
	progress func(Progress)
	down, up atomic.Int64
	uploadOK atomic.Bool
}

func (m *measurement) report(stage string) {
	if m.progress != nil {
		m.progress(Progress{stage, m.down.Load(), m.up.Load()})
	}
}

// Run accepts a directory ID, "cloudflare", or "" for nearest with Cloudflare
// fallback. Progress is synchronous and serialized; callbacks should return quickly.
func Run(ctx context.Context, client *http.Client, serverID string, progress func(Progress)) (Result, error) {
	if serverID != "" && serverID != cloudflareID && !serverIDPattern.MatchString(serverID) {
		return Result{}, errors.New("expected an Ookla server ID or cloudflare")
	}
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	m := measurement{client: testClient(client), progress: progress}
	var firstErr error
	if serverID != cloudflareID {
		m.report("servers")
		servers, err := Servers(ctx, client)
		if err == nil {
			err = fmt.Errorf("server %q is not in the nearby Ookla directory", serverID)
			for _, s := range servers {
				if serverID == "" || s.ID == serverID {
					var r Result
					r, err = m.measure(ctx, s)
					if err == nil {
						return r, nil
					}
					break
				}
			}
		}
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		if serverID != "" {
			return Result{}, err
		}
		firstErr = err
		m.report("fallback")
	}
	cf := Server{ID: cloudflareID, Name: "Cloudflare", base: "https://speed.cloudflare.com/"}
	r, err := m.measure(ctx, cf)
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	if err != nil {
		return Result{}, errors.Join(firstErr, err)
	}
	return r, nil
}

func (m *measurement) measure(ctx context.Context, s Server) (Result, error) {
	r := Result{Server: s.Name, Backend: "Ookla (built-in HTTP)"}
	if s.ID == cloudflareID {
		r.Backend = "Cloudflare (built-in HTTP)"
	}
	m.report("ping")
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	ping, jitter, err := m.latency(pingCtx, s)
	cancel()
	if err != nil {
		return Result{}, fmt.Errorf("%s ping: %w", s.Name, err)
	}
	r.Ping, r.Jitter = ping, jitter
	r.Down, err = m.transfer(ctx, s, false)
	if err != nil {
		return Result{}, fmt.Errorf("%s download: %w", s.Name, err)
	}
	r.Up, err = m.transfer(ctx, s, true)
	if err != nil {
		return Result{}, fmt.Errorf("%s upload: %w", s.Name, err)
	}
	r.Time = time.Now().UTC()
	m.report("done")
	return r, nil
}

func (m *measurement) request(ctx context.Context, s Server, path string, payload []byte) (*http.Response, error) {
	method, sep := http.MethodGet, "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	uri := s.base + path + sep + "x=" + strconv.FormatInt(time.Now().UnixNano(), 10)
	var body io.Reader
	if payload != nil {
		method = http.MethodPost
		body = io.TeeReader(bytes.NewReader(payload), counter{&m.up})
	}
	req, err := http.NewRequestWithContext(ctx, method, uri, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Cache-Control", "no-store, no-cache")
	req.Header.Set("Accept-Encoding", "identity")
	if payload != nil {
		req.ContentLength = int64(len(payload))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := m.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if strings.HasPrefix(strings.ToLower(resp.Header.Get("Content-Type")), "text/html") ||
		(resp.Header.Get("Content-Encoding") != "" && resp.Header.Get("Content-Encoding") != "identity") {
		resp.Body.Close()
		return nil, errors.New("unexpected speed test response")
	}
	return resp, nil
}

func (m *measurement) latency(ctx context.Context, s Server) (float64, float64, error) {
	path := "latency.txt"
	if s.ID == cloudflareID {
		path = "__down?bytes=0"
	}
	// Discard the connection warm-up. Jitter is the mean absolute change
	// between consecutive HTTP round trips, not the standard deviation.
	const samples = 4
	var sum, delta, previous float64
	for i := 0; i <= samples; i++ {
		start := time.Now()
		resp, err := m.request(ctx, s, path, nil)
		if err != nil {
			return 0, 0, err
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 1025))
		resp.Body.Close()
		ms := float64(time.Since(start)) / float64(time.Millisecond)
		if err != nil {
			return 0, 0, err
		}
		if len(data) > 1024 || (s.ID != cloudflareID && !bytes.HasPrefix(data, []byte("test=test"))) {
			return 0, 0, errors.New("incompatible latency response")
		}
		if i > 0 {
			sum += ms
		}
		if i > 1 {
			delta += math.Abs(ms - previous)
		}
		previous = ms
	}
	return sum / samples, delta / (samples - 1), nil
}

type counter struct{ n *atomic.Int64 }

func (c counter) Write(p []byte) (int, error) {
	c.n.Add(int64(len(p)))
	return len(p), nil
}

func (m *measurement) transfer(ctx context.Context, s Server, upload bool) (float64, error) {
	stage, total := "download", &m.down
	var payload []byte
	if upload {
		stage, total = "upload", &m.up
		m.uploadOK.Store(false)
		payload = make([]byte, upSize)
		rand.Read(payload)
		for i, b := range payload {
			payload[i] = 'a' + b%26
		}
		copy(payload, "content1=")
	}
	m.report(stage)
	before := total.Load()
	phase, cancel := context.WithTimeout(ctx, phaseLimit)
	defer cancel()
	start := time.Now()
	finished := make(chan error, streams)
	for range streams {
		go func() {
			finished <- m.stream(phase, s, payload)
		}()
	}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	var failure error
	for pending := streams; pending > 0; {
		select {
		case <-ticker.C:
			m.report(stage)
		case err := <-finished:
			pending--
			if err != nil && phase.Err() == nil {
				failure = err
				cancel()
			}
		}
	}
	elapsed := time.Since(start)
	n := total.Load() - before
	m.report(stage)
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if failure != nil {
		return 0, failure
	}
	if n == 0 || elapsed <= 0 {
		return 0, errors.New("no payload transferred")
	}
	// A transport can buffer request bytes even when no data reaches the
	// server. Require a completed POST before using a partial last sample.
	if upload && !m.uploadOK.Load() {
		return 0, errors.New("no upload acknowledged by server")
	}
	return float64(n) * 8 / elapsed.Seconds() / 1e6, nil
}

func (m *measurement) stream(ctx context.Context, s Server, payload []byte) error {
	path, rounds := "random2000x2000.jpg", 4
	if s.ID == cloudflareID {
		path = "__down?bytes=" + strconv.Itoa(downSize)
	}
	if payload != nil {
		path, rounds = "upload.php", 8
		if s.ID == cloudflareID {
			path = "__up"
		}
	}
	for i := range rounds {
		if err := ctx.Err(); err != nil {
			return err
		}
		data := payload
		if i == 0 && data != nil {
			data = data[:64<<10]
		}
		resp, err := m.request(ctx, s, path, data)
		if err != nil {
			return err
		}
		if data == nil {
			var n int64
			n, err = io.Copy(counter{&m.down}, io.LimitReader(resp.Body, downSize))
			if n == 0 && err == nil {
				err = errors.New("empty download response")
			}
		} else {
			_, err = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			if err == nil {
				m.uploadOK.Store(true)
			}
		}
		resp.Body.Close()
		if err != nil {
			return err
		}
	}
	return nil
}
