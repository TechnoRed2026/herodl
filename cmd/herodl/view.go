package main

import (
	"fmt"
	"math"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/lucasb-eyer/go-colorful"
)

func fit(s string, w int) string {
	s = ansi.Truncate(s, max(0, w), "")
	return s + strings.Repeat(" ", max(0, w-lipgloss.Width(s)))
}

func pair(left, right string, w int) string {
	if lipgloss.Width(right) >= w {
		return fit(left, w)
	}
	return fit(left, w-lipgloss.Width(right)) + right
}

func color(hex, s string) string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(hex)).Render(s)
}

func bold(hex, s string) string {
	return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(hex)).Render(s)
}

func fill(bg, fg, s string) string {
	style := lipgloss.NewStyle().Background(lipgloss.Color(bg)).Foreground(lipgloss.Color(fg))
	// Restore both colors after nested spans, including the text input cursor.
	base, _, _ := strings.Cut(style.Render(" "), " ")
	return style.Render(strings.ReplaceAll(s, "\x1b[0m", "\x1b[0m"+base))
}

func mix(a, b string, amount float64) string {
	left, _ := colorful.Hex(a)
	right, _ := colorful.Hex(b)
	return left.BlendRgb(right, amount).Hex()
}

func (t Theme) dim(s string) string { return color(mix(t.BG, t.FG, .68), s) }
func (t Theme) edge() string        { return mix(t.BG, t.FG, .32) }

func qty(n float64) string {
	if n < 0 {
		return "?"
	}
	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB"}
	i := 0
	for n >= 1024 && i < len(units)-1 {
		n /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%.0fB", n)
	}
	return fmt.Sprintf("%.1f%s", n, units[i])
}

func rate(n float64) string { return qty(n) + "/s" }

func at(lines []string, i int) string {
	if i < 0 || i >= len(lines) {
		return ""
	}
	return lines[i]
}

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

type hit struct {
	x, y, w, h int
	key        string
	index      int
}

func (b hit) contains(x, y int) bool {
	return x >= b.x && x < b.x+b.w && y >= b.y && y < b.y+b.h
}

// Each render describes both the terminal cells and their mouse targets.
type screen struct {
	*model
	t           Theme
	lines       []string
	hits        []hit
	top, bottom int // body bounds, bottom exclusive
	noticeRow   int
}

func (s *screen) target(b hit) bool {
	s.hits = append(s.hits, b)
	return b.contains(s.mouseX, s.mouseY)
}

func (s *screen) center(y int, line string) {
	if y >= s.top && y < s.bottom {
		s.lines[y] = strings.Repeat(" ", max(0, (s.w-lipgloss.Width(line))/2)) + line
	}
}

func (s *screen) rule(w int) string {
	return color(s.t.edge(), strings.Repeat(s.icon("─", "-"), max(0, w)))
}

func (s *screen) logo(line string, row int) string {
	t := s.t
	var out strings.Builder
	chars := []rune(line)
	for i, r := range chars {
		p := float64(i) / float64(len(chars)-1)
		hue := mix(t.A1, t.A2, min(1, p*2))
		if p > .5 {
			hue = mix(t.A2, t.A3, 2*p-1)
		}
		if s.a.cfg.Animations {
			d := math.Abs(p + float64(row)*.04 - s.last.Sub(s.start).Seconds()*1.45)
			if d < .14 {
				hue = mix(hue, t.FG, 1-d/.14)
			}
		}
		out.WriteString(bold(hue, string(r)))
	}
	return out.String()
}

func (s *screen) updateLabel() string {
	switch s.update {
	case "up to date":
		return color(s.t.Green, s.icon("\uf00c ", "")+s.update)
	case "update available":
		return color(s.t.Yellow, s.icon("\uf019 ", "")+s.update)
	case "":
		return s.t.dim("checking for updates...")
	default:
		return s.t.dim(s.update)
	}
}

var wordmark = []string{"█ █ █▀▀ █▀█ █▀█  █▀▄ █  ", "█▀█ ██▄ █▀▄ █▄█  █▄▀ █▄▄"}

