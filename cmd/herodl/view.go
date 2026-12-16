package main

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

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

// rpad right-aligns s in w cells.
func rpad(s string, w int) string {
	s = ansi.Truncate(s, max(0, w), "")
	return strings.Repeat(" ", max(0, w-lipgloss.Width(s))) + s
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
func (t Theme) edge() string        { return mix(t.BG, t.FG, .26) }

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
		return fmt.Sprintf("%.0f B", n)
	}
	return fmt.Sprintf("%.1f %s", n, units[i])
}

func rate(n float64) string { return qty(n) + "/s" }

// dur formats a duration in at most two units.
func dur(d time.Duration) string {
	d = d.Round(time.Second)
	switch {
	case d <= 0:
		return "0s"
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d/time.Second))
	case d < time.Hour:
		return fmt.Sprintf("%dm%02ds", int(d/time.Minute), int(d%time.Minute/time.Second))
	case d < 100*time.Hour:
		return fmt.Sprintf("%dh%02dm", int(d/time.Hour), int(d%time.Hour/time.Minute))
	}
	return fmt.Sprintf("%dd%02dh", int(d/(24*time.Hour)), int(d%(24*time.Hour)/time.Hour))
}

// joinFit keeps as many parts as fit in w cells.
func joinFit(parts []string, sep string, w int) string {
	out := ""
	for i, p := range parts {
		next := p
		if i > 0 {
			next = out + sep + p
		}
		if lipgloss.Width(next) > w {
			break
		}
		out = next
	}
	return out
}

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
	px          int // horizontal margin of the body
	live        struct{ down, up float64 }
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

// seconds since the dashboard opened; drives every time-based effect.
func (s *screen) clock() float64 { return s.last.Sub(s.start).Seconds() }

