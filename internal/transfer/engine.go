// Package transfer implements resumable, bounded HTTP downloads.
package transfer

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
	"herodl/internal/store"
)

type Request struct {
	URL, Path, SHA256, Proxy string
	Source, SourceName       string      `json:",omitempty"`
	Size                     int64       `json:",omitempty"`
	Headers                  http.Header `json:"-"`
	Segments                 int
	Limit                    int64
}

func (r Request) key() string {
	if r.Source != "" {
		return key(r.Source + "\x00" + r.SourceName)
	}
	return key(r.URL)
}

type Progress struct{ Done, Total, Delta int64 }
type Engine struct {
	Client *http.Client
	Global *rate.Limiter
	Report func(Progress)
}

func Limit(bytes int64) *rate.Limiter {
	if bytes <= 0 {
		return nil
	}
	return rate.NewLimiter(rate.Limit(bytes), int(min(32<<10, max(1, bytes/10))))
}

func (r Request) Validate() error {
	u, err := url.Parse(r.URL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("invalid download URL; expected a full HTTP(S) URL")
	}
	if u.User != nil {
		return errors.New("remove embedded credentials from the HTTP(S) URL")
	}
	if r.Segments < 0 || r.Segments > 32 || r.Limit < 0 {
		return errors.New("use 1-32 segments and a nonnegative byte limit")
	}
	if r.SHA256 != "" {
		if b, err := hex.DecodeString(r.SHA256); err != nil || len(b) != 32 {
			return errors.New("SHA-256 must be 64 hexadecimal characters")
		}
	}
	if r.Path == "" || !filepath.IsLocal(filepath.Base(r.Path)) {
		return errors.New("invalid destination")
	}
	return nil
}

type span struct{ Start, Next, End int64 } // half-open
type state struct {
	Key, Validator, Digest string
	Size                   int64
	Ranges                 bool
	Parts                  []span
}

func (s state) valid(want state, length int64) bool {
	if !s.Ranges || !want.Ranges || s.Size != length || s.Size != want.Size || s.Key != want.Key || s.Validator != want.Validator || s.Digest != want.Digest || len(s.Parts) > 32 {
		return false
	}
	var next int64
	for _, p := range s.Parts {
		if p.Start != next || p.Next < p.Start || p.Next > p.End || p.Start >= p.End {
			return false
		}
		next = p.End
	}
	return next == s.Size
}

// Split only missing bytes. Each span retains the prefix already on disk.
func (s *state) splitRemaining(segments int) {
	active := 0
	for _, p := range s.Parts {
		if p.Next < p.End {
			active++
		}
	}
	for active < segments && len(s.Parts) < 32 {
		largest := 0
		for i, p := range s.Parts {
			if p.End-p.Next > s.Parts[largest].End-s.Parts[largest].Next {
				largest = i
			}
		}
		p := &s.Parts[largest]
		if p.End-p.Next < 2 {
			break
		}
		end := p.End
		p.End = p.Next + (end-p.Next)/2
		tail := span{p.End, p.End, end}
		s.Parts = append(s.Parts, span{})
		copy(s.Parts[largest+2:], s.Parts[largest+1:])
		s.Parts[largest+1] = tail
		active++
	}
}

func Partial(path string) string {
	return filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".herodl.part")
}

func retry(ctx context.Context, call func() error) error {
	var err error
	for i := 0; i < 5; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After((200 * time.Millisecond) << (i - 1)):
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err = call()
		if err == nil {
			return nil
		}
		var stop permanent
		if errors.As(err, &stop) {
			return stop.error
		}
	}
	return err
}

type permanent struct{ error }

func (e Engine) get(ctx context.Context, r Request, bytes, validator string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", r.URL, nil)
	if err != nil {
		return nil, permanent{err}
	}
	for k, v := range r.Headers {
		req.Header[k] = v
	}
	req.Header.Set("Accept-Encoding", "identity")
	if bytes != "" {
		req.Header.Set("Range", "bytes="+bytes)
	}
	if validator != "" {
		req.Header.Set("If-Range", validator)
	}
	res, err := e.Client.Do(req)
	if err != nil {
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err
		}
		return nil, err
	}
	if res.StatusCode >= 400 && res.StatusCode != 416 {
		res.Body.Close()
		err = fmt.Errorf("HTTP %s", res.Status)
		if res.StatusCode < 500 && res.StatusCode != 429 && res.StatusCode != 408 {
			return nil, permanent{err}
		}
		return nil, err
	}
	return res, nil
}

