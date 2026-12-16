package resolve

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
)

const abcHash = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"

type roundTrip func(*http.Request) (*http.Response, error)

func (fn roundTrip) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

type exchange struct {
	url, fixture, body string
	post               string
	header             http.Header
	status             int
}

func offline(t *testing.T, steps ...exchange) *http.Client {
	t.Helper()
	t.Cleanup(func() {
		if len(steps) != 0 {
			t.Errorf("%d missing requests; next is %s", len(steps), steps[0].url)
		}
	})
	return &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		if len(steps) == 0 {
			t.Fatalf("unexpected request %s %s", req.Method, req.URL)
		}
		step := steps[0]
		steps = steps[1:]
		if req.URL.String() != step.url {
			t.Fatalf("request to %s, expected %s", req.URL, step.url)
		}
		if _, ok := req.Context().Deadline(); !ok {
			t.Fatal("request without deadline")
		}
		for _, k := range []string{"Authorization", "Proxy-Authorization", "Cookie", "Referer"} {
			if req.Header.Get(k) != "" {
				t.Fatalf("unexpected %s header", k)
			}
		}
		if step.post != "" {
			if req.Method != "POST" || req.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
				t.Fatal("expected form POST")
			}
			data, err := io.ReadAll(req.Body)
			req.Body.Close()
			if err != nil || string(data) != step.post {
				t.Fatalf("post = %q, err = %v", data, err)
			}
		} else if req.Method != "GET" {
			t.Fatalf("unexpected method %s", req.Method)
		}
		if step.fixture != "" {
			data, err := os.ReadFile("testdata/" + step.fixture)
			if err != nil {
				t.Fatal(err)
			}
			step.body = string(data)
		}
		if step.header == nil {
			step.header = make(http.Header)
		}
		if step.status == 0 {
			step.status = http.StatusOK
		}
		return &http.Response{
			Request: req, StatusCode: step.status, Header: step.header,
			Body: io.NopCloser(strings.NewReader(step.body)), ContentLength: int64(len(step.body)),
		}, nil
	})}
}

func check(t *testing.T, r Resolver, raw string, want ...File) {
	t.Helper()
	if !r.Match(raw) {
		t.Fatal("no resolver matched")
	}
	got, err := r.Resolve(raw)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%s: got %#v, %v; want %#v", raw, got, err, want)
	}
}

func reject(t *testing.T, r Resolver, raw, reason string) {
	t.Helper()
	got, err := r.Resolve(raw)
	if got != nil || err == nil || !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(reason)) {
		t.Fatalf("got %#v, %v; expected error containing %q", got, err, reason)
	}
}

func TestDirect(t *testing.T) {
	r := New(t.Context(), offline(t), "")
	for _, tt := range []struct{ raw, name string }{
		{"https://example.test/a%20file.bin?sig=%2b%2F&x=2&x=1", "a file.bin"},
		{"http://127.0.0.1:8080/a%5Cb.txt", "b.txt"},
		{"https://example.test/CON.txt", "_CON.txt"},
		{"https://example.test/a%1Bb%3Fc.png", "ab_c.png"},
		{"https://example.test", ""},
		{"https://example.test/path/", ""},
		{"https://mediafire.com.bad.example/file/example", "example"},
		{"https://notgofile.io/d/test", "test"},
		{"https://files.catbox.moe/1.png", "1.png"},
		{"https://litter.catbox.moe/s.mp4", "s.mp4"},
		{"https://litterbox.catbox.moe/a.jpg", "a.jpg"},
		{"https://download11.mediafire.com/opaque/f.zip", "f.zip"},
		{"https://store12.gofile.io/download/web/a/one.png", "one.png"},
		{"https://pixeldrain.com/api/file/x?download", "x"},
		{"https://a-01.1fichier.com/t/file.7z", "file.7z"},
	} {
		check(t, r, tt.raw, File{URL: tt.raw, Name: tt.name, Size: -1})
	}
	check(t, r, " https://example.test/file#SHA256="+strings.ToUpper(abcHash)+" ",
		File{URL: "https://example.test/file", Name: "file", Size: -1, SHA256: abcHash})
	reject(t, r, "https://example.test/#sha256=x", "invalid sha-256")
	reject(t, r, "https://mega.nz/file/id#very-private", "encrypted")
	reject(t, r, "https://mega.co.nz/#!x", "encrypted")
}

