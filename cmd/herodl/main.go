package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/atotto/clipboard"
	"github.com/gofrs/flock"
	"golang.org/x/term"
	"herodl/internal/proxy"
	"herodl/internal/resolve"
	"herodl/internal/setup"
	"herodl/internal/store"
	"herodl/internal/traffic"
	"herodl/internal/transfer"
)

var version, build = "0.1.4", "dev"

const usage = `HeroDL
  herodl [--no-icons]           interactive manager
  herodl get [flags] URL...     download files or a .txt list
  herodl add [flags] URL...     queue without starting
  herodl run | list [--json]
  herodl pause|resume|cancel|retry|open|show ID
  herodl rename|folder ID VALUE
  herodl speed [--servers | --server-id ID | --csv | --history] [--accept]
  herodl install | update [--source | --release] | font [--list]
  flags: --dir DIR --name FILE --segments N --jobs N --limit BPS
         --global-limit BPS --sha256 HEX --clipboard --proxy NAME
  herodl proxy list | test [NAME] | use NAME | add NAME URL | bypass HOSTS`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "herodl:", clean(err.Error()))
		os.Exit(1)
	}
}
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

type settings struct {
	Font          string       `json:"font_family"`
	Notifications bool         `json:"notifications"`
	SpeedID       string       `json:"speed_server"`
	Accepted      bool         `json:"speed_notice_accepted"`
	Dir           string       `json:"folder"`
	Segments      int          `json:"segments"`
	Jobs          int          `json:"concurrent"`
	Limit         int64        `json:"speed_limit"`
	Theme         string       `json:"theme"`
	Layout        string       `json:"layout"`
	Animations    bool         `json:"animations"`
	Proxy         proxy.Config `json:"proxy"`
}
type app struct {
	base  string
	cfg   settings
	q     *transfer.Queue
	meter *traffic.Meter
}