func checksum(h http.Header, whole bool) string {
	if x := h.Get("X-Checksum-Sha256"); x != "" {
		return x
	}
	names := []string{"Repr-Digest", "Digest"}
	if whole {
		names = append(names, "Content-Digest")
	}
	for _, name := range names {
		for _, v := range strings.Split(h.Get(name), ",") {
			k, x, _ := strings.Cut(strings.TrimSpace(v), "=")
			if strings.EqualFold(k, "sha-256") {
				if b, err := base64.StdEncoding.DecodeString(strings.Trim(x, `:" `)); err == nil && len(b) == 32 {
					return hex.EncodeToString(b)
				}
			}
		}
	}
	return ""
}

func validator(h http.Header) string {
	if tag := h.Get("ETag"); strings.HasPrefix(tag, `"`) {
		return tag
	}
	return h.Get("Last-Modified")
}

func key(raw string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(raw))) }

type fullResponse struct {
	*http.Response
	cancel context.CancelFunc
}

func (e Engine) probe(ctx context.Context, r Request) (state, *fullResponse, error) {
	s := state{Key: r.key(), Digest: r.SHA256, Size: -1}
	var full *fullResponse
	err := retry(ctx, func() error {
		attempt, cancel := context.WithCancel(ctx)
		timer := time.AfterFunc(25*time.Second, cancel)
		res, err := e.get(attempt, r, "0-0", "")
		timer.Stop()
		if err != nil {
			cancel()
			return err
		}
		defer func() {
			if full == nil {
				res.Body.Close()
				cancel()
			}
		}()
		if r.Source != "" && strings.HasPrefix(strings.ToLower(res.Header.Get("Content-Type")), "text/html") && !strings.HasSuffix(strings.ToLower(r.SourceName), ".html") {
			return permanent{errors.New("host returned a web page; open the share in a browser and paste the direct link")}
		}
		switch res.StatusCode {
		case 206:
			size, err := strconv.ParseInt(strings.TrimPrefix(res.Header.Get("Content-Range"), "bytes 0-0/"), 10, 64)
			if err != nil || size <= 0 || res.Header.Get("Content-Range") != fmt.Sprintf("bytes 0-0/%d", size) {
				return permanent{errors.New("invalid range probe")}
			}
			s.Size, s.Ranges = size, true
		case 200:
			s.Size = res.ContentLength
		case 416: // a zero length object, or Range not supported
		default:
			return permanent{fmt.Errorf("unexpected response: %s", res.Status)}
		}
		s.Validator = validator(res.Header)
		if r.Size > 0 && s.Size >= 0 && r.Size != s.Size {
			return permanent{errors.New("file size differs from listing; reopen the share")}
		}
		if s.Digest == "" {
			s.Digest = checksum(res.Header, res.StatusCode == 200)
		}
		// A server ignoring Range already sent the whole file. A second
		// request could consume a one-time URL or start a second transfer.
		if res.StatusCode == http.StatusOK {
			full = &fullResponse{res, cancel}
		}
		return nil
	})
	return s, full, err
}

func (e Engine) Download(ctx context.Context, r Request) error {
	if err := r.Validate(); err != nil {
		return err
	}
	if e.Client == nil {
		e.Client = http.DefaultClient
	}
	if e.Report == nil {
		e.Report = func(Progress) {}
	}
	if r.Segments == 0 {
		r.Segments = 8
	}
	if _, err := os.Lstat(r.Path); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("destination exists or inaccessible: %s", r.Path)
	}
	if err := os.MkdirAll(filepath.Dir(r.Path), 0755); err != nil {
		return err
	}
	s, full, err := e.probe(ctx, r)
	if err != nil {
		return err
	}
	if full != nil {
		defer full.cancel()
		defer full.Body.Close()
	}
	part := Partial(r.Path)
	side := part + ".json"
	var prev state
	if err := store.Read(side, &prev); err != nil {
		return fmt.Errorf("resume state: %w", err)
	}
	flags := os.O_CREATE | os.O_EXCL | os.O_RDWR
	if st, err := os.Lstat(part); err == nil {
		if !st.Mode().IsRegular() || prev.Key != s.Key {
			return errors.New("unrelated partial file at destination")
		}
		flags = os.O_RDWR
		if prev.valid(s, st.Size()) {
			s = prev
			s.splitRemaining(r.Segments)
		}
	}
	if len(s.Parts) == 0 {
		if s.Ranges {
			step := (s.Size-1)/int64(r.Segments) + 1
			for i := int64(0); i < s.Size; {
				end := i + min(s.Size-i, step)
				s.Parts = append(s.Parts, span{i, i, end})
				i = end
			}
		} else {
			s.Parts = []span{{End: s.Size}}
		}
	}
	f, err := os.OpenFile(part, flags, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err = f.Truncate(max(0, s.Size)); err != nil {
		return err
	}
	if err = store.Write(side, s); err != nil {
		return err
	}
	if err = e.run(ctx, r, &s, f, side, full); err != nil {
		return err
	}
	if s.Digest != "" {
		hash := sha256.New()
		if _, err = io.Copy(hash, contextReader{ctx, f}); err != nil {
			return err
		}
		if !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), s.Digest) {
			f.Close()
			os.Remove(part)
			os.Remove(side)
			return errors.New("SHA-256 mismatch; discarded invalid download")
		}
	}
	if err = f.Close(); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// Link publishes atomically without replacing a file created during download.
	if err = os.Link(part, r.Path); err != nil {
		if _, check := os.Lstat(r.Path); !errors.Is(check, os.ErrNotExist) {
			return err
		}
		if err = os.Rename(part, r.Path); err != nil {
			return err
		}
	} else {
		os.Remove(part)
	}
	return os.Remove(side)
}

