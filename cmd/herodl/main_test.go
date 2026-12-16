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
		{"cdn.test/file2", []string{other}},
		{"//cdn.test/file2", []string{other}},
		{"cdn.test/info.txt", []string{"https://cdn.test/info.txt"}},
		{"//cdn.test/info.txt", []string{"https://cdn.test/info.txt"}},
		{"https://cdn.test/info.txt", []string{"https://cdn.test/info.txt"}},
		{"cdn.test/file2 cdn.test/info.txt", []string{other, "https://cdn.test/info.txt"}},
		{"<" + other + ">", []string{other}},
		{"\x1b[200~" + other + "\x1b[201~", []string{other}},
		{"[200~" + other + "[201~", []string{other}},
		{"https://example.test/a?next=https://cdn.test/file", []string{"https://example.test/a?next=https://cdn.test/file"}},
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

func TestNoImplicitHostForNonLinks(t *testing.T) {
	for _, raw := range []string{"mkv", "film.mkv", "relative/path", "../file", "./example.org/file",
		"ftp://example.org/file", "file:///example.org/file", "user@example.org/path",
		"user:secret@example.org/file", "https:///file", "not..valid/file", `C:\downloads\film.mkv`} {
		if got := sourceURL(raw); got != raw {
			t.Errorf("%q changed to %q", raw, got)
		}
	}
}

func TestDottedDirectoryList(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("local.test", 0700); err != nil {
		t.Fatal(err)
	}
	const link = "https://example.test/download"
	if err := os.WriteFile("local.test/list.txt", []byte(link), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := sources([]string{"local.test/list.txt"})
	if err != nil || !slices.Equal(got, []string{link}) {
		t.Fatal(got, err)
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
