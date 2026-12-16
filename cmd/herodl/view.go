package main

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"herodl/internal/traffic"
)

func fit(s string, w int) string {
	s = ansi.Truncate(s, max(0, w), "")
	return s + strings.Repeat(" ", max(0, w-lipgloss.Width(s)))
}
func color(hex, s string) string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(hex)).Render(s)
}
func qty(n float64) string {
	if n < 0 {
		return "?"
	}
	unit := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB"}
	i := 0
	for n >= 1024 && i < len(unit)-1 {
		n /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%.0fB", n)
	}
	return fmt.Sprintf("%.1f%s", n, unit[i])
}
func rate(n float64) string { return qty(n) + "/s" }
func (m *model) theme() Theme {
	if m.page == "picker" && m.prefs.row == 0 {
		return themeByName(m.prefs.options[m.prefs.cursor])
	}
	return themeByName(m.a.cfg.Theme)
}
func (m *model) icon(icon, fallback string) string {
	if m.ascii {
		return fallback
	}
	return icon
}

type geometry struct{ left, right, first, count, stride, rows int }

func (m *model) geometry() geometry {
	g := geometry{stride: 2, rows: m.h - 6, left: m.w - 2}
	if m.a.cfg.Layout == "split" && m.w >= 98 {
		g.right = min(55, m.w*2/5)
		g.left -= g.right + 3
	} else if m.a.cfg.Layout != "minimal" && m.h >= 16 {
		g.rows -= min(11, (m.h-6)/2)
	}
	if m.a.cfg.Layout == "compact" || m.a.cfg.Layout == "minimal" || g.rows < 6 {
		g.stride = 1
	}
	g.count = max(1, g.rows/g.stride)
	g.first = max(0, m.selected-g.count+1)
	return g
}

type hit struct {
	key      string
	from, to int
}

func (m *model) footer() (string, []hit) {
	t := m.theme()
	items := []string{"a Add", "v Paste", "space Pause", "t Speed", "s Settings", "? Help", "q Quit", "g Window", "x Cancel"}
	if m.page != "" {
		items = []string{"esc Back"}
	}
	if m.page == "cancel" {
		items = []string{"y Cancel transfer", "n Keep"}
	}
	if m.page == "files" {
		items = []string{"space Toggle", "a All", "enter Add", "esc Back"}
	}
	if m.page == "license" {
		items = []string{"y Accept", "n Back"}
	}
	if m.page == "speed" {
		items = []string{"enter Run", "s Server", "e Export CSV", "esc Back"}
		if m.speed.stop != nil {
			items = []string{"esc Stop"}
		}
	}
	if m.page == "servers" {
		items = []string{"enter Select", "esc Back"}
	}
	if m.page == "settings" || m.page == "picker" {
		items = []string{"enter Select", "esc Back"}
	}
	if m.field != "" {
		items = []string{"enter Apply", "esc Back"}
	}
	var hits []hit
	line := " "
	for _, s := range items {
		key, title, _ := strings.Cut(s, " ")
		start := lipgloss.Width(line)
		label := color(t.A1, key) + " " + color(t.FG, title)
		if start+lipgloss.Width(label) > m.w {
			break
		}
		if key == "space" {
			key = " "
		}
		hits = append(hits, hit{key, start, start + lipgloss.Width(label)})
		line += label + "  "
	}
	return line, hits
}