type contextReader struct {
	context.Context
	io.Reader
}

func (r contextReader) Read(b []byte) (int, error) {
	if err := r.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(b)
}

func (e Engine) run(parent context.Context, r Request, s *state, f *os.File, side string, full *fullResponse) error {
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	local := Limit(r.Limit)
	var mu sync.Mutex
	var wg sync.WaitGroup
	var done int64
	for _, p := range s.Parts {
		done += p.Next - p.Start
	}
	e.Report(Progress{done, s.Size, 0})
	save := func() error {
		mu.Lock()
		snapshot := *s
		snapshot.Parts = append([]span(nil), s.Parts...)
		mu.Unlock()
		if err := f.Sync(); err != nil {
			return err
		}
		return store.Write(side, snapshot)
	}
	stop := make(chan struct{})
	saved := make(chan struct{})
	go func() {
		defer close(saved)
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				if err := save(); err != nil {
					cancel(err)
					return
				}
			}
		}
	}()
	slots := make(chan struct{}, r.Segments)
	for i := range s.Parts {
		p := &s.Parts[i]
		if s.Ranges && p.End == p.Next {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-ctx.Done():
				return
			}
			first := full
			err := retry(ctx, func() error {
				attempt, abort := context.WithCancel(ctx)
				defer abort()
				timer := time.AfterFunc(45*time.Second, abort)
				defer timer.Stop()
				var rng, tag string
				if s.Ranges {
					rng = fmt.Sprintf("%d-%d", p.Next, p.End-1)
					tag = s.Validator
				} else {
					mu.Lock()
					done, p.Next = 0, 0
					mu.Unlock()
					if err := f.Truncate(0); err != nil {
						return permanent{err}
					}
				}
				var res *http.Response
				if first != nil {
					res = first.Response
					context.AfterFunc(attempt, first.cancel)
					first = nil
				} else {
					var err error
					res, err = e.get(attempt, r, rng, tag)
					if err != nil {
						return err
					}
					defer res.Body.Close()
				}
				if s.Ranges {
					if res.StatusCode != 206 || res.Header.Get("Content-Range") != fmt.Sprintf("bytes %s/%d", rng, s.Size) || (tag != "" && validator(res.Header) != "" && validator(res.Header) != tag) {
						return permanent{errors.New("file or byte range changed; retry to recheck the source")}
					}
				} else if res.StatusCode != 200 {
					return permanent{fmt.Errorf("expected a full download, got %s", res.Status)}
				}
				buf := make([]byte, 32<<10)
				for {
					chunk := len(buf)
					for _, l := range []*rate.Limiter{local, e.Global} {
						if l != nil {
							chunk = min(chunk, l.Burst())
						}
					}
					timer.Reset(45 * time.Second)
					n, readErr := res.Body.Read(buf[:chunk])
					timer.Stop()
					if n > 0 {
						if p.End >= 0 && int64(n) > p.End-p.Next {
							return permanent{errors.New("server exceeded expected length")}
						}
						for _, l := range []*rate.Limiter{local, e.Global} {
							if l != nil {
								for left := n; left > 0; {
									step := min(left, l.Burst())
									if err := l.WaitN(ctx, step); err != nil {
										if l.Burst() < step {
											continue
										}
										return err
									}
									left -= step
								}
							}
						}
						if ctx.Err() != nil {
							return ctx.Err()
						}
						if _, err := f.WriteAt(buf[:n], p.Next); err != nil {
							return permanent{err}
						}
						mu.Lock()
						p.Next += int64(n)
						done += int64(n)
						e.Report(Progress{done, s.Size, int64(n)})
						mu.Unlock()
					}
					if readErr != nil {
						if p.End >= 0 && p.Next == p.End {
							return nil
						}
						if readErr == io.EOF {
							if p.End < 0 {
								return nil
							}
							return io.ErrUnexpectedEOF
						}
						return readErr
					}
				}
			})
			if err != nil {
				cancel(err)
			}
		}()
	}
	wg.Wait()
	close(stop)
	<-saved
	if err := save(); err != nil {
		return err
	}
	return context.Cause(ctx)
}
