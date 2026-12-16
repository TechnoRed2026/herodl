package resolve

import (
	"errors"
	"net/http"
	"strings"
	"testing"
)

const (
	goShare = "https://gofile.io/d/group"
	goAPI   = "https://api.gofile.io/contents/"
	goFirst = goAPI + "group?page=1&pageSize=100"
)

func TestGoFilePublicListing(t *testing.T) {
	const pass = "&password=" + abcHash
	c := offline(t,
		exchange{url: goFirst + pass, fixture: "gofile-page1.json"},
		exchange{url: goAPI + "child-2?page=1&pageSize=100" + pass, fixture: "gofile-nested.json"},
		exchange{url: goAPI + "group?page=2&pageSize=100" + pass, fixture: "gofile-page2.json"},
	)
	check(t, New(t.Context(), c, "abc"), goShare,
		File{URL: "https://store2.gofile.io/download/web/file/disk.img?key=public", Name: "disk.img", Size: 1 << 40, SHA256: abcHash},
		File{URL: "https://store1.gofile.io/download/web/first/zeta.zip", Name: "zeta.zip"},
		File{URL: "https://store3.gofile.io/download/web/third/third.txt", Name: "third.txt", Size: -1},
	)
}

func TestGoFilePassword(t *testing.T) {
	for _, response := range []string{
		`{"status":"error-passwordRequired"}`,
		`{"status":"error-wrongPassword"}`,
		`{"status":"ok","data":{"type":"folder","passwordStatus":"passwordRequired"}}`,
		`{"status":"ok","data":{"type":"folder","passwordStatus":"passwordWrong"}}`,
	} {
		c := offline(t, exchange{url: goFirst, body: response})
		if got, err := New(t.Context(), c, "").Resolve(goShare); got != nil || !errors.Is(err, ErrPassword) {
			t.Errorf("%s: got %v, %v, need ErrPassword", response, got, err)
		}
	}
}

func TestGoFileFailures(t *testing.T) {
	for _, tt := range []struct{ body, message string }{
		{`{"status":"error-notPremium"}`, "Premium"},
		{`{"status":"error-token"}`, "browser"},
		{`{"status":"error-notFound"}`, "not found"},
		{`{"status":"ok","data":{"type":"folder","public":false}}`, "private"},
		{`{"status":"ok","data":{"type":"folder","children":{}}}`, "no public files"},
		{`{"status":"ok","data":{"type":"folder","childrenCount":2,"children":{}}}`, "incomplete"},
		{`{"status":"ok","data":{"type":"folder","children":{"group":{"type":"folder"}}}}`, "cyclic"},
		{`{"status":"ok","data":{"type":"file","link":"https://gofile.io.invalid/download/a"}}`, "untrusted"},
		{`{"status":"ok","data":{"type":"file","link":"http://store1.gofile.io/download/a"}}`, "untrusted"},
		{`{"status":"ok","data":{"type":"file","link":"https://store1.gofile.io/download/a","size":-2}}`, "invalid"},
		{`{"status":"ok","data":{"type":"unexpected"}}`, "unsupported"},
		{`<html>verification</html>`, "invalid API"},
		{`{}`, "missing"},
	} {
		c := offline(t, exchange{url: goFirst, body: tt.body})
		reject(t, New(t.Context(), c, ""), goShare, tt.message)
	}
	c := offline(t, exchange{
		url: goFirst + "&password=" + abcHash, status: 302,
		header: http.Header{"Location": {"https://store1.gofile.io/download/other"}},
	})
	reject(t, New(t.Context(), c, "abc"), goShare, "browser")
}

func TestPixeldrainFileAndList(t *testing.T) {
	const (
		api     = "https://pixeldrain.com/api/"
		fileURL = "https://pixeldrain.com/u/p1"
		album   = "https://pixeldrain.com/l/group"
	)
	info := exchange{url: api + "file/p1/info", fixture: "pixel-info.json"}
	list := exchange{url: api + "list/group", fixture: "pixel-list.json"}
	c := offline(t, info, info, list, list)
	r := New(t.Context(), c, "")
	check(t, r, fileURL, File{URL: api + "file/p1?download", Size: 3, Name: "example.txt", SHA256: abcHash})
	reject(t, r, fileURL+"#sha256="+strings.Repeat("0", 64), "differs")
	check(t, r, album,
		File{URL: api + "file/001?download", Name: "one.bin", Size: 0},
		File{URL: api + "file/002?download", Name: "two.bin", Size: 110},
	)
	reject(t, r, album+"#sha256="+abcHash, "single file")
}

func TestPixeldrainFileSystem(t *testing.T) {
	const root = "https://pixeldrain.net/api/filesystem/Public"
	const child = root + "/Sub%20Folder"
	c := offline(t,
		exchange{url: root + "?stat", fixture: "pixel-fs.json"},
		exchange{url: child + "?stat", body: `{"path":[{"type":"dir"}],"children":[{"name":"empty","type":"file","file_size":0}]}`},
		exchange{url: child + "/empty?stat", body: `{"path":[{"type":"dir"},{"type":"file","name":"empty","file_size":0}]}`},
	)
	r := New(t.Context(), c, "")
	empty := File{URL: child + "/empty?attach", Name: "empty", Size: 0}
	check(t, r, "https://pixeldrain.net/d/Public",
		File{URL: root + "/a%20%3F%23%25.txt?attach", Name: "a _#%.txt", Size: 3, SHA256: abcHash},
		empty,
	)
	check(t, r, "https://pixeldrain.net/d/Public/Sub%20Folder/empty", empty)
}

func TestPixeldrainRefusesRestrictedAndInvalid(t *testing.T) {
	const host = "https://pixeldrain.com/"
	for _, tt := range []struct{ endpoint, share, body, message string }{
		{"file/x/info", "u/x", `{"id":"x","can_download":false}`, "restricted"},
		{"file/x/info", "u/x", `{"id":"x","availability":"deleted"}`, "restricted"},
		{"file/x/info", "u/x", `{"id":"x","hash_sha256":"bad"}`, "SHA-256"},
		{"file/x/info", "u/x", `{"id":"y"}`, "mismatched"},
		{"list/x", "l/x", `{"success":false}`, "unavailable"},
		{"list/x", "l/x", `{"files":[{"id":"ok"},{"id":"../other"}]}`, "unavailable"},
		{"filesystem/x?stat", "d/x", `{"permissions":{"read":false},"path":[{"type":"dir"}]}`, "unavailable"},
		{"filesystem/x?stat", "d/x", `{"path":[{"type":"dir"}],"children":[{"type":"dir","name":".."}]}`, "invalid"},
	} {
		c := offline(t, exchange{url: host + "api/" + tt.endpoint, body: tt.body})
		reject(t, New(t.Context(), c, ""), host+tt.share, tt.message)
	}
}
