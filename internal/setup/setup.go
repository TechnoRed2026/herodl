// Package setup handles per-user installation, updates and Nerd Fonts for HeroDL.
package setup

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const repo = "TechnoRed2026/herodl"

type options struct {
	dir, tag               string
	source, release, force bool
	noPath, noFont, yes    bool
}

func parseOptions(command string, args []string) (options, error) {
	var o options
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&o.dir, "dir", "", "destination directory")
	fs.StringVar(&o.tag, "tag", "", "specific release (vX.Y.Z)")
	fs.BoolVar(&o.source, "source", false, "build main from source")
	fs.BoolVar(&o.release, "release", false, "use the latest release")
	fs.BoolVar(&o.force, "force", false, "reinstall even if current")
	fs.BoolVar(&o.noPath, "no-path", false, "leave PATH alone")
	fs.BoolVar(&o.noFont, "no-font", false, "skip the font check")
	fs.BoolVar(&o.yes, "yes", false, "install the default Nerd Font without asking")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		return o, fmt.Errorf("usage: herodl %s [--source | --release | --tag vX.Y.Z] [--dir PATH] [--force] [--no-path] [--no-font | --yes]", command)
	}
	if o.tag != "" {
		if !validTag(o.tag) {
			return o, errors.New("expected a release tag like v1.2.3")
		}
		o.release = true
	}
	if o.source && o.release {
		return o, errors.New("--source cannot be combined with --release or --tag")
	}
	return o, nil
}

// Run expects arguments following the subcommand. Only install changes PATH.
func Run(command string, args []string, client *http.Client) error {
	switch command {
	case "font":
		return runFont(args, client)
	case "install", "update":
	default:
		return fmt.Errorf("unknown setup command %q", command)
	}
	o, err := parseOptions(command, args)
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	dst := target(command, o.dir, home, exe)
	dst, err = filepath.Abs(dst)
	if err != nil {
		return err
	}
	if strings.ContainsAny(filepath.Dir(dst), "\r\n"+string(os.PathListSeparator)) {
		return errors.New("invalid installation directory for PATH")
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	title := "HeroDL"
	if output, err := os.Stdout.Stat(); err == nil && output.Mode()&os.ModeCharDevice != 0 &&
		os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb" &&
		(runtime.GOOS != "windows" || os.Getenv("WT_SESSION") != "") {
		title = "\033[1;38;2;255;78;205mHeroDL\033[0m"
	}
	fmt.Println("  " + title + " " + command)
	if err := install(command, o, client, home, exe, dst); err != nil {
		return err
	}
	if command == "install" && !o.noPath {
		changed, err := addToPath(home, filepath.Dir(dst))
		if err != nil {
			return fmt.Errorf("installed %s but could not update PATH: %w", dst, err)
		}
		if changed {
			fmt.Println("  [OK] Added to PATH. Open a new terminal to run herodl.")
		}
	}
	if !o.noFont {
		var flags []string
		if o.yes {
			flags = []string{"--yes"}
		}
		if err := runFont(flags, client); err != nil {
			fmt.Fprintf(os.Stderr, "  [!] Optional font: %v. Retry with herodl font.\n", err)
		}
	}
	return nil
}

func target(command, dir, home, exe string) string {
	if dir != "" {
		return filepath.Join(dir, binName)
	}
	if path := os.Getenv("HERODL_BIN"); path != "" {
		return path
	}
	if command == "update" && strings.EqualFold(filepath.Base(exe), binName) && !strings.Contains(exe, "go-build") {
		return exe
	}
	return filepath.Join(binDir(home), binName)
}

type binary struct{ version, build string }

func (b binary) String() string {
	if b.version == "" {
		return "not installed"
	}
	return b.version + " " + b.build
}

var versionLine = regexp.MustCompile(`^herodl ([0-9A-Za-z.+_-]+) ([0-9A-Za-z.+_-]+)$`)

func identify(path string) binary {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "--version").Output()
	if err == nil {
		if m := versionLine.FindStringSubmatch(strings.TrimSpace(string(out))); m != nil {
			return binary{m[1], m[2]}
		}
	}
	return binary{}
}

func install(command string, o options, client *http.Client, home, exe, dst string) error {
	if fi, err := os.Lstat(dst); err == nil && !fi.Mode().IsRegular() {
		return fmt.Errorf("refusing to replace non-regular file %s", dst)
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	old := identify(dst)
	if command == "update" && !o.release && !o.source {
		_, goErr := exec.LookPath("go")
		_, gitErr := exec.LookPath("git")
		o.release = strings.HasPrefix(old.build, "release-") || goErr != nil || gitErr != nil
		o.source = !o.release
	}
	// Stage on the destination filesystem for an atomic final rename.
	stage, err := os.MkdirTemp(filepath.Dir(dst), ".herodl-install-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	next := filepath.Join(stage, binName)
	var expected binary
	switch {
	case o.source:
		expected, err = buildSource(home, next, old, o.force)
	case o.release:
		expected, err = fetchRelease(client, next, old, o)
	default:
		if fi, e := os.Stat(dst); e == nil {
			if self, e := os.Stat(exe); e == nil && os.SameFile(fi, self) {
				fmt.Println("  [OK] Already installed:", dst)
				return nil
			}
		}
		err = copyBinary(exe, next)
	}
	if errors.Is(err, errCurrent) {
		fmt.Println("  [OK] Already up to date:", old)
		return nil
	}
	if err != nil {
		return err
	}
	got := identify(next)
	if got.version == "" || (expected.version != "" && got.version != expected.version) ||
		(expected.build != "" && got.build != expected.build) ||
		(o.release && !strings.HasPrefix(got.build, "release-")) {
		return errors.New("new binary failed its --version check; previous installation untouched")
	}
	if err := replace(next, dst, runtime.GOOS == "windows"); err != nil {
		return err
	}
	fmt.Printf("  [OK] %s -> %s\n       %s\n", old, got, dst)
	return nil
}

var errCurrent = errors.New("already up to date")

func copyBinary(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	return writeNew(dst, in, 0755)
}

func writeNew(path string, r io.Reader, mode os.FileMode) error {
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, r)
	return errors.Join(err, out.Close())
}

func replace(next, dst string, windows bool) error {
	if !windows {
		return os.Rename(next, dst)
	}
	// A running Windows executable can be renamed, but not overwritten.
	backup := dst + ".herodl-old"
	if _, err := os.Stat(dst); os.IsNotExist(err) {
		return os.Rename(next, dst)
	}
	if err := os.Remove(backup); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("close other HeroDL processes and retry: %w", err)
	}
	if err := os.Rename(dst, backup); err != nil {
		return err
	}
	if err := os.Rename(next, dst); err != nil {
		if restore := os.Rename(backup, dst); restore != nil {
			return fmt.Errorf("%w; previous binary remains at %s: %v", err, backup, restore)
		}
		return err
	}
	_ = os.Remove(backup) // may stay locked until this process exits
	return nil
}