func (s *screen) logo(line string, row int) string {
	t := s.t
	var out strings.Builder
	chars := []rune(line)
	for i, r := range chars {
		p := float64(i) / float64(max(1, len(chars)-1))
		hue := mix(t.A1, t.A2, min(1, p*2))
		if p > .5 {
			hue = mix(t.A2, t.A3, 2*p-1)
		}
		if s.a.cfg.Animations {
			d := math.Abs(p + float64(row)*.04 - s.clock()*1.45)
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
		return color(s.t.Green, s.icon(" ", "")+s.update)
	case "update available":
		return color(s.t.Yellow, s.icon(" ", "")+s.update)
	case "":
		return s.t.dim("checking for updates...")
	default:
		return s.t.dim(s.update)
	}
}

type tab struct{ key, name string }

var tabs = []tab{{"1", "Downloads"}, {"2", "Traffic"}, {"3", "Speed test"}, {"4", "Settings"}}

func tabOf(page string) int {
	switch page {
	case "", "cancel", "files":
		return 0
	case "traffic":
		return 1
	case "speed", "servers", "license":
		return 2
	case "settings", "picker":
		return 3
	}
	return -1
}

type barMode struct {
	tabs     int // 0 none, 1 active only, 2 all
	nums     bool
	down, up bool
	version  bool
}

// topBar draws the single row of chrome: brand, page tabs and live speed.
func (s *screen) topBar() {
	t, c := s.t, s.a.cfg
	surface := t.surface()
	active := tabOf(s.page)
	build := func(m barMode, probe bool) (string, int) {
		var b strings.Builder
		x := 0
		write := func(text string) {
			b.WriteString(text)
			x += lipgloss.Width(text)
		}
		write(" ")
		write(s.logo("HeroDL", 0))
		if m.tabs > 0 {
			write("   ")
			for i, tb := range tabs {
				if m.tabs == 1 && i != max(0, active) {
					continue
				}
				name := tb.name
				width := lipgloss.Width(name) + 2
				if m.nums {
					width += 2
				}
				hover := false
				if !probe {
					hover = s.target(hit{x, 0, width, 1, tb.key, 0})
				}
				label := " " + name + " "
				if m.nums {
					label = " " + tb.key + " " + name + " "
				}
				switch {
				case i == active:
					text := bold(t.FG, name)
					if m.nums {
						text = bold(t.accent(), tb.key) + " " + text
					}
					write(fill(t.pill(), t.FG, " "+text+" "))
				case hover:
					write(fill(t.lift(), t.FG, label))
				default:
					if m.nums {
						write(color(t.faint(), " "+tb.key+" ") + color(mix(t.BG, t.FG, .7), name+" "))
					} else {
						write(color(mix(t.BG, t.FG, .7), label))
					}
				}
			}
		}
		var right []string
		speed := func(arrow, hue string, n float64) string {
			if n <= 0 {
				return t.dim(rpad(arrow+rate(n), 14))
			}
			return rpad(color(hue, arrow)+rate(n), 14)
		}
		if m.down {
			right = append(right, speed(s.icon("↓ ", "D "), t.A3, s.live.down))
		}
		if m.up {
			right = append(right, speed(s.icon("↑ ", "U "), t.A1, s.live.up))
		}
		if m.version {
			v := t.dim("v" + version)
			if s.update == "update available" {
				v = color(t.Yellow, s.icon("● ", "* ")+"update ") + v
			}
			right = append(right, v)
		}
		tail := strings.Join(right, "   ")
		gap := s.w - x - lipgloss.Width(tail) - 2
		if gap < 1 {
			return "", s.w + 1
		}
		write(strings.Repeat(" ", gap) + tail + " ")
		return b.String(), x
	}
	modes := []barMode{
		{2, c.Layout != "compact" && s.w >= 104, true, true, true},
		{2, false, true, true, true},
		{2, false, true, true, false},
		{1, false, true, true, false},
		{1, false, true, false, false},
		{1, false, false, false, false},
	}
	for i := range modes {
		if c.Layout == "minimal" {
			modes[i].tabs = 0
			modes[i].nums = false
		}
	}
	line := ""
	for _, m := range modes {
		if _, w := build(m, true); w <= s.w {
			line, _ = build(m, false)
			break
		}
	}
	if line == "" {
		line, _ = build(barMode{}, false)
	}
	s.lines[0] = fill(surface, t.FG, fit(line, s.w))
	s.top = 1
	if s.h >= 18 && c.Layout != "minimal" && c.Layout != "compact" {
		s.top = 2
	}
}

// A hint is written "key Label". The key is shown as a glyph where one exists.
func (s *screen) keycap(key string) string {
	switch key {
	case "enter":
		return s.icon("↵", "enter")
	case "↑↓":
		return s.icon("↑↓", "up/dn")
	}
	return key
}

func (s *screen) actions() (left, right []string) {
	right = []string{"? Help", "q Quit"}
	if s.field != "" {
		if s.field == "add" {
			return []string{"enter Download", "esc Back"}, nil
		}
		return []string{"enter Apply", "esc Back"}, nil
	}
	list := []string{"↑↓ Move", "enter Select", "esc Back"}
	switch s.page {
	case "traffic":
		return []string{"g Time range", "esc Back"}, right[1:]
	case "license":
		return []string{"y Accept", "n Back"}, nil
	case "cancel":
		return []string{"y Cancel transfer", "n Keep"}, nil
	case "speed":
		if s.speed.stop != nil {
			return []string{"esc Stop"}, nil
		}
		if len(s.speed.history) == 0 && s.bottom-s.top >= 9 {
			return []string{"esc Back"}, nil
		}
		return []string{"enter Run test", "s Server", "e Export CSV", "esc Back"}, nil
	case "servers", "settings", "picker":
		return list, nil
	case "files":
		return []string{"space Toggle", "a All", "enter Add", "esc Back"}, nil
	case "help", "changes":
		return []string{"↑↓ Scroll", "esc Back"}, nil
	case "":
		if len(s.jobs) == 0 {
			return []string{"t Speed test", "s Settings", "c Changes"}, right
		}
		left = []string{"a Add", "v Paste"}
		switch s.job().Status {
		case "complete":
			left = append(left, "o Open", "d Folder")
		case "failed", "canceled":
			left = append(left, "r Retry")
		case "paused":
			left = append(left, "space Resume")
		default:
			left = append(left, "space Pause")
		}
		if j := s.job(); j.Status != "complete" && j.Status != "canceled" {
			left = append(left, "x Cancel")
		}
		if s.a.cfg.Layout == "minimal" {
			left = append(left, "t Speed test", "s Settings")
		}
		return left, right
	}
	return []string{"esc Back"}, nil
}

// hints draws the bottom bar: keys that apply here on the left, global keys
// on the right. Every hint is also a mouse target.
func (s *screen) hints(y int, left, right []string) {
	t := s.t
	gap := "   "
	if s.w < 70 {
		gap = "  "
	}
	type item struct {
		key, label, send string
		width            int
	}
	parse := func(raw string) item {
		key, label, _ := strings.Cut(raw, " ")
		send := key
		switch key {
		case "space":
			send = " "
		case "↑↓":
			send = ""
		}
		shown := s.keycap(key)
		return item{shown, label, send, lipgloss.Width(shown) + 1 + lipgloss.Width(label)}
	}
	var r []item
	rw := 0
	for _, raw := range right {
		it := parse(raw)
		r = append(r, it)
		rw += it.width + len(gap)
	}
	if rw > s.w/2 {
		r, rw = nil, 0
	}
	limit := s.w - 2 - rw
	var l []item
	used := 0
	for _, raw := range left {
		it := parse(raw)
		if used+it.width > limit {
			break
		}
		l = append(l, it)
		used += it.width + len(gap)
	}
	var line strings.Builder
	x := 2
	line.WriteString("  ")
	emit := func(group []item, x0 int) string {
		var out []string
		x := x0
		for _, it := range group {
			hover := false
			if it.send != "" {
				hover = s.target(hit{x, y, it.width, 1, it.send, 0})
			}
			label := color(t.faint(), it.label)
			key := bold(t.accent(), it.key)
			if hover {
				label, key = color(t.FG, it.label), bold(t.FG, it.key)
			}
			out = append(out, key+" "+label)
			x += it.width + len(gap)
		}
		return strings.Join(out, gap)
	}
	line.WriteString(emit(l, x))
	if len(r) > 0 {
		start := s.w - 2 - (rw - len(gap))
		pad := start - lipgloss.Width(line.String())
		if pad < 1 {
			pad = 1
		}
		line.WriteString(strings.Repeat(" ", pad) + emit(r, start))
	}
	s.lines[y] = fill(t.surface(), t.FG, fit(line.String(), s.w))
}

// status shows the latest notice, or a summary of the queue.
func (s *screen) statusRow(summary, tail string) {
	t := s.t
	switch {
	case s.field == "add" && s.addError != "":
		s.lines[s.noticeRow] = " " + strings.Repeat(" ", s.px-1) + color(t.Yellow, s.addError)
	case s.status != "" && s.field == "":
		s.lines[s.noticeRow] = " " + strings.Repeat(" ", s.px-1) + color(t.Yellow, s.icon("● ", "* ")+clean(s.status))
	default:
		w := s.w - 2*s.px
		if lipgloss.Width(summary+tail)+3 > w {
			tail = ""
		}
		s.lines[s.noticeRow] = strings.Repeat(" ", s.px) + pair(summary, tail, w)
	}
}

func (s *screen) render() {
	empty := s.page == "" && len(s.jobs) == 0 && (s.field == "" || s.field == "add")
	s.px = 1
	if s.w >= 90 {
		s.px = 2
	}
	s.noticeRow = s.h - 2
	s.bottom = s.noticeRow
	if !empty {
		d := s.a.meter.View(s.last, 0, 2, 1, false)
		s.live.down, s.live.up = float64(d.Current.Down), float64(d.Current.Up)
		s.topBar()
	}
	handled := false
	switch {
	case empty || s.field != "":
		s.composer(empty)
	case s.page == "":
		s.transfers()
		handled = true
	case s.page == "traffic":
		s.trafficView()
		handled = true
	default:
		s.pageView()
	}
	if !handled {
		s.statusRow("", "")
	}
	left, right := s.actions()
	s.hints(s.h-1, left, right)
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

var wordmark = []string{"█ █ █▀▀ █▀█ █▀█  █▀▄ █  ", "█▀█ ██▄ █▀▄ █▄█  █▄▀ █▄▄"}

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
	accent := t.faint()
	if s.field == "" {
		if s.target(hit{(s.w - w) / 2, y, w, 3, "a", 0}) {
			accent = t.accent()
		}
		field = t.dim(s.icon("  ", "") + "URL or .txt file")
	} else {
		accent = t.accent()
		field = s.input.View()
	}
	line := s.icon("─", "-")
	s.center(y, color(accent, s.icon("╭─ ", "+- "))+bold(t.FG, label)+color(accent, " "+strings.Repeat(line, max(0, w-5-lipgloss.Width(label)))+s.icon("╮", "+")))
	side := color(accent, s.icon("│", "|"))
	s.center(y+1, side+" "+fit(field, w-4)+" "+side)
	s.center(y+2, color(accent, s.icon("╰", "+")+strings.Repeat(line, w-2)+s.icon("╯", "+")))
	if add {
		folder := t.dim(s.icon("  ", "To  ") + clean(c.Dir))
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
		if h >= 22 && s.w >= 72 {
			dot := s.icon("  ·  ", "  |  ")
			s.center(min(s.bottom-1, y+8), t.dim(strings.Join([]string{"Mediafire", "GoFile", "Pixeldrain", "Catbox", "1fichier", "Drive", "Dropbox", "direct links"}, dot)))
		}
	}
}

// buttons draws centered, clickable key/label pairs for dialogs and the
// first screen. The primary button is highlighted.
func (s *screen) buttons(y int, items []string, primary bool) {
	t := s.t
	gap := "   "
	width := 0
	type button struct {
		hit        hit
		key, label string
	}
	var all []button
	for _, item := range items {
		key, label, _ := strings.Cut(item, " ")
		shown := s.keycap(key)
		w := lipgloss.Width(shown) + 2 + 1 + lipgloss.Width(label)
		if width+w > s.w-2 {
			break
		}
		send := key
		if key == "space" {
			send = " "
		}
		all = append(all, button{hit{width, y, w, 1, send, 0}, shown, label})
		width += w + len(gap)
	}
	left := max(0, (s.w-width+len(gap))/2)
	var labels []string
	for i, b := range all {
		b.hit.x += left
		kbg, kfg := t.pill(), t.FG
		label := color(mix(t.BG, t.FG, .8), b.label)
		if s.target(b.hit) || primary && i == 0 {
			kbg, kfg = t.accent(), t.BG
			label = bold(t.FG, b.label)
		}
		labels = append(labels, fill(kbg, kfg, " "+b.key+" ")+" "+label)
	}
	s.lines[y] = strings.Repeat(" ", left) + strings.Join(labels, gap)
}
