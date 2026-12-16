//go:build !windows

package setup

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const binName = "herodl"

func binDir(home string) string { return filepath.Join(home, ".local", "bin") }

func dataHome(home string) string {
	if d := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(d) {
		return d
	}
	return filepath.Join(home, ".local", "share")
}

func dataDir(home string) string { return filepath.Join(dataHome(home), "herodl") }

func fontDir(home string) string {
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Fonts")
	}
	return filepath.Join(dataHome(home), "fonts", "HeroDL")
}

func fontDirs(home string) []string {
	if runtime.GOOS == "darwin" {
		return []string{fontDir(home), "/Library/Fonts", "/System/Library/Fonts"}
	}
	return []string{filepath.Join(dataHome(home), "fonts"), filepath.Join(home, ".fonts"),
		"/usr/local/share/fonts", "/usr/share/fonts"}
}

func registeredNames() []string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, "fc-list", "--format=%{family}\n").Output()
	return strings.FieldsFunc(string(out), func(r rune) bool { return r == ',' || r == '\n' })
}

func register(files []string) error {
	if _, err := exec.LookPath("fc-cache"); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		return exec.CommandContext(ctx, "fc-cache", "-f", filepath.Dir(files[0])).Run()
	}
	return nil
}

func addToPath(home, dir string) (bool, error) {
	for _, path := range filepath.SplitList(os.Getenv("PATH")) {
		if filepath.Clean(path) == dir {
			return false, nil
		}
	}
	// Quote literal paths, including spaces, quotes and command substitutions.
	quoted := "'" + strings.ReplaceAll(dir, "'", `'\''`) + "'"
	line := `export PATH=` + quoted + `:"$PATH" # HeroDL PATH`
	switch filepath.Base(os.Getenv("SHELL")) {
	case "fish":
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := exec.CommandContext(ctx, "fish", "-c", `fish_add_path -U -- "$argv[1]"`, dir).Run()
		return err == nil, err
	case "zsh":
		root := os.Getenv("ZDOTDIR")
		if !filepath.IsAbs(root) {
			root = home
		}
		return appendLine(filepath.Join(root, ".zshrc"), line)
	case "sh", "dash", "ksh":
		return appendLine(filepath.Join(home, ".profile"), line)
	default:
		rc := ".bashrc"
		if runtime.GOOS == "darwin" {
			rc = ".bash_profile"
		}
		return appendLine(filepath.Join(home, rc), line)
	}
}

func appendLine(path, line string) (bool, error) {
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	if strings.Contains("\n"+string(data)+"\n", "\n"+line+"\n") {
		return false, nil
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return false, err
	}
	_, err = f.WriteString("\n" + line + "\n")
	err = errors.Join(err, f.Close())
	return err == nil, err
}
