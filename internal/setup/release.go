package setup

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	apiBase      = "https://api.github.com/repos/"
	checkTimeout = 6 * time.Second
)

var (
	tagPattern = regexp.MustCompile(`^v(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)
	shaPattern = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
)

func validTag(tag string) bool { return tagPattern.MatchString(tag) }

func sourceHash(build string) string {
	if strings.HasPrefix(build, "release-") {
		return ""
	}
	hash := build[strings.LastIndexByte(build, '-')+1:]
	if !shaPattern.MatchString(hash) {
		return ""
	}
	return hash
}

func newer(tag, version string) bool {
	current := "v" + strings.TrimPrefix(version, "v")
	if !validTag(current) {
		return true
	}
	a, b := strings.Split(tag[1:], "."), strings.Split(current[1:], ".")
	for i := range a {
		x, _ := strconv.Atoi(a[i])
		y, _ := strconv.Atoi(b[i])
		if x != y {
			return x > y
		}
	}
	return false
}

// Check makes at most one bounded request. Call it in a background command.
func Check(client *http.Client, version, build string) string {
	if strings.HasPrefix(build, "release-") {
		r, err := latest(client, repo)
		if err != nil {
			return "offline"
		}
		if newer(r.Tag, version) {
			return "update available"
		}
		return "up to date"
	}
	hash := sourceHash(build)
	if hash == "" {
		return "development"
	}
	var body bytes.Buffer
	if err := get(client, apiBase+repo+"/commits/main", &body, 128, checkTimeout); err != nil {
		return "offline"
	}
	head := strings.TrimSpace(body.String())
	if len(head) != 40 || !shaPattern.MatchString(head) {
		return "offline"
	}
	if strings.HasPrefix(head, hash) {
		return "up to date"
	}
	return "update available"
}

func get(client *http.Client, url string, dst io.Writer, limit int64, timeout time.Duration) error {
	if client == nil {
		client = http.DefaultClient
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "HeroDL-setup")
	if strings.HasSuffix(url, "/commits/main") {
		req.Header.Set("Accept", "application/vnd.github.sha")
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("cannot reach %s; check your connection and proxy", req.URL.Host)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d", req.URL.Path, resp.StatusCode)
	}
	if resp.ContentLength > limit {
		return errors.New("download too large")
	}
	n, err := io.Copy(dst, io.LimitReader(resp.Body, limit+1))
	if n > limit {
		return errors.New("download too large")
	}
	return err
}

type release struct {
	Tag    string                          `json:"tag_name"`
	Notes  string                          `json:"body"`
	Assets []struct{ Name, Digest string } `json:"assets"`
}

func latest(client *http.Client, project string) (release, error) {
	var data bytes.Buffer
	var r release
	if err := get(client, apiBase+project+"/releases/latest", &data, 2<<20, checkTimeout); err != nil {
		return r, err
	}
	if json.Unmarshal(data.Bytes(), &r) != nil || !validTag(r.Tag) {
		return r, errors.New("invalid release metadata")
	}
	return r, nil
}

func releaseURL(project, tag string) string {
	return "https://github.com/" + project + "/releases/download/" + tag + "/"
}

func checksum(data, name string) (string, error) {
	var digest string
	for line := range strings.SplitSeq(data, "\n") {
		f := strings.Fields(line)
		if len(f) != 2 || strings.TrimPrefix(f[1], "*") != name {
			continue
		}
		if digest != "" {
			return "", fmt.Errorf("duplicate checksum for %s", name)
		}
		digest = f[0]
	}
	if b, err := hex.DecodeString(digest); err != nil || len(b) != sha256.Size {
		return "", fmt.Errorf("missing or invalid SHA-256 for %s", name)
	}
	return digest, nil
}

func verifiedDownload(client *http.Client, url, digest, path string, limit int64) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	h := sha256.New()
	err = get(client, url, io.MultiWriter(file, h), limit, 10*time.Minute)
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), digest) {
		return errors.New("SHA-256 mismatch; refusing to install")
	}
	return nil
}

func archiveName() string {
	return "herodl_" + runtime.GOOS + "_" + runtime.GOARCH + ".zip"
}

func fetchRelease(client *http.Client, next string, old binary, o options) (binary, error) {
	tag := o.tag
	if tag == "" {
		r, err := latest(client, repo)
		if err != nil {
			return binary{}, fmt.Errorf("no release available (%w); try --source with Go and git", err)
		}
		tag = r.Tag
		if strings.HasPrefix(old.build, "release-") && !newer(tag, old.version) && !o.force {
			return binary{}, errCurrent
		}
		printChanges(r.Notes)
	} else if strings.HasPrefix(old.build, "release-") && old.version == tag[1:] && !o.force {
		return binary{}, errCurrent
	}
	base := releaseURL(repo, tag)
	fmt.Printf("  [*] Downloading %s and verifying SHA-256...\n", tag)
	var sums bytes.Buffer
	if err := get(client, base+"checksums.txt", &sums, 64<<10, 30*time.Second); err != nil {
		return binary{}, err
	}
	hash, err := checksum(sums.String(), archiveName())
	if err != nil {
		return binary{}, err
	}
	path := filepath.Join(filepath.Dir(next), archiveName())
	if err := verifiedDownload(client, base+archiveName(), hash, path, 128<<20); err != nil {
		return binary{}, err
	}
	z, err := zip.OpenReader(path)
	if err != nil {
		return binary{}, err
	}
	defer z.Close()
	var program *zip.File
	for _, entry := range z.File {
		if entry.Name != binName {
			continue
		}
		if program != nil || !entry.Mode().IsRegular() || entry.UncompressedSize64 > 256<<20 {
			return binary{}, errors.New("invalid executable entry in release archive")
		}
		program = entry
	}
	if program == nil {
		return binary{}, fmt.Errorf("missing %s in release archive", binName)
	}
	r, err := program.Open()
	if err != nil {
		return binary{}, err
	}
	defer r.Close()
	return binary{version: tag[1:]}, writeNew(next, r, 0755)
}
