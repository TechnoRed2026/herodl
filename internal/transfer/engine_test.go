package transfer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSegmentsRetry(t *testing.T) {
	data := bytes.Repeat([]byte("HeroDL"), 1<<16)
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"one"`)
		w.Header().Set("X-Checksum-Sha256", fmt.Sprintf("%x", sha256.Sum256(data)))
		rng := r.Header.Get("Range")
		if rng != "bytes=0-0" {
			if r.Header.Get("If-Range") != `"one"` {
				t.Error("missing validator")
			}
			calls.Add(1)
			if rng == "bytes=0-98303" {
				w.Header().Set("Content-Range", "bytes 0-98303/393216")
				w.Header().Set("Content-Length", "98304")
				w.WriteHeader(206)
				w.Write(data[:1234])
				return
			}
		}
		http.ServeContent(w, r, "file", time.Time{}, bytes.NewReader(data))
	}))
	defer s.Close()
	r := Request{URL: s.URL, Path: filepath.Join(t.TempDir(), "file"), Segments: 4}
	if err := (Engine{}).Download(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(r.Path)
	if err != nil || !bytes.Equal(got, data) || calls.Load() != 5 {
		t.Fatal(err, calls.Load())
	}
	if err := (Engine{}).Download(t.Context(), r); err == nil {
		t.Fatal("overwrote destination")
	}
}

func TestResumeAfterRestart(t *testing.T) {
	data := bytes.Repeat([]byte("resume"), 20000)
	var restarted atomic.Bool
	var resumedRequests atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if restarted.Load() && r.Header.Get("Range") != "bytes=0-0" {
			resumedRequests.Add(1)
			if strings.HasPrefix(r.Header.Get("Range"), "bytes=0-") {
				t.Error("download restarted at 0")
			}
		}
		http.ServeContent(w, r, "file", time.Time{}, bytes.NewReader(data))
	}))
	defer s.Close()
	r := Request{URL: s.URL, Path: filepath.Join(t.TempDir(), "file"), Segments: 1}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	e := Engine{Report: func(p Progress) {
		if p.Done > 0 {
			cancel()
		}
	}}
	if err := e.Download(ctx, r); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	restarted.Store(true)
	r.Segments = 3
	if err := (Engine{}).Download(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	if resumedRequests.Load() != 3 {
		t.Fatal("new segment count not applied", resumedRequests.Load())
	}
	got, err := os.ReadFile(r.Path)
	if err != nil || !bytes.Equal(data, got) {
		t.Fatal("corrupt resume", err)
	}
}

func TestFallbackAndChecksum(t *testing.T) {
	for _, bad := range []bool{false, true} {
		var requests atomic.Int32
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if requests.Add(1) > 1 {
				t.Error("single-use link requested twice")
			}
			if bad {
				w.Header().Set("X-Checksum-Sha256", strings.Repeat("0", 64))
			}
			fmt.Fprint(w, "no ranges")
		}))
		r := Request{URL: s.URL, Path: filepath.Join(t.TempDir(), "file")}
		err := (Engine{}).Download(t.Context(), r)
		s.Close()
		if (err != nil) != bad {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(r.Path); bad && !os.IsNotExist(err) || !bad && string(got) != "no ranges" {
			t.Fatal("bad publication")
		}
	}
}

func TestFallbackRetriesFromZero(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "6")
		if calls.Add(1) == 1 {
			fmt.Fprint(w, "old")
			return
		}
		if r.Header.Get("Range") != "" {
			t.Error("fallback retry sent Range")
		}
		fmt.Fprint(w, "second")
	}))
	defer s.Close()
	r := Request{URL: s.URL, Path: filepath.Join(t.TempDir(), "retry")}
	if err := (Engine{}).Download(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(r.Path); err != nil || string(got) != "second" {
		t.Fatal(err, string(got))
	}
}

func TestQueuePersistsAndSchedules(t *testing.T) {
	dir := t.TempDir()
	var active, peak atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := active.Add(1)
		defer active.Add(-1)
		if n > peak.Load() {
			peak.Store(n)
		}
		time.Sleep(10 * time.Millisecond)
		fmt.Fprint(w, "ok")
	}))
	defer s.Close()
	path := filepath.Join(dir, "queue")
	opts := Options{Max: 1}
	q, err := Load(path, opts)
	if err != nil {
		t.Fatal(err)
	}
	var requests []Request
	for _, name := range []string{"a", "b", "c"} {
		requests = append(requests, Request{URL: s.URL, Path: filepath.Join(dir, name)})
	}
	if _, err := q.Add(requests); err != nil {
		t.Fatal(err)
	}
	if err := q.Action(3, "pause", ""); err != nil {
		t.Fatal(err)
	}
	if err := q.Close(); err != nil {
		t.Fatal(err)
	}
	q, err = Load(path, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	q.Start(opts)
	q.Wait()
	j := q.Jobs()
	if j[0].Status != "complete" || j[1].Status != "complete" || j[2].Status != "paused" || peak.Load() != 1 {
		t.Fatal(j, peak.Load())
	}
	if err := q.Action(1, "rename", "new"); err != nil {
		t.Fatal(err)
	}
	if err := q.Action(3, "cancel", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "new")); err != nil {
		t.Fatal(err)
	}
}