func (s *screen) header() {
	t, c := s.t, s.a.cfg
	if c.Layout == "minimal" || c.Layout == "compact" || s.ascii || s.h < 20 || s.w < 66 {
		brand := bold(t.A1, "Hero") + bold(t.A3, "DL") + t.dim("  v"+version)
		label := s.updateLabel()
		if lipgloss.Width(brand+label)+4 > s.w {
			label = ""
		}
		s.lines[0] = " " + pair(brand, label, s.w-2)
		s.top = 1
	} else {
		s.lines[1] = "  " + s.logo(wordmark[0], 0) + "    " + bold(t.FG, "Download Manager") + t.dim("  v"+version+"  ·  "+runtime.GOOS)
		s.lines[2] = "  " + s.logo(wordmark[1], 1) + "    " + s.updateLabel()
		s.top = 4
	}
}

func (s *screen) actions() []string {
	if s.field != "" {
		if s.field == "add" {
			return []string{"enter Download", "esc Back"}
		}
		return []string{"enter Apply", "esc Back"}
	}
	back := []string{"esc Back"}
	switch s.page {
	case "traffic":
		return []string{"esc Back", "g Window"}
	case "license":
		return []string{"y Accept", "n Back"}
	case "cancel":
		return []string{"y Cancel transfer", "n Keep"}
	case "speed":
		if s.speed.stop != nil {
			return []string{"esc Stop"}
		}
		if len(s.speed.history) == 0 && s.bottom-s.top >= 9 {
			return back
		}
		return []string{"enter Run test", "s Server", "esc Back", "e Export CSV"}
	case "servers", "settings", "picker":
		return []string{"enter Select", "esc Back"}
	case "files":
		return []string{"space Toggle", "enter Add", "esc Back", "a All"}
	case "":
		items := []string{"a Add", "v Paste"}
		if len(s.jobs) > 0 {
			switch s.job().Status {
			case "complete":
				items = append(items, "o Open", "d Folder")
			case "failed", "canceled":
				items = append(items, "r Retry")
			case "paused":
				items = append(items, "space Resume")
			default:
				items = append(items, "space Pause")
			}
			items = append(items, "? Keys", "s Settings", "t Speed test", "q Quit", "G Traffic", "g Window")
			if j := s.job(); j.Status != "complete" && j.Status != "canceled" {
				items = append(items, "x Cancel")
			}
			return items
		}
		return []string{"t Speed test", "s Settings", "? Keys", "c Changes", "q Quit", "G Graph"}
	}
	return back
}

func (s *screen) buttons(y int, items []string, primary bool) {
	t := s.t
	gap := "   "
	if s.w < 86 {
		gap = " "
	}
	width := 0
	var buttons []hit
	for _, item := range items {
		key, _, _ := strings.Cut(item, " ")
		w := lipgloss.Width(item) + 2
		if width+w > s.w-2 {
			break
		}
		if key == "space" {
			key = " "
		}
		buttons = append(buttons, hit{width, y, w, 1, key, 0})
		width += w + len(gap)
	}
	left := max(0, (s.w-width+len(gap))/2)
	var labels []string
	for i, b := range buttons {
		b.x += left
		key, label, _ := strings.Cut(items[i], " ")
		kbg, kfg := mix(t.BG, t.A2, .30), t.FG
		if s.target(b) || primary && i == 0 {
			kbg, kfg = t.A3, t.BG
			label = bold(t.A3, label)
		}
		labels = append(labels, fill(kbg, kfg, " "+key+" ")+" "+label)
	}
	s.lines[y] = strings.Repeat(" ", left) + strings.Join(labels, gap)
}

