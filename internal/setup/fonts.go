package setup

import (
	"archive/zip"
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

const fontRepo = "ryanoasis/nerd-fonts"

type font struct{ asset, family string }

var catalog = []font{
	{"JetBrainsMono", "JetBrainsMono"}, {"FiraCode", "FiraCode"},
	{"CascadiaCode", "CaskaydiaCove"}, {"Meslo", "MesloLGS"},
	{"Hack", "Hack"}, {"Iosevka", "Iosevka"}, {"UbuntuMono", "UbuntuMono"},
	{"RobotoMono", "RobotoMono"}, {"VictorMono", "VictorMono"},
	{"GeistMono", "GeistMono"}, {"SourceCodePro", "SauceCodePro"},
	{"0xProto", "0xProto"}, {"CommitMono", "CommitMono"},
	{"Inconsolata", "Inconsolata"}, {"IBMPlexMono", "BlexMono"},
	{"SpaceMono", "SpaceMono"}, {"Mononoki", "Mononoki"},
	{"FantasqueSansMono", "FantasqueSansM"}, {"DejaVuSansMono", "DejaVuSansM"},
}

func (f font) name() string { return f.family + " Nerd Font" }

var normalize = strings.NewReplacer(" ", "", "-", "", "_", "")

func norm(s string) string {
	return strings.ReplaceAll(normalize.Replace(strings.ToLower(s)), "nerdfont", "nf")
}

func lookup(name string) (font, error) {
	n := strings.TrimSuffix(norm(name), "nf")
	for _, f := range catalog {
		if norm(f.asset) == n || norm(f.family) == n {
			return f, nil
		}
	}
	return font{}, fmt.Errorf("unknown font %q; see herodl font --list", name)
}

// Fonts returns display family names, including absent families, for the picker.
func Fonts() map[string]bool {
	names := registeredNames()
	if home, err := os.UserHomeDir(); err == nil {
		for _, root := range fontDirs(home) {
			_ = filepath.WalkDir(root, func(file string, entry fs.DirEntry, err error) error {
				if err != nil {
					return nil
				}
				if entry.IsDir() {
					if strings.Count(strings.TrimPrefix(file, root), string(filepath.Separator)) > 5 {
						return filepath.SkipDir
					}
					return nil
				}
				switch strings.ToLower(filepath.Ext(file)) {
				case ".ttf", ".otf", ".ttc":
					names = append(names, entry.Name())
				}
				return nil
			})
		}
	}
	return installed(names)
}

func installed(names []string) map[string]bool {
	have := make(map[string]bool, len(catalog))
	for _, f := range catalog {
		have[f.name()] = false
	}
	for i, name := range names {
		names[i] = norm(name)
	}
	for _, f := range catalog {
		prefix := norm(f.name())
		for _, n := range names {
			if strings.HasPrefix(n, prefix) {
				have[f.name()] = true
				break
			}
		}
	}
	return have
}

func confirm(in *bufio.Scanner) bool {
	for in.Scan() {
		switch in.Text() {
		case "y":
			return true
		case "n", "\x1b":
			return false
		}
	}
	return false
}

func runFont(args []string, client *http.Client) error {
	var check, yes, list bool
	var want []font
	for _, arg := range args {
		switch arg {
		case "--list", "-l":
			list = true
		case "--check", "-c":
			check = true
		case "--yes", "-y":
			yes = true
		default:
			f, err := lookup(arg)
			if err != nil {
				return err
			}
			want = append(want, f)
		}
	}
	if list {
		want, check = catalog, true
	} else if len(want) == 0 {
		want = catalog[:1]
	}
	have := Fonts()
	input := bufio.NewScanner(os.Stdin)
	for _, f := range want {
		if have[f.name()] {
			fmt.Printf("  [OK] %s: installed\n", f.name())
			continue
		}
		fmt.Printf("  [!] %s: not installed\n", f.name())
		if check {
			continue
		}
		approved := yes
		if !approved {
			stat, err := os.Stdin.Stat()
			if err == nil && stat.Mode()&os.ModeCharDevice != 0 && stat.Name() != "null" {
				fmt.Print("  [?] Install for this user? [y/n] ")
				approved = confirm(input)
			}
		}
		if !approved {
			fmt.Printf("       Run herodl font %s or use herodl --no-icons.\n", f.asset)
			continue
		}
		if err := installFont(client, f); err != nil {
			return err
		}
		have[f.name()] = true
		fmt.Printf("  [OK] Select %q in your terminal's font settings.\n", f.name())
	}
	return nil
}

func installFont(client *http.Client, f font) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	rel, err := latest(client, fontRepo)
	if err != nil {
		return err
	}
	asset := f.asset + ".zip"
	var hash string
	for _, a := range rel.Assets {
		if a.Name == asset && strings.HasPrefix(a.Digest, "sha256:") {
			hash = strings.TrimPrefix(a.Digest, "sha256:")
			break
		}
	}
	if len(hash) != 64 {
		return fmt.Errorf("missing SHA-256 for %s", asset)
	}
	tmp, err := os.MkdirTemp("", "herodl-font-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	archive := filepath.Join(tmp, asset)
	fmt.Printf("  [*] Downloading %s and verifying SHA-256...\n", f.name())
	if err := verifiedDownload(client, releaseURL(fontRepo, rel.Tag)+asset, hash, archive, 512<<20); err != nil {
		return err
	}
	files, err := extractFonts(archive, fontDir(home), f)
	if err != nil {
		return err
	}
	return register(files)
}

var fontFile = regexp.MustCompile(`(?i)^[a-z0-9]+NerdFont-[a-z0-9_-]+\.(ttf|otf)$`)

func extractFonts(archive, dir string, f font) ([]string, error) {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return nil, err
	}
	defer z.Close()
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}
	stage, err := os.MkdirTemp(dir, ".herodl-font-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stage)
	var files []string
	var total uint64
	for _, entry := range z.File {
		base := path.Base(entry.Name)
		if !entry.Mode().IsRegular() || !fs.ValidPath(entry.Name) || !fontFile.MatchString(base) ||
			!strings.HasPrefix(strings.ToLower(base), strings.ToLower(f.family)+"nerdfont-") {
			continue
		}
		if entry.UncompressedSize64 > 64<<20 || total+entry.UncompressedSize64 > 512<<20 {
			return nil, errors.New("font archive too large")
		}
		total += entry.UncompressedSize64
		rc, err := entry.Open()
		if err != nil {
			return nil, err
		}
		err = writeNew(filepath.Join(stage, base), rc, 0644)
		rc.Close()
		if err != nil {
			return nil, err
		}
		files = append(files, filepath.Join(dir, base))
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no matching files for %s", f.name())
	}
	for _, file := range files {
		if fi, err := os.Lstat(file); err == nil && fi.Mode().IsRegular() {
			continue
		} else if !os.IsNotExist(err) {
			return nil, fmt.Errorf("cannot safely install %s", file)
		}
		if err := os.Rename(filepath.Join(stage, filepath.Base(file)), file); err != nil {
			return nil, err
		}
	}
	return files, nil
}