func (m *model) list(g geometry) []string {
	t := m.theme()
	lines := []string{color(t.A3, fmt.Sprintf("TRANSFERS  %02d", len(m.jobs)))}
	if len(m.jobs) == 0 {
		lines = append(lines, "", "  "+color(t.A1, m.icon("\uf019", "+")+"  Add a download"), "  "+color(t.FG, "URL  /  Clipboard  /  .txt list"))
	}
	for i := g.first; i < min(g.first+g.count, len(m.jobs)); i++ {
		j := m.jobs[i]
		sel := "  "
		accent := t.FG
		if i == m.selected {
			sel = m.icon("❯ ", "> ")
			accent = t.A1
		}
		state := t.A3
		switch j.Status {
		case "failed":
			state = t.Red
		case "complete":
			state = t.Green
		case "paused", "canceled":
			state = t.Yellow
		}
		pct := fmt.Sprintf("%3d%%", int(fraction(j)*100))
		if j.Total <= 0 && j.Status != "complete" {
			pct = "  --"
		}
		suffix := fit(j.Status, 9) + " " + pct
		if g.left >= 49 {
			suffix += "  " + fit(rate(j.Speed), 11)
		}
		if g.left >= 70 || g.stride == 1 && g.left >= 56 {
			suffix += " avg " + rate(j.Average())
		}
		name := fit(clean(filepath.Base(j.Path)), max(4, g.left-lipgloss.Width(suffix)-3))
		line := color(accent, sel+name) + " " + color(state, suffix)
		if i == m.selected || m.a.cfg.Animations && math.Abs(m.glide-float64(i)) < 0.42 {
			line = lipgloss.NewStyle().Background(lipgloss.Color(t.Selection)).Render(fit(line, g.left))
		}
		lines = append(lines, line)
		if g.stride == 2 {
			x := fraction(j)
			if m.a.cfg.Animations {
				x = m.eased[j.ID]
			}
			w := min(21, max(6, g.left-37))
			n := int(math.Round(x * float64(w)))
			bar := color(state, strings.Repeat(m.icon("━", "#"), n)) + color(t.A2, strings.Repeat(m.icon("─", "-"), w-n))
			lines = append(lines, fmt.Sprintf("  %s  %s / %s  avg %s", bar, qty(float64(j.Done)), qty(float64(j.Total)), rate(j.Average())))
		}
	}
	return lines
}
func (m *model) panel(w int) ([]string, string) {
	t, j := m.theme(), m.job()
	window := []int{60, 300, 3600}[m.window]
	title := []string{"60s", "5m", "1h"}[m.window]
	v := m.a.meter.View(m.last, j.ID, window, max(1, w-5), m.a.cfg.Animations)
	peak := max(traffic.Peak(v.Down), traffic.Peak(v.Up))
	status := fmt.Sprintf(" %s %s  %s %s  Session %s  %s avg %s", m.icon("↓", "DL"), rate(float64(v.Current.Down)), m.icon("↑", "UL"), rate(float64(v.Current.Up)), rate(v.Session), title, rate(v.Average))
	lines := []string{
		color(t.A3, "TRAFFIC   "+title) + "   " + color(t.FG, "0 - "+rate(peak)),
		color(t.Green, " DL  "+traffic.Spark(v.Down, peak, m.ascii)),
		color(t.A1, " UL  "+traffic.Spark(v.Up, peak, m.ascii)),
		"     " + color(t.A2, strings.Repeat(m.icon("─", "-"), max(1, w-5))),
		fmt.Sprintf(" Today %s   Week %s   Month %s", qty(float64(v.Today.Down)), qty(float64(v.Week.Down)), qty(float64(v.Month.Down))),
	}
	if j.ID > 0 {
		eta := "--"
		if j.ETA() > 0 {
			eta = j.ETA().Round(time.Second).String()
		}
		lines = append(lines, color(t.A3, fmt.Sprintf("FILE #%d   ", j.ID))+clean(filepath.Base(j.Path)),
			fmt.Sprintf(" Now %s   Avg %s", rate(j.Speed), rate(j.Average())),
			fmt.Sprintf(" Peak %s   ETA %s   %s", rate(j.Peak), eta, j.Elapsed.Round(time.Second)),
			color(t.A3, "     "+traffic.Spark(v.Job, traffic.Peak(v.Job), m.ascii)),
			" "+clean(filepath.Dir(j.Path)), color(t.Red, clean(j.Error)))
	}
	lines = append(lines, "", color(t.A1, "UPLOAD"), " Today "+qty(float64(v.Today.Up))+"   Week "+qty(float64(v.Week.Up))+"   Month "+qty(float64(v.Month.Up)))
	return lines, status
}
func at(lines []string, i int) string {
	if i < 0 || i >= len(lines) {
		return ""
	}
	return lines[i]
}
func (m *model) screen() []string {
	t := m.theme()
	switch m.page {
	case "settings", "picker":
		return m.settingsView()
	case "changes":
		return []string{color(t.A3, "HERODL   /   "+version), "",
			color(t.Green, m.icon("\uf067", "+")+"  New"), "  Segmented queue and native Ookla HTTP tests", "  Public share checklists and proxy profiles", "",
			color(t.A1, m.icon("\uf0e7", "*")+"  Improved"), "  Live themes, split view and traffic history", "",
			color(t.Yellow, m.icon("\uf0ad", "!")+"  Fixed"), "  Use the directory TLS host for Ookla servers"}
	case "speed", "servers", "license":
		return m.speedView()
	case "files":
		return m.checklist()
	case "cancel":
		return []string{color(t.Yellow, "Cancel download and remove partial data?"), clean(filepath.Base(m.job().Path))}
	case "help":
		return []string{color(t.A1, "HERO  /  CONTROLS"), "",
			"a    Add URL or .txt list    v    Clipboard",
			"j/k  Select transfer         g    Time window",
			"s    Settings                c    Changes",
			"t    Speed test              p    Job proxy",
			"l    Limit (B/s)             b    Segments",
			"n    Rename                  f    Move folder",
			"o    Open file               d    Show folder",
			"x    Cancel                  r    Retry",
			"Space  Pause / resume        q    Quit"}
	}
	return nil
}
func (m *model) View() string {
	if m.w < 1 || m.h < 1 {
		return ""
	}
	if m.w < 30 || m.h < 9 {
		return fit("HeroDL | enlarge terminal", m.w)
	}
	t := m.theme()
	logo := ""
	for i, c := range "HeroDL" {
		hue := t.A1
		if i >= 4 {
			hue = t.A3
		}
		if m.a.cfg.Animations && int(m.last.Sub(m.start).Seconds()*10) == i {
			hue = t.Green
		}
		logo += color(hue, string(c))
	}
	g := m.geometry()
	panelWidth := g.right
	if panelWidth == 0 {
		panelWidth = g.left
	}
	panel, status := m.panel(panelWidth)
	body := m.screen()
	if body == nil {
		body = m.list(g)
		if g.right > 0 {
			var split []string
			for i := 0; i < m.h-5; i++ {
				split = append(split, fit(at(body, i), g.left)+color(t.A2, m.icon(" │ ", " | "))+at(panel, i))
			}
			body = split
		} else if m.a.cfg.Layout != "minimal" {
			for len(body) < g.rows+1 {
				body = append(body, "")
			}
			body = append(body[:g.rows+1], panel...)
		}
	}
	lines := []string{" " + m.icon("\uf0ed  ", "") + logo + "  " + color(t.FG, "v"+version) + "   " + color(t.Green, m.update),
		color(t.A2, strings.Repeat(m.icon("─", "-"), m.w))}
	for i := 0; i < m.h-5; i++ {
		lines = append(lines, " "+at(body, i))
	}
	prompt := " " + color(t.Yellow, m.status)
	if m.status == "" {
		prompt = " " + color(t.FG, clean(m.a.cfg.Dir))
	}
	if m.field != "" {
		status = " " + color(t.A3, strings.ToUpper(m.field))
		prompt = " " + m.input.View()
	}
	footer, _ := m.footer()
	lines = append(lines, color(t.Green, status), prompt, footer)
	base := lipgloss.NewStyle().Background(lipgloss.Color(t.BG)).Foreground(lipgloss.Color(t.FG))
	for i, s := range lines {
		lines[i] = base.Render(fit(s, m.w))
	}
	return strings.Join(lines, "\n")
}