func (s *screen) render() {
	empty := s.page == "" && len(s.jobs) == 0 && (s.field == "" || s.field == "add")
	s.noticeRow = s.h - 2
	if s.h >= 20 {
		s.noticeRow--
	}
	s.bottom = s.noticeRow
	if !empty {
		s.header()
	}
	if s.h >= 15 {
		s.bottom--
		s.lines[s.bottom] = " " + s.rule(s.w-2)
	}
	switch {
	case empty || s.field != "":
		s.composer(empty)
	case s.page == "":
		s.transfers()
	case s.page == "traffic":
		s.trafficView()
	default:
		s.pageView()
	}
	if s.field == "add" && s.addError != "" {
		s.lines[s.noticeRow] = " " + color(s.t.Yellow, s.addError)
	} else if s.status != "" && s.field == "" {
		s.lines[s.noticeRow] = " " + color(s.t.Yellow, clean(s.status))
	}
	s.buttons(s.noticeRow+1, s.actions(), false)
}

func (m *model) View() string {
	if m.w < 1 || m.h < 1 {
		return ""
	}
	m.hits = nil
	if m.w < 30 || m.h < 9 {
		return fit("HeroDL | enlarge terminal", m.w)
	}
	s := screen{model: m, t: m.theme(), lines: make([]string, m.h)}
	s.render()
	m.hits = s.hits
	for i, line := range s.lines {
		s.lines[i] = fill(s.t.BG, s.t.FG, fit(line, s.w))
	}
	return strings.Join(s.lines, "\n")
}

var largeLogo = []string{
	"██  ██ ██████ █████▄ ▄████▄  █████▄ ██    ",
	"██  ██ ██     ██  ██ ██  ██  ██  ██ ██    ",
	"██████ ████   █████▀ ██  ██  ██  ██ ██    ",
	"██  ██ ██     ██ ▀█▄ ██  ██  ██  ██ ██    ",
	"██  ██ ██████ ██  ██ ▀████▀  █████▀ ██████",
}

func (m *model) fieldWidth() int { return min(66, m.w-4) }

func (s *screen) composer(empty bool) {
	t, c := s.t, s.a.cfg
	w := s.fieldWidth()
	h := s.bottom - s.top
	var logo []string
	if empty {
		if !s.ascii && c.Layout != "minimal" && h >= 12 {
			logo = wordmark
			if h >= 17 && s.w >= 52 && c.Layout != "compact" {
				logo = largeLogo
			}
		} else {
			logo = []string{"HeroDL"}
		}
	}
	y := s.top + max(0, (h-len(logo)-8)/2)
	for i, line := range logo {
		s.center(y, s.logo(line, i))
		y++
	}
	if empty && h >= 9 {
		if h >= 19 {
			y++
		}
		s.center(y, t.dim("v"+version+s.icon("   ·   ", "   |   "))+s.updateLabel())
		y += 2
	}
	label, field := s.field, ""
	add := label == "add" || label == ""
	if add {
		label = "New download"
	} else {
		label = strings.ToUpper(label[:1]) + label[1:]
		if label == "Limit" {
			label = "Speed limit (B/s)"
		}
	}
	accent := t.A2
	if s.field == "" {
		if s.target(hit{(s.w - w) / 2, y, w, 3, "a", 0}) {
			accent = t.A3
		}
		field = t.dim(s.icon("\uf0c1  ", "") + "URL or .txt file")
	} else {
		accent = t.A3
		field = s.input.View()
	}
	line := s.icon("─", "-")
	s.center(y, color(accent, s.icon("╭─ ", "+- "))+bold(t.FG, label)+color(accent, " "+strings.Repeat(line, max(0, w-5-lipgloss.Width(label)))+s.icon("╮", "+")))
	side := color(accent, s.icon("│", "|"))
	s.center(y+1, side+" "+fit(field, w-4)+" "+side)
	s.center(y+2, color(accent, s.icon("╰", "+")+strings.Repeat(line, w-2)+s.icon("╯", "+")))
	if add {
		folder := t.dim(s.icon("\uf07b  ", "To  ") + clean(c.Dir))
		segments := ""
		if w >= 40 {
			segments = t.dim(fmt.Sprintf("  %d segments", c.Segments))
		}
		s.center(y+3, pair(folder, segments, w-4))
	} else if s.page == "" {
		s.center(y+3, t.dim(clean(filepath.Base(s.job().Path))))
	}
	if empty && s.field == "" {
		s.buttons(min(s.bottom-1, y+5), []string{"a Add URL", "v Paste"}, true)
	}
}
