package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	tea "github.com/charmbracelet/bubbletea"
	"herodl/internal/speed"
	"herodl/internal/store"
	"herodl/internal/traffic"
)

const speedNotice = "Ookla / Speedtest servers: personal, non-commercial use only.\nTerms: https://www.speedtest.net/about/terms\nHeroDL uses an independent HTTP test. Transfers use data."

func consent(in io.Reader) bool {
	sc := bufio.NewScanner(in)
	for sc.Scan() {
		switch sc.Text() {
		case "y":
			return true
		case "n", "\x1b":
			return false
		}
	}
	return false
}
func (a *app) historyPath() string { return filepath.Join(a.base, "speed.json") }
func (a *app) speedCommand(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("speed", flag.ContinueOnError)
	servers := f.Bool("servers", false, "list nearby Ookla servers")
	history := f.Bool("history", false, "print historical JSON")
	csv := f.Bool("csv", false, "export CSV")
	id := f.String("server-id", a.cfg.SpeedID, "nearby ID, auto or cloudflare")
	accept := f.Bool("accept", false, "acknowledge the personal-use notice")
	if err := f.Parse(args); err != nil {
		return err
	}
	if *csv || *history {
		results, err := speed.Load(a.historyPath())
		if err != nil {
			return err
		}
		if *csv {
			return speed.CSV(os.Stdout, results)
		}
		return json.NewEncoder(os.Stdout).Encode(results)
	}
	if !a.cfg.Accepted && (*servers || *id != "cloudflare") {
		fmt.Fprintln(os.Stderr, speedNotice)
		if !*accept {
			fmt.Fprintln(os.Stderr, "Accept? [y/n]")
			if !consent(os.Stdin) {
				return errors.New("speed test canceled")
			}
		}
		a.cfg.Accepted = true
		if err := store.Write(filepath.Join(a.base, "settings.json"), a.cfg); err != nil {
			return err
		}
	}
	if *servers {
		c, err := a.cfg.Proxy.Client("")
		if err != nil {
			return err
		}
		defer c.CloseIdleConnections()
		list, err := speed.Servers(ctx, c)
		if err != nil {
			return err
		}
		for _, s := range list {
			fmt.Printf("%s\t%s\n", s.ID, clean(s.Name))
		}
		return nil
	}
	if *id == "auto" {
		*id = ""
	}
	a.cfg.SpeedID = *id
	last := ""
	r, err := measure(ctx, a.cfg, a.meter, func(p speed.Progress) {
		if p.Stage != last {
			fmt.Fprintln(os.Stderr, p.Stage)
			last = p.Stage
		}
	})
	if err != nil {
		return err
	}
	if err := speed.Save(a.historyPath(), r); err != nil {
		return err
	}
	if err := store.Write(filepath.Join(a.base, "settings.json"), a.cfg); err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(r)
}

func measure(ctx context.Context, cfg settings, meter *traffic.Meter, report func(speed.Progress)) (speed.Result, error) {
	c, err := cfg.Proxy.Client("")
	if err != nil {
		return speed.Result{}, err
	}
	defer c.CloseIdleConnections()
	var prev speed.Progress
	return speed.Run(ctx, c, cfg.SpeedID, func(p speed.Progress) {
		meter.Add(0, p.Down-prev.Down, p.Up-prev.Up)
		prev = p
		report(p)
	})
}

type speedPanel struct {
	progress *atomic.Pointer[speed.Progress]
	stop     context.CancelFunc
	history  []speed.Result
	servers  []speed.Server
	index    int
}
type speedMsg struct {
	history  []speed.Result
	servers  []speed.Server
	err      error
	finished bool
}

