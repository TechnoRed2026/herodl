//go:build !windows

package setup

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0755); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSourceInstallAndUpdate(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "checkout")
	dst := filepath.Join(root, "new bin", binName)
	origin := filepath.Join(root, "origin")
	t.Setenv("HERODL_REPO", origin)
	t.Setenv("HERODL_SRC", src)
	t.Setenv("HERODL_BIN", dst)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GOPROXY", "off")
	t.Setenv("PATH", filepath.Join(runtime.GOROOT(), "bin")+":"+os.Getenv("PATH"))
	put(t, filepath.Join(origin, "go.mod"), "module herodl\n\ngo 1.22\n")
	git := func(args ...string) string {
		t.Helper()
		out, err := run(origin, "git", args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	git("init", "--quiet", "-b", "main")
	git("config", "user.name", "Local Test")
	git("config", "user.email", "test@example.invalid")
	main := filepath.Join(origin, "cmd", "herodl", "main.go")
	commit := func(code string) string {
		t.Helper()
		put(t, main, code)
		git("add", ".")
		git("commit", "-qm", "test build")
		return git("rev-parse", "HEAD")
	}
	program := `package main
import "fmt"
var version, build = "0.1.0", "dev"
func main() { fmt.Println("herodl", version, build) }
`
	first := commit(program)
	if err := Run("install", []string{"--source", "--no-path", "--no-font"}, nil); err != nil {
		t.Fatal(err)
	}
	if b := identify(dst); b != (binary{"0.1.0", "source-" + first}) {
		t.Fatalf("unexpected install: %s", b)
	}
	before, err := os.Stat(dst)
	if err != nil {
		t.Fatal(err)
	}
	update := func() error { return Run("update", []string{"--no-font"}, nil) }
	if err := update(); err != nil {
		t.Fatal(err)
	}
	if after, err := os.Stat(dst); err != nil || !os.SameFile(before, after) {
		t.Fatal("up-to-date binary was replaced")
	}
	second := commit(program + "// next\n")
	git("tag", "v1.2.3")
	if err := update(); err != nil {
		t.Fatal(err)
	}
	stable := binary{"1.2.3", "source-" + second}
	if b := identify(dst); b != stable {
		t.Fatalf("bad fast-forward build: %s", b)
	}
	for _, bad := range []string{"package broken!", "package main\nfunc main(){}\n"} {
		commit(bad)
		if err := update(); err == nil || identify(dst) != stable {
			t.Fatalf("broken update replaced installation: %v", err)
		}
	}
	local := filepath.Join(src, "go.mod")
	put(t, local, "local edits")
	if err := update(); err == nil || read(t, local) != "local edits" {
		t.Fatal("dirty checkout was not preserved")
	}
}

func TestRestoreOnRenameFailure(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, binName)
	for _, windows := range []bool{false, true} {
		put(t, dst, "working")
		next := filepath.Join(dir, "next")
		if err := replace(next, dst, windows); err == nil || read(t, dst) != "working" {
			t.Fatal("failed replacement lost original")
		}
		put(t, next, "new")
		if err := replace(next, dst, windows); err != nil || read(t, dst) != "new" {
			t.Fatal("replacement failed", err)
		}
	}
}

func TestPathIsLiteralAndIdempotent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SHELL", "/bin/zsh")
	t.Setenv("ZDOTDIR", "")
	t.Setenv("PATH", "/usr/bin:/bin")
	dir := filepath.Join(home, "a' b$HOME`echo BAD`")
	for _, want := range []bool{true, false} {
		got, err := addToPath(home, dir)
		if err != nil || got != want {
			t.Fatal("change", got, err)
		}
	}
	rc := filepath.Join(home, ".zshrc")
	if strings.Count(read(t, rc), "# HeroDL PATH") != 1 {
		t.Fatal("duplicate PATH marker")
	}
	out, err := exec.Command("sh", "-c", `. "$1"; printf '%s' "$PATH"`, "sh", rc).Output()
	if err != nil || string(out) != dir+":"+os.Getenv("PATH") {
		t.Fatalf("unsafe quoting %q %v", out, err)
	}
}

func TestReleaseInstall(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "herodl")
	t.Setenv("HERODL_BIN", dst)
	put(t, dst, "#!/bin/sh\necho 'herodl 0.1.0 release-old'\n")
	archive := zipData(t, map[string]string{
		"../outside": "unsafe",
		binName:      "#!/bin/sh\necho 'herodl 1.2.3 release-new'\n",
	})
	base := releaseURL(repo, "v1.2.3")
	files := map[string]string{
		apiBase + repo + "/releases/latest": `{"tag_name":"v1.2.3"}`,
		base + "checksums.txt":              strings.Repeat("0", 64) + "  " + archiveName(),
		base + archiveName():                archive,
	}
	client := mockClient(t, files)
	update := func() error { return Run("update", []string{"--no-font"}, client) }
	if err := update(); err == nil || identify(dst).version != "0.1.0" {
		t.Fatalf("bad checksum accepted: %v", err)
	}
	files[base+"checksums.txt"] = sum(archive) + "  " + archiveName()
	if err := update(); err != nil || identify(dst).version != "1.2.3" {
		t.Fatalf("release not installed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "outside")); !os.IsNotExist(err) {
		t.Fatal("archive path escaped staging")
	}
	delete(files, base+archiveName())
	if err := update(); err != nil {
		t.Fatal("current release must not download archive", err)
	}
}

