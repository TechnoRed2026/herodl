package setup

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"
)

func sourceDir(home string) string {
	if dir := os.Getenv("HERODL_SRC"); dir != "" {
		return dir
	}
	return filepath.Join(dataDir(home), "src")
}

func origin() (string, error) {
	raw := os.Getenv("HERODL_REPO")
	if raw == "" {
		return "https://github.com/" + repo + ".git", nil
	}
	if filepath.IsAbs(raw) {
		return filepath.Clean(raw), nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		!(u.Scheme == "https" && u.Host != "" || u.Scheme == "file" && u.Host == "" && u.Path != "") {
		return "", errors.New("HERODL_REPO must be an HTTPS URL without credentials or an absolute local path")
	}
	return raw, nil
}

func run(dir, tool string, args ...string) (string, error) {
	timeout := 2 * time.Minute
	if tool == "go" {
		timeout = 10 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, tool, args...)
	cmd.WaitDelay = 2 * time.Second
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "CGO_ENABLED=0", "GOWORK=off",
		"GOOS="+runtime.GOOS, "GOARCH="+runtime.GOARCH)
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return "", fmt.Errorf("%s %s: %w", tool, args[0], ctx.Err())
	}
	if err != nil {
		// Git errors can contain private remote URLs and proxy credentials.
		return "", fmt.Errorf("%s %s: %w", tool, args[0], err)
	}
	return strings.TrimSpace(string(out)), nil
}

func syncSource(dir string) (string, error) {
	remote, err := origin()
	if err != nil {
		return "", err
	}
	git := func(args ...string) (string, error) { return run(dir, "git", args...) }
	if _, err := os.Stat(filepath.Join(dir, ".git")); os.IsNotExist(err) {
		if err := os.MkdirAll(filepath.Dir(dir), 0755); err != nil {
			return "", err
		}
		fmt.Println("  [*] Cloning main...")
		if _, err := run("", "git", "clone", "--quiet", "--single-branch", "--branch", "main", "--", remote, dir); err != nil {
			return "", fmt.Errorf("cannot clone into %s: %w", dir, err)
		}
	} else {
		got, err := git("config", "--get", "remote.origin.url")
		if err != nil || strings.TrimSuffix(got, ".git") != strings.TrimSuffix(remote, ".git") {
			return "", fmt.Errorf("unexpected Git origin in %s; check HERODL_SRC and HERODL_REPO", dir)
		}
		if branch, err := git("symbolic-ref", "--short", "HEAD"); err != nil || branch != "main" {
			return "", fmt.Errorf("%s is not on main; checkout left untouched", dir)
		}
		if dirty, err := git("status", "--porcelain"); err != nil || dirty != "" {
			return "", fmt.Errorf("cannot update %s; commit or stash local changes first", dir)
		}
		fmt.Println("  [*] Checking main...")
		if _, err = git("fetch", "--quiet", "--tags", "origin", "refs/heads/main"); err != nil {
			return "", fmt.Errorf("cannot fetch main: %w", err)
		}
		if _, err = git("merge-base", "--is-ancestor", "HEAD", "FETCH_HEAD"); err != nil {
			return "", fmt.Errorf("local commits in %s; refusing a non-fast-forward update", dir)
		}
		if _, err = git("merge", "--quiet", "--ff-only", "FETCH_HEAD"); err != nil {
			return "", err
		}
	}
	return git("rev-parse", "HEAD")
}

func buildSource(home, next string, old binary, force bool) (binary, error) {
	dir, err := filepath.Abs(sourceDir(home))
	if err != nil {
		return binary{}, err
	}
	head, err := syncSource(dir)
	if err != nil {
		return binary{}, err
	}
	if len(head) != 40 || !shaPattern.MatchString(head) {
		return binary{}, errors.New("invalid Git HEAD")
	}
	if hash := sourceHash(old.build); hash != "" {
		if strings.HasPrefix(head, hash) && !force {
			return binary{}, errCurrent
		}
		log, _ := run(dir, "git", "log", "--no-merges", "-n", "10", "--format=%s", hash+".."+head)
		printChanges(log)
	}
	want := binary{build: "source-" + head}
	flags := "-s -w -X main.build=" + want.build
	if tag, _ := run(dir, "git", "describe", "--tags", "--abbrev=0", "--match", "v[0-9]*"); validTag(tag) {
		want.version = tag[1:]
		flags += " -X main.version=" + want.version
	}
	fmt.Println("  [*] Building", head[:12]+"...")
	if _, err := run(dir, "go", "build", "-mod=readonly", "-trimpath", "-ldflags", flags, "-o", next, "./cmd/herodl"); err != nil {
		return binary{}, fmt.Errorf("build failed in %s (%w); check Go and dependencies or try --release", dir, err)
	}
	return want, nil
}

func printChanges(log string) {
	lines := strings.SplitN(log, "\n", 11)
	for _, line := range lines[:min(10, len(lines))] {
		line = strings.Map(func(r rune) rune {
			if unicode.IsPrint(r) {
				return r
			}
			return -1
		}, strings.TrimSpace(line))
		if line != "" {
			row := []rune(line)
			fmt.Printf("       %s\n", string(row[:min(120, len(row))]))
		}
	}
}
