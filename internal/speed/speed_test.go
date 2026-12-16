package speed

import (
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestOokla(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var gets, posts atomic.Int32
		pings := 0
		client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() == directory {
				return reply(200, nearby)
			}
			if r.URL.Scheme != "https" || r.URL.Host != "other.example.com" ||
				r.URL.Query().Get("x") == "" || r.Header.Get("Accept-Encoding") != "identity" {
				t.Errorf("unexpected request %v", r.URL)
			}
			switch r.Method + " " + r.URL.Path {
			case "GET /speedtest/latency.txt":
				time.Sleep([]time.Duration{900, 10, 20, 30, 40}[pings] * time.Millisecond)
				pings++
				return reply(200, "test=test\n")
			case "GET /speedtest/random2000x2000.jpg":
				gets.Add(1)
				time.Sleep(60 * time.Millisecond)
				return reply(200, strings.Repeat("x", 8192))
			case "POST /speedtest/upload.php":
				posts.Add(1)
				defer r.Body.Close()
				var prefix [9]byte
				_, err := io.ReadFull(r.Body, prefix[:])
				if err != nil || string(prefix[:]) != "content1=" {
					t.Errorf("bad upload prefix %q: %v", prefix, err)
				}
				n, err := io.Copy(io.Discard, r.Body)
				if err != nil || n+9 != r.ContentLength || n > upSize {
					t.Errorf("wrong upload size %d: %v", n, err)
				}
				time.Sleep(25 * time.Millisecond)
				return reply(200, "ok")
			default:
				t.Errorf("unexpected request %s %v", r.Method, r.URL)
				return reply(400, "")
			}
		})}
		var updates []Progress
		result, err := Run(t.Context(), client, "42", func(p Progress) {
			updates = append(updates, p)
		})
		if err != nil {
			t.Fatal(err)
		}
		if pings != 5 || gets.Load() != 8 || posts.Load() != 16 {
			t.Errorf("requests: %d pings, %d downloads, %d uploads", pings, gets.Load(), posts.Load())
		}
		if result.Ping != 25 || result.Jitter != 10 || result.Server != "Second" ||
			!strings.Contains(result.Backend, "Ookla") || result.Time.IsZero() {
			t.Errorf("result: %+v", result)
		}
		const down, up = 8 * 8192, 2 * (64<<10 + 7*upSize)
		// Two simultaneous streams, not two consecutive time intervals.
		if math.Abs(result.Down-down*8/0.24/1e6) > 1e-6 || math.Abs(result.Up-up*8/0.2/1e6) > 1e-6 {
			t.Errorf("wrong Mbps: %+v", result)
		}
		var last Progress
		var liveDown, liveUp bool
		for _, p := range updates {
			if p.Down < last.Down || p.Up < last.Up {
				t.Fatalf("progress decreased: %+v -> %+v", last, p)
			}
			liveDown = liveDown || (p.Stage == "download" && p.Down > 0 && p.Down < down)
			liveUp = liveUp || (p.Stage == "upload" && p.Up > 0 && p.Up < up)
			last = p
		}
		if !liveDown || !liveUp || last != (Progress{"done", down, up}) {
			t.Errorf("progress: %+v", updates)
		}
	})
}

func TestCloudflare(t *testing.T) {
	for _, id := range []string{"cloudflare", ""} {
		t.Run("id="+id, func(t *testing.T) {
			var fallback bool
			client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
				if id == "" && r.URL.String() == directory {
					return reply(200, nearby)
				}
				if id == "" && r.URL.Host == "near.example.com:8080" {
					if r.URL.Path == "/speedtest/latency.txt" {
						return reply(200, "test=test")
					}
					if r.Method == "GET" {
						return reply(200, "1234")
					}
					r.Body.Close()
					return reply(503, "")
				}
				if r.URL.Host != "speed.cloudflare.com" || r.URL.Scheme != "https" {
					t.Errorf("wrong fallback target %q", r.URL)
					return reply(400, "")
				}
				switch {
				case r.Method == "GET" && r.URL.Path == "/__down":
					switch r.URL.Query().Get("bytes") {
					case "0":
						return reply(200, "")
					case "8388608":
						return reply(200, "1234567890")
					}
				case r.Method == "POST" && r.URL.Path == "/__up":
					io.Copy(io.Discard, r.Body)
					r.Body.Close()
					return reply(200, "")
				}
				t.Errorf("wrong Cloudflare request %v", r.URL)
				return reply(400, "")
			})}
			var last Progress
			result, err := Run(t.Context(), client, id, func(p Progress) {
				last = p
				fallback = fallback || p.Stage == "fallback"
			})
			if err != nil || result.Server != "Cloudflare" || result.Down <= 0 || result.Up <= 0 {
				t.Fatalf("Cloudflare: %+v, %v", result, err)
			}
			if (id == "") != fallback || last.Down != map[string]int64{"": 112, "cloudflare": 80}[id] {
				t.Errorf("fallback=%v, progress=%+v", fallback, last)
			}
		})
	}
}

func TestCancelStreams(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var active atomic.Int32
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() == directory {
			return reply(200, nearby)
		}
		if r.URL.Path == "/speedtest/latency.txt" {
			return reply(200, "test=test")
		}
		if active.Add(1) == 2 {
			cancel()
		}
		defer active.Add(-1)
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	_, err := Run(ctx, client, "", nil)
	if !errors.Is(err, context.Canceled) || active.Load() != 0 {
		t.Errorf("cancel: err=%v active=%d", err, active.Load())
	}
}

func TestTimeoutAndEmptyDownload(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, stall := range []bool{false, true} {
			client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.String() == directory {
					return reply(200, nearby)
				}
				if r.URL.Path == "/speedtest/latency.txt" {
					return reply(200, "test=test")
				}
				if stall {
					<-r.Context().Done()
					return nil, r.Context().Err()
				}
				return reply(200, "")
			})}
			start := time.Now()
			_, err := Run(t.Context(), client, "7", nil)
			if err == nil || !strings.Contains(err.Error(), "download") || time.Since(start) > phaseLimit {
				t.Fatalf("stall=%v, elapsed=%v, err=%v", stall, time.Since(start), err)
			}
		}
	})
}

func TestUnacknowledgedUpload(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
			if r.Method == "GET" {
				time.Sleep(time.Millisecond)
				if r.URL.Query().Get("bytes") == "0" {
					return reply(200, "")
				}
				return reply(200, "test payload")
			}
			io.Copy(io.Discard, r.Body)
			r.Body.Close()
			<-r.Context().Done()
			return nil, r.Context().Err()
		})}
		var last Progress
		_, err := Run(t.Context(), client, "cloudflare", func(p Progress) { last = p })
		if err == nil || !strings.Contains(err.Error(), "no upload acknowledged") || last.Up == 0 {
			t.Errorf("unconfirmed upload: progress=%+v err=%v", last, err)
		}
	})
}
