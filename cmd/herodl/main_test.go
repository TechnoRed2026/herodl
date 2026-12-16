package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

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