func TestInvalidInput(t *testing.T) {
	r := New(t.Context(), offline(t), "")
	for _, input := range []string{"", "//example.test/file", "file:///etc/hosts", "javascript:void(0)", "http:///x",
		"https://u:secret@example.net", "https://example.test/\nHost:bad", "https://example.test/%xx", "http://:42",
		"https://mediafire.com\\@evil.example/", "http://gofile.io:abc/d/x"} {
		if r.Match(input) {
			t.Errorf("matched %q", input)
		}
		reject(t, r, input, "HTTP")
	}
	reject(t, r, "https://gofile.io:444/d/x", "port")
	reject(t, r, "https://gofile.io/d/..%2fother", "share")
	reject(t, r, "https://dropbox.com/scl/fi/id", "share")
	reject(t, r, "https://drive.google.com/open?id=../x", "file ID")
	reject(t, r, "https://pixeldrain.com/u/..", "expected")
	reject(t, r, "https://catbox.moe/", "album")
}

func TestURLDiagnostics(t *testing.T) {
	r := New(t.Context(), offline(t), "")
	for _, raw := range []string{"example.test/file", "https:///file", "https://example.test/%xx"} {
		_, err := r.Resolve(raw)
		if err == nil || strings.Contains(err.Error(), "credentials") {
			t.Errorf("misleading error for %q: %v", raw, err)
		}
	}
	_, err := r.Resolve("https://user:private@example.test/file")
	if err == nil || !strings.Contains(err.Error(), "credentials") || strings.Contains(err.Error(), "private") {
		t.Errorf("expected a redacted credentials error, got %v", err)
	}
}

func TestMetadataFailures(t *testing.T) {
	const target = "https://www.mediafire.com/file/id/name?key=private"
	for code, reason := range map[int]string{401: "sign-in", 403: "sign-in", 404: "not found", 410: "expired", 429: "rate limited", 503: "503"} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			c := offline(t, exchange{url: target, status: code})
			reject(t, New(t.Context(), c, ""), target, reason)
		})
	}
	t.Run("oversize", func(t *testing.T) {
		c := offline(t, exchange{url: target, body: strings.Repeat("x", maxMetadata+1)})
		reject(t, New(t.Context(), c, ""), target, "too large")
	})
	t.Run("canceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := New(ctx, offline(t), "").Resolve(target); !errors.Is(err, context.Canceled) {
			t.Fatalf("lost cancellation: %v", err)
		}
	})
	t.Run("redaction", func(t *testing.T) {
		c := &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
			return nil, fmt.Errorf("proxy password and private URL %s", req.URL)
		})}
		_, err := New(t.Context(), c, "private").Resolve("https://gofile.io/d/private")
		if err == nil || strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), "password") {
			t.Fatalf("unredacted error: %v", err)
		}
	})
}

func TestRedirectIsolation(t *testing.T) {
	const share = "https://www.mediafire.com/file/abc?secret=1"
	for _, bad := range []string{"https://mediafire.com.invalid/evil", "http://download1.mediafire.com/file",
		"https://user:pass@download1.mediafire.com/file", "https://download1.mediafire.com:9999/file"} {
		c := offline(t, exchange{url: share, status: 302, header: http.Header{"Location": {bad}}})
		reject(t, New(t.Context(), c, ""), share, "browser")
	}
	const other = "https://mediafire.com/file/abc"
	c := offline(t,
		exchange{url: share, status: 302, header: http.Header{"Location": {other}, "Set-Cookie": {"sid=example; Domain=mediafire.com"}}},
		exchange{url: other, fixture: "mediafire.html"},
	)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	c.Jar = jar
	u, _ := url.Parse(share)
	jar.SetCookies(u, []*http.Cookie{{Name: "auth", Value: "sensitive"}})
	checked := false
	c.CheckRedirect = func(*http.Request, []*http.Request) error {
		checked = true
		return nil
	}
	files, err := New(t.Context(), c, "").Resolve(share)
	if err != nil || len(files) != 1 || len(files[0].Headers) != 0 {
		t.Fatalf("unexpected files or leaked headers: %v %v", files, err)
	}
	if !checked || c.Jar != jar || c.Timeout != 0 || len(jar.Cookies(u)) != 1 {
		t.Fatal("caller client mutated or redirect policy ignored")
	}
}
