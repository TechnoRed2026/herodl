package resolve

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestMediaFire(t *testing.T) {
	const root = "https://www.mediafire.com"
	const share = root + "/file/id/report.txt/file"
	const folder = root + "/folder/pub"
	const markup = `<a href="/file/id/report.txt/file">File</a><a href="/file/id/report.txt/file">Again</a>`
	file := File{
		URL:  "https://download132.mediafire.com/signed/report.txt?k=x%2By&expires=123",
		Name: "report & notes.txt", SHA256: abcHash, Size: -1,
	}
	step := exchange{url: share, fixture: "mediafire.html"}
	c := offline(t, step, exchange{url: folder, body: markup}, step)
	r := New(t.Context(), c, "")
	check(t, r, share, file)
	check(t, r, folder, file)
}

func TestMediaFireRejects(t *testing.T) {
	const share = "https://www.mediafire.com/file/id"
	for _, tt := range []struct{ html, reason string }{
		{`<a href="https://ads.example/">Download</a>`, "no public download"},
		{`<a id="downloadButton" href="https://download1.mediafire.com.evil.example/a">`, "untrusted"},
		{`<a id="downloadButton" href="javascript:alert(1)">`, "untrusted"},
		{`<a id="downloadButton" href="/other/file">`, "unexpected"},
		{`<input type="password"><a id="downloadButton" href="https://download1.mediafire.com/a">`, "login"},
		{`<div class="g-recaptcha"></div><a id="downloadButton" href="https://download1.mediafire.com/a">`, "CAPTCHA"},
		{`<meta name="sha256" content="a"><a id="downloadButton" data-sha256="b" href="https://download1.mediafire.com/a">`, "conflicting"},
	} {
		c := offline(t, exchange{url: share, body: tt.html})
		reject(t, New(t.Context(), c, ""), share, tt.reason)
	}
}

func TestCatboxAlbum(t *testing.T) {
	const album = "https://catbox.moe/c/db7"
	c := offline(t, exchange{url: album, fixture: "catbox.html"})
	check(t, New(t.Context(), c, ""), album,
		File{URL: "https://files.catbox.moe/image.png", Name: "image.png", Size: -1},
		File{URL: "https://files.catbox.moe/audio.mp3", Name: "audio.mp3", Size: -1},
	)
}

func TestDropbox(t *testing.T) {
	const folder = "https://www.dropbox.com/scl/fo/key/pub?rlkey=abc"
	r := New(t.Context(), offline(t, exchange{url: folder, fixture: "dropbox-folder.html"}), "")
	check(t, r, "http://dropbox.com/s/id/example.bin?dl=0&dl=0#preview",
		File{URL: "https://dropbox.com/s/id/example.bin?dl=1", Name: "example.bin", Size: -1})
	check(t, r, folder,
		File{URL: "https://www.dropbox.com/scl/fi/one/notes%20here.txt?dl=1&rlkey=abc", Name: "notes here.txt", Size: -1},
		File{URL: "https://www.dropbox.com/scl/fi/two/disk.img?dl=1&rlkey=x%2By", Name: "disk.img", Size: -1},
	)
}

func TestDrive(t *testing.T) {
	const folder = "https://drive.google.com/drive/folders/111"
	const base = "https://drive.usercontent.google.com/download?export=download&id="
	const first = base + "ID_1&resourcekey=0-xyz"
	const second = base + "ID-2"
	a := exchange{url: first, body: "abc", header: http.Header{
		"Content-Disposition": {`attachment; filename*=UTF-8''a%20file.txt`},
		"Content-Type":        {"text/plain"},
		"Content-Digest":      {"sha-256=:ungWv48Bz+pBQUDeXa4iI7ADYaOWF3qctBD/YfIAFa0=:"},
		"Set-Cookie":          {"session=private"},
	}}
	b := exchange{url: second, body: "data", header: http.Header{"Content-Type": {"application/octet-stream"}}}
	r := New(t.Context(), offline(t, exchange{url: folder, fixture: "drive-folder.html"}, a, b, a, b), "")
	f1 := File{URL: first, Name: "a file.txt", SHA256: abcHash, Size: 3}
	f2 := File{URL: second, Size: 4}
	check(t, r, folder, f1, f2)
	check(t, r, "https://drive.google.com/open?id=ID_1&resourcekey=0-xyz&usp=sharing", f1)
	check(t, r, "https://drive.google.com/uc?id=ID-2&unknown=drop", f2)
}

func TestDriveRequiresConfirmation(t *testing.T) {
	const target = "https://drive.usercontent.google.com/download?export=download&id=ID"
	const share = "https://drive.google.com/file/d/ID/view"
	for _, step := range []exchange{
		{url: target, body: `<form id="download-form"><input type="hidden" name="confirm" value="x"></form>`},
		{url: target, header: http.Header{"Location": {"https://accounts.google.com/ServiceLogin"}}, status: 302},
		{url: target, body: `<html>Quota exceeded</html>`, header: http.Header{"Content-Type": {"text/html; charset=utf-8"}}},
	} {
		reject(t, New(t.Context(), offline(t, step), ""), share, "browser")
	}
}

func TestFichierWaitAndSubmit(t *testing.T) {
	const share = "https://1fichier.com/?public"
	steps := []exchange{
		{url: share, body: `<p>You must wait <strong>0 seconds</strong>.</p>`},
		{url: share, fixture: "fichier-share.html"},
		{url: share, post: "token=A%2BB", fixture: "fichier-ready.html"},
	}
	r := New(t.Context(), offline(t, steps...), "")
	check(t, r, share, File{URL: "https://a-01.1fichier.com/token/file.zip", Name: "file.zip", Size: -1})
}

func TestFichierStops(t *testing.T) {
	const share = "https://1fichier.com/?pub"
	for _, tt := range []struct{ html, msg string }{
		{`Please wait 30 minutes`, "30m"},
		{`Vous devez attendre 120 secondes`, "2m"},
		{`<form id="f1" action="https://evil.example/submit" method="POST"></form>`, "unsupported"},
		{`<div class="cf-turnstile">challenge</div>`, "CAPTCHA"},
		{`<a class="ok btn-orange" href="https://1fichier.com.evil.example/file.zip">Click</a>`, "untrusted"},
		{`<div>Premium only</div>`, "browser"},
	} {
		reject(t, New(t.Context(), offline(t, exchange{url: share, body: tt.html}), ""), share, tt.msg)
	}
	step := exchange{url: share, body: "Wait 0 seconds"}
	reject(t, New(t.Context(), offline(t, step, step), ""), share, "try again")
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	r := New(ctx, offline(t, exchange{url: share, body: "Wait 55 seconds"}), "")
	if _, err := r.Resolve(share); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("wait did not return context error: %v", err)
	}
}

func TestScriptOnlyFolder(t *testing.T) {
	for _, share := range []string{
		"https://www.dropbox.com/sh/pub", "https://www.mediafire.com/folder/pub",
		"https://drive.google.com/drive/folders/id", "https://1fichier.com/dir/pub",
	} {
		c := offline(t, exchange{url: share, body: `<script>loadListing()</script>`})
		reject(t, New(t.Context(), c, ""), share, "browser")
	}
}
