package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestDownloadDoublePaste(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HERODL_CONFIG", dir)
	const path = "/cdn/Series/S01/480p/Example.S01E01.480p.Dubbed.mkv"
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.RequestURI != path {
			t.Errorf("unexpected request path: %s", r.RequestURI)
		}
		w.Write([]byte("test"))
	}))
	defer s.Close()
	link := s.URL + path
	if err := run([]string{"get", "--dir", dir, link + link}); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, filepath.Base(path))); err != nil || string(data) != "test" {
		t.Fatal("download did not complete", err)
	}
}

func TestPastedSources(t *testing.T) {
	const signed = "https://cdn.test/file?next=https://cdn.test/file&sig=x%2By%3D"
	const other = "https://cdn.test/file2"
	for _, tt := range []struct {
		raw  string
		want []string
	}{
		{signed, []string{signed}},
		{signed + signed, []string{signed}},
		{"\ufeff\u200f" + signed + "\u200b\r\n\u2066" + other + "\u2069", []string{signed, other}},
		{"https://proxy.test/https://cdn.test/file", []string{"https://proxy.test/https://cdn.test/file"}},
		{other + " " + other, []string{other, other}},
	} {
		got, err := sources([]string{tt.raw})
		if err != nil || !slices.Equal(got, tt.want) {
			t.Errorf("sources(%q) = %q, %v; want %q", tt.raw, got, err, tt.want)
		}
	}
}

func TestCLIBatch(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HERODL_CONFIG", dir)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(r.URL.Path)) }))
	defer s.Close()
	input := filepath.Join(dir, "url list.txt")
	if err := os.WriteFile(input, []byte("# comment\n"+s.URL+"/one\n"+s.URL+"/two"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "--dir", dir, input}, {"pause", "1"}, {"run"}, {"resume", "1"}, {"list", "--json"}} {
		if err := run(args); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"one", "two"} {
		if b, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(b) != "/"+name {
			t.Fatal(name, err)
		}
	}
}

func TestProxySettings(t *testing.T) {
	t.Setenv("HERODL_CONFIG", t.TempDir())
	for _, args := range [][]string{{"proxy", "add", "work", "socks5://localhost:1080"}, {"proxy", "use", "work"}, {"proxy", "bypass", "localhost,*.lan"}} {
		if err := run(args); err != nil {
			t.Fatal(err)
		}
	}
	a := app{}
	if err := a.load(); err != nil || a.cfg.Proxy.Default != "work" || len(a.cfg.Proxy.NoProxy) != 2 {
		t.Fatal(err)
	}
	if err := run([]string{"proxy", "add", "bad", "http://user:example@localhost:9090"}); err == nil {
		t.Fatal("persisted inline password")
	}
}
