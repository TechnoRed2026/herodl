package setup

import (
	"archive/zip"
	"bufio"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (fn transport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func mockClient(t *testing.T, files map[string]string) *http.Client {
	t.Helper()
	return &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		if _, ok := req.Context().Deadline(); !ok {
			t.Error("no deadline", req.URL)
		}
		if strings.HasSuffix(req.URL.Path, "/commits/main") && req.Header.Get("Accept") != "application/vnd.github.sha" {
			t.Error("expected commit SHA")
		}
		body, ok := files[req.URL.String()]
		if !ok {
			t.Fatalf("unexpected request %s", req.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body))}, nil
	})}
}

func zipData(t *testing.T, files map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for name, data := range files {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, data); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func sum(data string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(data))) }

func TestCheck(t *testing.T) {
	commit := apiBase + repo + "/commits/main"
	releases := apiBase + repo + "/releases/latest"
	files := map[string]string{commit: strings.Repeat("a", 40), releases: `{"tag_name":"v1.10.0"}`}
	client := mockClient(t, files)
	for _, tt := range []struct{ version, build, want string }{
		{"0.1.0", "dev", "development"},
		{"0.1.0", "source-aaaaaaa", "up to date"},
		{"0.1.0", "20261212-1200-bbbbbbb", "update available"},
		{"1.9.9", "release-abcdef0", "update available"},
		{"1.10.0", "release-abcdef0", "up to date"},
		{"2.0.0", "release-abcdef0", "up to date"},
	} {
		if got := Check(client, tt.version, tt.build); got != tt.want {
			t.Errorf("%+v got %q", tt, got)
		}
	}
	files[commit], files[releases] = "not a sha", `{"tag_name":"../untrusted"}`
	for _, build := range []string{"release-1234567", "source-1234567"} {
		if Check(client, "1.0.0", build) != "offline" {
			t.Fatal("bad response was not rejected")
		}
	}
}

func TestChecksumExactAsset(t *testing.T) {
	valid := sum("archive") + "  " + archiveName()
	for _, input := range []string{"", valid + ".other", valid + "\n" + valid, "broken  " + archiveName()} {
		if _, err := checksum(input, archiveName()); err == nil {
			t.Fatal("accepted invalid checksums", input)
		}
	}
	if got, err := checksum(valid+"\r\n", archiveName()); err != nil || got != sum("archive") {
		t.Fatal(got, err)
	}
}

func TestFlags(t *testing.T) {
	for _, args := range [][]string{{"--bogus"}, {"--source", "--release"}, {"--tag", "../v1"}, {"--dir"}, {"stray"}} {
		if _, err := parseOptions("install", args); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
	t.Setenv("HERODL_REPO", "https://user@example.com/invalid")
	if _, err := origin(); err == nil {
		t.Fatal("accepted embedded credentials")
	}
}

func TestConfirm(t *testing.T) {
	for input, want := range map[string]bool{"\nstray\ny\n": true, "yes\n": false, "Y\nn\n": false, "n\ny\n": false, "\x1b\ny\n": false, "": false} {
		if got := confirm(bufio.NewScanner(strings.NewReader(input))); got != want {
			t.Errorf("%q: %v", input, got)
		}
	}
}

func TestFontNames(t *testing.T) {
	got := installed([]string{"JetBrainsMono NF Regular (TrueType)", "CaskaydiaCoveNerdFont-Regular.ttf", "FiraCode-Regular.ttf"})
	if len(got) != len(catalog) || !got["JetBrainsMono Nerd Font"] || !got["CaskaydiaCove Nerd Font"] || got["FiraCode Nerd Font"] {
		t.Fatal(got)
	}
	for _, name := range []string{"JetBrains Mono", "JetBrainsMono Nerd Font", "JetBrainsMono NF"} {
		if f, err := lookup(name); err != nil || f != catalog[0] {
			t.Fatal(name, err)
		}
	}
}

func TestFontArchive(t *testing.T) {
	root := t.TempDir()
	dst := filepath.Join(root, "fonts")
	archive := filepath.Join(root, "test.zip")
	regular := "JetBrainsMonoNerdFont-Regular.ttf"
	z := zipData(t, map[string]string{
		"fonts/" + regular:                      "data",
		"../JetBrainsMonoNerdFont-Bold.ttf":     "traversal",
		"JetBrainsMonoNerdFontMono-Regular.ttf": "variant",
		"HackNerdFont-Regular.ttf":              "other family",
		"JetBrainsMonoNerdFont-Run.exe":         "not a font",
	})
	if err := os.WriteFile(archive, []byte(z), 0600); err != nil {
		t.Fatal(err)
	}
	files, err := extractFonts(archive, dst, catalog[0])
	if err != nil || len(files) != 1 || files[0] != filepath.Join(dst, regular) {
		t.Fatal(files, err)
	}
	if err := os.WriteFile(files[0], []byte("existing"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := extractFonts(archive, dst, catalog[0]); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(files[0]); err != nil || string(data) != "existing" {
		t.Fatal("existing font overwritten")
	}
}
