package speed

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	if _, ok := r.Context().Deadline(); !ok {
		return nil, errors.New("missing request deadline")
	}
	return f(r)
}

func reply(status int, content string) (*http.Response, error) {
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(content)),
	}, nil
}

const nearby = `[
	{"id":"7","name":"First","sponsor":"Example","url":"http://near.example.com:8080/speedtest/upload.php"},
	{"id":42,"name":"Second","url":"https://other.example.com/speedtest/upload.php"},
	{"id":42,"name":"Duplicate","url":"https://duplicate.example.com/speedtest/upload.php"},
	{"id":43,"name":"Invalid","url":"http://127.0.0.1/speedtest/upload.php"},
	{"id":"NaN","name":"Invalid","url":"https://other.example.com/speedtest/upload.php"},
	{"id":"50","name":"\u001b[31mRed","url":"https://other.example.com/speedtest/upload.php"}
]`

func TestServers(t *testing.T) {
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != directory || r.Method != "GET" {
			t.Fatalf("unexpected directory request: %v", r.URL)
		}
		return reply(200, nearby)
	})}
	got, err := Servers(t.Context(), client)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != "7" || got[0].Name != "First - Example" ||
		got[0].base != "https://near.example.com:8080/speedtest/" || got[1].ID != "42" {
		t.Errorf("unexpected directory: %+v", got)
	}
}

func TestInvalidEndpoints(t *testing.T) {
	for _, raw := range []string{
		"file:///etc/hosts", "http://localhost/upload.php", "https://127.0.0.1/upload.php",
		"https://[::1]/upload.php", "https://foo.local/upload.php", "https://foo.localhost/upload.php",
		"https://user@host.example.com/upload.php", "https://host.example.com:22/upload.php",
		"https://host.example.com/other.php", "https://host.example.com/%75pload.php",
		"https://host.example.com/upload.php?redirect=1", "https://host.example.com/upload.php#test",
	} {
		if base := serverBase(raw); base != "" {
			t.Errorf("accepted %q as %q", raw, base)
		}
	}
}
func TestTLSHostname(t *testing.T) {
	client := &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
		return reply(200, `[{"id":"7","name":"Server","url":"http://near.example.com:8080/speedtest/upload.php","host":"near.example.com.prod.hosts.ooklaserver.net:8080"}]`)
	})}
	got, err := Servers(t.Context(), client)
	if err != nil || len(got) != 1 || got[0].base != "https://near.example.com.prod.hosts.ooklaserver.net:8080/speedtest/" {
		t.Fatal(got, err)
	}
}

func TestDirectoryFailures(t *testing.T) {
	for _, body := range []string{`[]`, `{`, `not JSON`, strings.Repeat(" ", 256<<10) + nearby} {
		client := &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
			return reply(200, body)
		})}
		if _, err := Servers(t.Context(), client); err == nil {
			t.Error("accepted invalid directory")
		}
	}
}

func TestRejectTargetsAndRedirects(t *testing.T) {
	calls := 0
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() == directory {
			return reply(200, nearby)
		}
		if r.URL.Host != "near.example.com:8080" {
			t.Fatalf("unlisted endpoint %q", r.URL)
		}
		resp, _ := reply(302, "")
		resp.Header.Set("Location", "https://redirect.example.com/unlisted")
		return resp, nil
	})}
	for _, id := range []string{"https://example.com", "../7", "1234:80", "7?x=1", "0"} {
		if _, err := Run(t.Context(), client, id, nil); err == nil || calls != 0 {
			t.Fatalf("invalid ID %q: calls=%d err=%v", id, calls, err)
		}
	}
	if _, err := Run(t.Context(), client, "999", nil); err == nil || calls != 1 {
		t.Fatalf("unlisted ID: calls=%d err=%v", calls, err)
	}
	if _, err := Run(t.Context(), client, "7", nil); err == nil || calls != 3 {
		t.Fatalf("redirect: calls=%d err=%v", calls, err)
	}
	if client.CheckRedirect != nil {
		t.Fatal("modified caller's client")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Run(ctx, client, "", nil); !errors.Is(err, context.Canceled) || calls != 3 {
		t.Fatalf("canceled: calls=%d err=%v", calls, err)
	}
}