func TestBashReleaseBootstrap(t *testing.T) {
	for _, tool := range []string{"bash", "unzip"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool, "not available")
		}
	}
	root := t.TempDir()
	t.Setenv("HERODL_RELEASE", "1")
	t.Setenv("HERODL_TAG", "v1.2.3")
	t.Setenv("HERODL_BIN", filepath.Join(root, "herodl"))
	t.Setenv("FIXTURES", root)
	t.Setenv("PATH", root+":"+os.Getenv("PATH"))
	put(t, filepath.Join(root, "curl"), `#!/bin/sh
while [ "$1" != -o ]; do shift; done
cp "$FIXTURES/${3##*/}" "$2"
`)
	archive := zipData(t, map[string]string{
		"herodl": "#!/bin/sh\nprintf '%s' \"$*\" > \"$FIXTURES/ran\"\n",
	})
	put(t, filepath.Join(root, archiveName()), archive)
	sums := filepath.Join(root, "checksums.txt")
	ran := filepath.Join(root, "ran")
	bootstrap := func() (string, error) {
		cmd := exec.Command("bash", "../../scripts/get.sh", "--no-font")
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	put(t, sums, sum("tampered")+"  "+archiveName())
	if out, err := bootstrap(); err == nil || !strings.Contains(out, "SHA-256 mismatch") {
		t.Fatal(out, err)
	}
	if _, err := os.Stat(ran); !os.IsNotExist(err) {
		t.Fatal("executed unverified program")
	}
	put(t, sums, sum(archive)+"  "+archiveName())
	if out, err := bootstrap(); err != nil || read(t, ran) != "install --no-font" {
		t.Fatal(out, err)
	}
	t.Setenv("HERODL_RELEASE", "")
	t.Setenv("HERODL_TAG", "")
	put(t, filepath.Join(root, "go"), "#!/bin/sh\necho 'go version go1.18.1 linux/amd64'\n")
	if err := os.Remove(ran); err != nil {
		t.Fatal(err)
	}
	if out, err := bootstrap(); err != nil || read(t, ran) != "install --no-font" {
		t.Fatal("old Go did not select the release", out, err)
	}
}

func TestBashSourceBootstrap(t *testing.T) {
	root := t.TempDir()
	origin := filepath.Join(root, "origin")
	target := filepath.Join(root, "bin", "herodl")
	t.Setenv("HERODL_REPO", origin)
	t.Setenv("HERODL_SRC", filepath.Join(root, "source tree"))
	t.Setenv("HERODL_BIN", target)
	t.Setenv("HERODL_RELEASE", "")
	t.Setenv("HERODL_TAG", "")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("PATH", filepath.Join(runtime.GOROOT(), "bin")+":"+os.Getenv("PATH"))
	put(t, filepath.Join(origin, "go.mod"), "module herodl\n\ngo 1.26.0\n")
	put(t, filepath.Join(origin, "cmd", "herodl", "main.go"), `package main
import "fmt"
var build = "dev"
func main() { fmt.Println("herodl", "0.1.0", build) }
`)
	put(t, filepath.Join(origin, "scripts", "bootstrap.go"), read(t, "../../scripts/bootstrap.go"))
	sources, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range sources {
		if !strings.HasSuffix(file, "_test.go") {
			put(t, filepath.Join(origin, "internal", "setup", file), read(t, file))
		}
	}
	for _, args := range [][]string{
		{"init", "--quiet", "-b", "main"}, {"add", "."},
		{"-c", "user.name=Local Test", "-c", "user.email=test@example.invalid", "commit", "-qm", "test fixture"},
	} {
		if _, err := run(origin, "git", args...); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("bash", "../../scripts/get.sh", "--no-path", "--no-font")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if b := identify(target); b.version != "0.1.0" || !strings.HasPrefix(b.build, "source-") {
		t.Fatal("invalid source install", b)
	}
}

func TestFontInstallWithDigest(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("PATH", home) // no changes to host font caches
	name := "JetBrainsMonoNerdFont-Regular.ttf"
	archive := zipData(t, map[string]string{name: "font data"})
	meta := apiBase + fontRepo + "/releases/latest"
	files := map[string]string{releaseURL(fontRepo, "v1.2.3") + "JetBrainsMono.zip": archive}
	client := mockClient(t, files)
	for _, test := range []struct {
		digest string
		ok     bool
	}{
		{sum("wrong"), false},
		{sum(archive), true},
	} {
		files[meta] = `{"tag_name":"v1.2.3","assets":[{"name":"JetBrainsMono.zip","digest":"sha256:` + test.digest + `"}]}`
		err := installFont(client, catalog[0])
		if (err == nil) != test.ok {
			t.Fatal("wrong checksum result", err)
		}
		if _, err := os.Stat(filepath.Join(fontDir(home), name)); (err == nil) != test.ok {
			t.Fatal("unexpected installed font state", err)
		}
	}
}