func (a *app) options() transfer.Options {
	m := a.meter
	return transfer.Options{Max: a.cfg.Jobs, Limit: a.cfg.Limit, Client: a.cfg.Proxy.Client, Refresh: refresh, Traffic: func(id int, n int64) { m.Add(id, n, 0) }}
}
func (a *app) load() error {
	base := os.Getenv("HERODL_CONFIG")
	if base == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		base = filepath.Join(dir, "herodl")
	}
	a.base = base
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	a.cfg = settings{Dir: filepath.Join(home, "Downloads"), Segments: 8, Jobs: 3, Theme: "hero", Layout: "split", Animations: true}
	a.cfg.Font = "JetBrainsMono Nerd Font"
	a.cfg.Notifications = true
	a.cfg.Proxy.Default = "system"
	if err := store.Read(filepath.Join(base, "settings.json"), &a.cfg); err != nil {
		return err
	}
	if a.cfg.Jobs < 1 || a.cfg.Jobs > 32 || a.cfg.Segments < 1 || a.cfg.Segments > 32 || a.cfg.Limit < 0 {
		return errors.New("invalid concurrency or speed limit in settings.json")
	}
	return os.MkdirAll(base, 0700)
}
func run(args []string) (result error) {
	if len(args) == 0 {
		args = []string{"tui"}
	}
	cmd, args := args[0], args[1:]
	switch cmd {
	case "--version", "version":
		fmt.Println("herodl", version, build)
		return nil
	case "--help", "-h", "help":
		fmt.Println(usage)
		return nil
	}
	a := &app{}
	if err := a.load(); err != nil {
		return err
	}
	if cmd == "install" || cmd == "update" || cmd == "font" {
		client, err := a.cfg.Proxy.Client("")
		if err != nil {
			return err
		}
		defer client.CloseIdleConnections()
		return setup.Run(cmd, args, client)
	}
	lock := flock.New(filepath.Join(a.base, "queue.lock"))
	ok, err := lock.TryLock()
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("HeroDL is already managing this queue; use the open manager")
	}
	defer lock.Unlock()
	a.meter, err = traffic.Load(filepath.Join(a.base, "traffic.json"))
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, a.meter.Save()) }()
	a.q, err = transfer.Load(filepath.Join(a.base, "queue.json"), a.options())
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, a.q.Close()) }()
	if strings.HasPrefix(cmd, "https://") || strings.HasPrefix(cmd, "http://") {
		args = append([]string{cmd}, args...)
		cmd = "get"
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	switch cmd {
	case "speed":
		return a.speedCommand(ctx, args)
	case "proxy":
		return a.proxyCommand(ctx, args)
	case "tui", "--no-icons":
		return dashboard(ctx, a, cmd == "--no-icons" || len(args) > 0 && args[0] == "--no-icons")
	case "list":
		if len(args) > 0 && args[0] == "--json" {
			jobs := a.q.Jobs()
			for i := range jobs {
				jobs[i].URL = ""
				jobs[i].Source = ""
				jobs[i].Proxy = ""
			}
			return json.NewEncoder(os.Stdout).Encode(jobs)
		}
		for _, j := range a.q.Jobs() {
			printJob(j)
		}
		return nil
	case "get", "add":
		f := flag.NewFlagSet(cmd, flag.ContinueOnError)
		var r transfer.Request
		f.StringVar(&r.Proxy, "proxy", "", "proxy name, URL, system or none")
		f.IntVar(&r.Segments, "segments", a.cfg.Segments, "connections per file")
		f.IntVar(&a.cfg.Jobs, "jobs", a.cfg.Jobs, "concurrent files")
		f.Int64Var(&r.Limit, "limit", 0, "bytes/sec per file")
		f.Int64Var(&a.cfg.Limit, "global-limit", a.cfg.Limit, "bytes/sec in total")
		f.StringVar(&r.SHA256, "sha256", "", "expected checksum")
		f.StringVar(&a.cfg.Dir, "dir", a.cfg.Dir, "destination folder")
		name := f.String("name", "", "output filename")
		clip := f.Bool("clipboard", false, "read clipboard")
		if err := f.Parse(args); err != nil {
			return err
		}
		if a.cfg.Jobs < 1 || a.cfg.Jobs > 32 || a.cfg.Limit < 0 {
			return errors.New("invalid jobs or limit")
		}
		input := f.Args()
		if *clip {
			raw, err := clipboard.ReadAll()
			if err != nil {
				return err
			}
			input = append(input, raw)
		}
		if err := validateProxy(a.cfg.Proxy, r.Proxy); err != nil {
			return err
		}
		requests, err := prepare(ctx, input, a.cfg, *name, r, "")
		if errors.Is(err, resolve.ErrPassword) && term.IsTerminal(int(os.Stdin.Fd())) {
			fmt.Fprint(os.Stderr, "Folder password: ")
			pass, e := term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Fprintln(os.Stderr)
			if e != nil {
				return e
			}
			requests, err = prepare(ctx, input, a.cfg, *name, r, string(pass))
			clear(pass)
		}
		if err != nil {
			return err
		}
		ids, err := a.q.Add(requests)
		if err != nil {
			return err
		}
		if cmd == "add" {
			fmt.Println("queued", ids)
			return nil
		}
	case "run":
	case "resume", "retry", "pause", "cancel", "rename", "folder", "open", "show":
		if len(args) < 1 {
			return errors.New("expected job ID")
		}
		id, err := strconv.Atoi(args[0])
		if err != nil {
			return err
		}
		if cmd == "open" || cmd == "show" {
			for _, j := range a.q.Jobs() {
				if j.ID == id {
					return openJob(j, cmd == "show")
				}
			}
			return errors.New("unknown job")
		}
		if err = a.q.Action(id, cmd, strings.Join(args[1:], " ")); err != nil {
			return err
		}
		if cmd != "resume" && cmd != "retry" {
			return nil
		}
	default:
		return fmt.Errorf("unknown command %q; run herodl help", cmd)
	}
	wanted := map[int]bool{}
	for _, j := range a.q.Jobs() {
		if j.Status == "queued" {
			wanted[j.ID] = true
		}
	}
	a.q.Start(a.options())
	done := make(chan struct{})
	go func() { a.q.Wait(); close(done) }()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-done:
	}
	for _, j := range a.q.Jobs() {
		if wanted[j.ID] {
			printJob(j)
			if j.Status != "complete" {
				result = errors.New("one or more downloads failed")
			}
		}
	}
	return result
}
func printJob(j transfer.Job) {
	fmt.Printf("%d\t%s\t%s\t%d/%d\t%.0f B/s avg\t%s\n", j.ID, j.Status, clean(j.Path), j.Done, j.Total, j.Average(), clean(j.Error))
}
func openJob(j transfer.Job, folder bool) error {
	target := j.Path
	if folder {
		target = filepath.Dir(target)
	} else if j.Status != "complete" {
		return errors.New("file not complete")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	program := "xdg-open"
	switch runtime.GOOS {
	case "darwin":
		program = "open"
	case "windows":
		program = "explorer.exe"
	}
	return exec.CommandContext(ctx, program, target).Run()
}

func trimSource(s string) string {
	// Clipboard text can include a BOM or invisible direction marks.
	return strings.TrimFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.Is(unicode.Cf, r) || r == '"' || r == '\''
	})
}

func unwrapPaste(s string) string {
	s = trimSource(s)
	for _, esc := range []string{"\x1b", ""} {
		start, end := esc+"[200~", esc+"[201~"
		if strings.HasPrefix(s, start) && strings.HasSuffix(s, end) {
			return trimSource(s[len(start) : len(s)-len(end)])
		}
	}
	return s
}