func (m *model) openSpeed() tea.Cmd {
	m.page = "speed"
	path := m.a.historyPath()
	return func() tea.Msg {
		h, err := speed.Load(path)
		return speedMsg{history: h, err: err}
	}
}
func (m *model) speedKey(k string) tea.Cmd {
	s := &m.speed
	if m.page == "license" {
		switch k {
		case "y":
			m.a.cfg.Accepted = true
			return tea.Batch(m.persist(), m.openSpeed())
		case "n", "esc":
			m.page = ""
		}
		return nil
	}
	if m.page == "servers" {
		switch k {
		case "esc":
			m.page = "speed"
		case "up", "k":
			s.index = max(0, s.index-1)
		case "down", "j":
			s.index = min(len(s.servers)-1, s.index+1)
		case "enter":
			m.a.cfg.SpeedID = s.servers[s.index].ID
			m.page = "speed"
			return m.persist()
		}
		return nil
	}
	if k == "esc" || k == "q" {
		if s.stop != nil {
			s.stop()
		} else {
			m.page = ""
		}
		return nil
	}
	if s.stop != nil {
		return nil
	}
	cfg, ctx, path, meter := m.a.cfg, m.ctx, m.a.historyPath(), m.a.meter
	switch k {
	case "s":
		m.status = "Fetching nearby servers..."
		return func() tea.Msg {
			list := []speed.Server{{Name: "Automatic"}, {ID: "cloudflare", Name: "Cloudflare"}}
			c, err := cfg.Proxy.Client("")
			if err != nil {
				return notice{err: err}
			}
			defer c.CloseIdleConnections()
			servers, err := speed.Servers(ctx, c)
			return speedMsg{servers: append(list, servers...), err: err}
		}
	case "e":
		base := m.a.base
		return func() tea.Msg {
			h, err := speed.Load(path)
			if err != nil {
				return notice{err: err}
			}
			out := filepath.Join(base, "speed.csv")
			f, err := os.OpenFile(out, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
			if err != nil {
				return notice{err: err}
			}
			return notice{out, errors.Join(speed.CSV(f, h), f.Close())}
		}
	case "enter":
		run, cancel := context.WithCancel(ctx)
		progress := &atomic.Pointer[speed.Progress]{}
		s.stop, s.progress = cancel, progress
		m.status = "Testing..."
		return func() tea.Msg {
			defer cancel()
			r, err := measure(run, cfg, meter, func(p speed.Progress) { progress.Store(&p) })
			if err == nil {
				err = speed.Save(path, r)
			}
			h, e := speed.Load(path)
			return speedMsg{history: h, err: errors.Join(err, e), finished: true}
		}
	}
	return nil
}
func (m *model) speedView() []string {
	s, t := &m.speed, m.theme()
	if m.page == "license" {
		return append(strings.Split(speedNotice, "\n"), "", color(t.Yellow, "Accept? [y/n]"))
	}
	if m.page == "servers" {
		lines := []string{color(t.A3, "NEARBY  /  OOKLA")}
		for i := max(0, s.index-m.h+7); i < len(s.servers); i++ {
			v := s.servers[i]
			name := v.ID + "  " + clean(v.Name)
			if i == s.index {
				name = color(t.A1, "> "+name)
			}
			lines = append(lines, name)
		}
		return lines
	}
	id := m.a.cfg.SpeedID
	if id == "" {
		id = "auto"
	}
	lines := []string{color(t.A3, "SPEED TEST  /  BUILT-IN HTTP") + "   " + clean(id)}
	if s.stop != nil {
		if p := s.progress.Load(); p != nil {
			lines = append(lines, color(t.A1, strings.ToUpper(p.Stage))+"   DL "+qty(float64(p.Down))+"   UL "+qty(float64(p.Up)))
		}
		v := m.a.meter.View(m.last, 0, 60, m.w-9, m.a.cfg.Animations)
		lines = append(lines, color(t.Green, " DL  "+traffic.Spark(v.Down, traffic.Peak(v.Down), m.ascii)), color(t.A1, " UL  "+traffic.Spark(v.Up, traffic.Peak(v.Up), m.ascii)))
	}
	if len(s.history) == 0 {
		return append(lines, "", "No results yet")
	}
	r := s.history[len(s.history)-1]
	lines = append(lines, "", clean(r.Backend+"  /  "+r.Server),
		fmt.Sprintf("Ping %.1f ms   Jitter %.1f ms", r.Ping, r.Jitter),
		color(t.Green, fmt.Sprintf("DL %.2f Mbps", r.Down))+"   "+color(t.A1, fmt.Sprintf("UL %.2f Mbps", r.Up)), "")
	var down, up []float64
	for _, r := range s.history[max(0, len(s.history)-m.w+9):] {
		down = append(down, r.Down)
		up = append(up, r.Up)
	}
	lines = append(lines, color(t.A3, "HISTORY   Mbps"), color(t.Green, " DL  "+traffic.Spark(down, traffic.Peak(down), m.ascii)), color(t.A1, " UL  "+traffic.Spark(up, traffic.Peak(up), m.ascii)))
	for i := len(s.history) - 1; i >= 0 && len(lines) < m.h-5; i-- {
		v := s.history[i]
		lines = append(lines, fmt.Sprintf("%s  %6.1f ms  %8.2f / %-8.2f  %s", v.Time.Local().Format("2006-01-02 15:04"), v.Ping, v.Down, v.Up, clean(v.Server)))
	}
	return lines
}