var bareDomain = regexp.MustCompile(`(?i)^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

func sourceURL(raw string) string {
	raw = unwrapPaste(raw)
	if strings.HasPrefix(raw, "<") && strings.HasSuffix(raw, ">") {
		raw = trimSource(raw[1 : len(raw)-1])
	}
	// A second scheme alone may belong to a nested URL or a signed query.
	if mid := len(raw) / 2; raw[:mid] == raw[mid:] {
		raw = raw[:mid]
	}
	// Some address bars omit the scheme. Require a domain and a path so
	// ordinary words and filenames don't become network destinations.
	hostPath := strings.TrimPrefix(raw, "//")
	if host, _, ok := strings.Cut(hostPath, "/"); ok && strings.Contains(host, ".") {
		candidate := "https://" + hostPath
		u, err := url.Parse(candidate)
		if err == nil && u.User == nil && u.Path != "" && bareDomain.MatchString(u.Hostname()) {
			return candidate
		}
	}
	return raw
}

func sources(inputs []string) ([]string, error) {
	var urls []string
	for _, input := range inputs {
		input = unwrapPaste(input)
		lower := strings.ToLower(input)
		if strings.HasSuffix(lower, ".txt") && !strings.HasPrefix(lower, "http://") &&
			!strings.HasPrefix(lower, "https://") && !strings.HasPrefix(input, "//") {
			name := strings.ReplaceAll(input, `\ `, " ")
			if u, err := url.Parse(name); err == nil && u.Scheme == "file" {
				name = u.Path
			}
			st, err := os.Stat(name)
			if err == nil {
				if !st.Mode().IsRegular() || st.Size() > 2<<20 {
					return nil, errors.New("expected a list file under 2 MiB")
				}
				data, err := os.ReadFile(name)
				if err != nil {
					return nil, err
				}
				input = string(data)
			} else {
				// Prefer a real local list, but a pasted URL can also end in .txt.
				first := sourceURL(strings.Fields(input)[0])
				if !strings.HasPrefix(first, "https://") && !strings.HasPrefix(first, "http://") {
					return nil, errors.New("cannot open .txt list; check the file path")
				}
			}
		}
		for _, line := range strings.Split(input, "\n") {
			line = trimSource(line)
			if strings.HasPrefix(line, "#") {
				continue
			}
			for _, raw := range strings.Fields(line) {
				raw = sourceURL(raw)
				if raw == "" {
					continue
				}
				urls = append(urls, raw)
			}
		}
	}
	if len(urls) == 0 {
		return nil, errors.New("enter an HTTP(S) URL or .txt file")
	}
	return urls, nil
}
func filename(s string) string {
	s = strings.Trim(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`\/:*?"<>|`, r) {
			return '_'
		}
		return r
	}, s), " .")
	if !filepath.IsLocal(s) || s == "" {
		return "download"
	}
	return s
}
func prepare(ctx context.Context, input []string, cfg settings, name string, base transfer.Request, password string) ([]transfer.Request, error) {
	urls, err := sources(input)
	if err != nil {
		return nil, err
	}
	client, err := cfg.Proxy.Client(base.Proxy)
	if err != nil {
		return nil, err
	}
	defer client.CloseIdleConnections()
	resolver := resolve.New(ctx, client, password)
	var out []transfer.Request
	for i, raw := range urls {
		files, err := resolver.Resolve(raw)
		if err != nil {
			if len(urls) > 1 && errors.Is(err, resolve.ErrInvalidURL) {
				return nil, fmt.Errorf("Link %d: %w; check for extra spaces", i+1, resolve.ErrInvalidURL)
			}
			return nil, err
		}
		if (len(urls) > 1 || len(files) > 1) && (name != "" || base.SHA256 != "") {
			return nil, errors.New("--name and --sha256 require one file")
		}
		for _, file := range files {
			r := base
			n := file.Name
			if name != "" {
				n = name
			}
			if r.SHA256 == "" {
				r.SHA256 = file.SHA256
			} else if file.SHA256 != "" && !strings.EqualFold(file.SHA256, r.SHA256) {
				return nil, errors.New("conflicting checksums")
			}
			r.URL, r.Path, r.Size, r.Headers = file.URL, filepath.Join(cfg.Dir, filename(n)), file.Size, file.Headers
			if file.URL != strings.SplitN(raw, "#", 2)[0] || len(file.Headers) > 0 {
				r.Source, r.SourceName = raw, file.Name
				if r.Headers == nil {
					r.Headers = make(map[string][]string)
				}
			}
			if err := r.Validate(); err != nil {
				return nil, err
			}
			out = append(out, r)
		}
	}
	return out, nil
}
