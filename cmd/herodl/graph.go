package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
	"herodl/internal/traffic"
)

var graphWindows = [...]struct {
	name    string
	seconds int
}{
	{"60s", 60}, {"5m", 300}, {"1h", 3600},
}

// Keep the plot aligned across units, directions and the selected-file trace.
const gutter = 12

func (s *screen) readings(w, window int) traffic.View {
	return s.a.meter.View(s.last, s.job().ID, graphWindows[window].seconds,
		2*max(1, w-gutter), s.a.cfg.Animations)
}

func (s *screen) graphHeader(x, y, w int) string {
	t := s.t
	title := "Traffic"
	toggle := s.icon(" \uf065 ", " + ")
	if s.page == "traffic" {
		toggle = s.icon(" \uf066 ", " - ")
	}
	if s.target(hit{x + w - 3, y, 3, 1, "G", 0}) {
		toggle = bold(t.FG, toggle)
	} else {
		toggle = t.dim(toggle)
	}
	pos := x + w - 3
	for _, span := range graphWindows {
		pos -= len(span.name) + 2
	}
	s.target(hit{x, y, pos - x, 1, "G", 0})
	var tabs string
	for i, span := range graphWindows {
		label := " " + span.name + " "
		hover := s.target(hit{pos, y, len(label), 1, "window", i})
		pos += len(label)
		switch {
		case i == s.window && lipgloss.ColorProfile() == termenv.Ascii:
			tabs += "[" + span.name + "]"
		case i == s.window:
			tabs += fill(t.pill(), t.FG, bold(t.FG, label))
		case hover:
			tabs += fill(t.lift(), t.FG, label)
		default:
			tabs += t.dim(label)
		}
	}
	return s.section(title, tabs+toggle, w)
}

func (s *screen) rates(v traffic.View, w int) string {
	t := s.t
	down, up := rate(float64(v.Current.Down)), rate(float64(v.Current.Up))
	d, u := s.icon("↓ ", ""), s.icon("↑ ", "")
	dl, ul := "", ""
	if w >= 48 {
		dl, ul = "Download  ", "Upload  "
	} else if w >= 38 {
		dl, ul = "Down ", "Up "
	} else if s.ascii {
		d, u = "D ", "U "
	}
	return pair(color(t.A3, d)+t.dim(dl)+bold(t.A3, down), color(t.A1, u)+t.dim(ul)+bold(t.A1, up), w)
}

// Round up to a readable tick, so tiny fluctuations don't rescale every frame.
func scale(peak float64) float64 {
	unit := 1.
	for peak >= unit*1024 {
		unit *= 1024
	}
	value := max(1, peak/unit)
	step := math.Pow10(int(math.Log10(value)))
	for _, n := range [...]float64{1, 1.5, 2, 2.5, 3, 4, 5, 6, 8, 10} {
		if top := n * step; top >= value-1e-10 {
			if top >= 1000 {
				return 1024 * unit
			}
			return top * unit
		}
	}
	return peak
}

func tickLabel(n float64) string {
	units := [...]string{"B/s", "KiB/s", "MiB/s", "GiB/s", "TiB/s", "PiB/s", "EiB/s"}
	i := 0
	for n >= 1024 && i < len(units)-1 {
		n /= 1024
		i++
	}
	return strconv.FormatFloat(n, 'f', -1, 64) + units[i]
}

func timeTicks(w, window int) []int {
	n := 2
	if w >= 32 {
		n = 4
		if window == 1 {
			n = 5
		}
	}
	ticks := make([]int, n+1)
	for i := range ticks {
		ticks[i] = i * (w - 1) / n
	}
	return ticks
}

func (s *screen) timeline(w, window int) string {
	width := w - gutter
	ticks := timeTicks(width, window)
	line := make([]byte, width)
	for i := range line {
		line[i] = ' '
	}
	for i, x := range ticks {
		seconds := graphWindows[window].seconds * (len(ticks) - 1 - i) / (len(ticks) - 1)
		var label string
		switch {
		case seconds == 0:
			label = "now"
		case i == 0:
			label = "-" + graphWindows[window].name
		case seconds == 150:
			label = "-2:30"
		case seconds >= 60:
			label = fmt.Sprintf("-%dm", seconds/60)
		default:
			label = fmt.Sprintf("-%ds", seconds)
		}
		start := min(width-len(label), max(0, x-len(label)/2))
		copy(line[start:], label)
	}
	return strings.Repeat(" ", gutter) + s.t.dim(string(line))
}

// Each terminal cell contains two columns of four Braille dots. Split a
// steep segment at its midpoint so consecutive samples stay connected.
func raster(values []float64, top float64, h int, inverted bool) [][]byte {
	w := len(values) / 2
	grid := make([][]byte, h)
	for y := range grid {
		grid[y] = make([]byte, w)
	}
	dots := [2][4]byte{{1, 2, 4, 64}, {8, 16, 32, 128}}
	last := h*4 - 1
	height := func(x int) int {
		n := int(math.Round(values[x] / top * float64(last)))
		n = min(last, max(0, n))
		if inverted {
			return n
		}
		return last - n
	}
	prev := height(0)
	for x := range values {
		y := height(x)
		next := height(min(x+1, len(values)-1))
		a, b := y+(prev-y)/2, y+(next-y)/2
		for row := min(a, b, y); row <= max(a, b, y); row++ {
			grid[row/4][x/2] |= dots[x%2][row%4]
		}
		prev = y
	}
	return grid
}

func asciiStroke(mask byte) rune {
	switch {
	case mask&0xc0 == mask:
		return '_'
	case mask&0x09 == mask:
		return '\''
	case mask&0xc0 != 0 && mask&0x09 != 0:
		return '|'
	case mask&0x44 != 0 && mask&0x18 != 0:
		return '/'
	case mask&0xa0 != 0 && mask&0x03 != 0:
		return '\\'
	default:
		return '-'
	}
}

type lane struct {
	values             []float64
	up, mirrored, mini bool
}

func (s *screen) trace(l lane, h, window int) []string {
	t := s.t
	hue, arrow := t.A3, s.icon("↓", "D")
	if l.up {
		hue, arrow = t.A1, s.icon("↑", "U")
	}
	top := scale(traffic.Peak(l.values))
	inverted := l.up && l.mirrored
	grid := raster(l.values, top, h, inverted)
	// The area under the line is a tinted background that fades toward the
	// baseline, so the trace reads as one smooth shape instead of dotted fill.
	area := !s.ascii && !l.mini && lipgloss.ColorProfile() <= termenv.ANSI256
	w := len(grid[0])
	crest := make([]int, w)
	for x := range crest {
		crest[x] = -1
		for i := 0; i < h; i++ {
			y := i
			if inverted {
				y = h - 1 - i
			}
			if grid[y][x] != 0 {
				crest[x] = y
				break
			}
		}
	}
	lines := make([]string, h)
	edge := t.edge()
	for y, cells := range grid {
		level := h - 1 - y
		if inverted {
			level = y
		}
		var line strings.Builder
		middle := h >= 5 && level == (h-1)/2 && h%2 == 1
		if !l.mini {
			text, joint := "", s.icon("│", "|")
			switch {
			case level == h-1:
				text, joint = color(hue, arrow+fmt.Sprintf("%9s", tickLabel(top))), s.icon("┤", "+")
			case level == 0 && !l.mirrored:
				text, joint = t.dim("0"), s.icon("┤", "+")
			case middle:
				text, joint = t.dim(tickLabel(top/2)), s.icon("┤", "+")
			}
			line.WriteString(strings.Repeat(" ", max(0, gutter-2-lipgloss.Width(text))) + text + " " + color(edge, joint))
		}
		var run strings.Builder
		ink, back := "", ""
		flush := func() {
			if run.Len() == 0 {
				return
			}
			switch {
			case back != "":
				line.WriteString(fill(back, ink, run.String()))
			default:
				line.WriteString(color(ink, run.String()))
			}
			run.Reset()
		}
		for x, mask := range cells {
			glyph, fg, bg := ' ', t.FG, ""
			if mask != 0 {
				glyph, fg = rune(0x2800)+rune(mask), hue
				if s.ascii {
					glyph = asciiStroke(mask)
				}
			}
			if area && crest[x] >= 0 && (l.values[2*x] > 0 || l.values[2*x+1] > 0) {
				d := y - crest[x]
				if inverted {
					d = crest[x] - y
				}
				if d >= 0 {
					alpha := .17 - .12*float64(d)/float64(h)
					if d == 0 {
						alpha *= .55
					}
					bg = mix(t.BG, hue, alpha)
				}
			}
			if fg != ink || bg != back {
				flush()
				ink, back = fg, bg
			}
			run.WriteRune(glyph)
		}
		flush()
		lines[y] = line.String()
	}
	return lines
}

func (s *screen) zero(w, window int) string {
	line := []rune(strings.Repeat(s.icon("─", "-"), w-gutter))
	for _, x := range timeTicks(len(line), window) {
		line[x] = '┼'
		if s.ascii {
			line[x] = '+'
		}
	}
	return pair("", s.t.dim("0 "), gutter-1) + color(s.t.edge(), s.icon("├", "+")+string(line))
}

func (s *screen) graph(v traffic.View, h, window int) []string {
	w := len(v.Down)/2 + gutter
	down, up := traffic.Peak(v.Down) > 0, traffic.Peak(v.Up) > 0
	lines := []string{s.rates(v, w)}
	rows := h - 2
	if !down && !up {
		label := s.t.dim("No traffic in this window")
		space := max(0, (w-lipgloss.Width(label))/2)
		lines = append(lines, make([]string, rows)...)
		lines[1+(rows-1)/2] = strings.Repeat(" ", space) + label
		lines[rows] = s.zero(w, window)
	} else {
		// Mirror active directions about zero. An idle direction gives its
		// space to the other without changing the horizontal time scale.
		mirrored := down && up
		baseline := mirrored && rows >= 5
		if baseline {
			rows--
		}
		n := rows
		if !down {
			n = 0
		} else if up {
			n = (rows + 1) / 2
		}
		if n > 0 {
			lines = append(lines, s.trace(lane{values: v.Down, mirrored: mirrored}, n, window)...)
		}
		if baseline {
			lines = append(lines, s.zero(w, window))
		}
		if rows > n {
			lines = append(lines, s.trace(lane{values: v.Up, up: true, mirrored: mirrored}, rows-n, window)...)
		}
	}
	return append(lines, s.timeline(w, window))
}

func (s *screen) trafficView() {
	t, px := s.t, s.px
	w, h := s.w-2*px, s.bottom-s.top
	v := s.readings(w, s.window)
	pad := strings.Repeat(" ", px)
	s.lines[s.top] = pad + s.graphHeader(px, s.top, w)
	y, end := s.top+1, s.bottom
	if h >= 12 {
		y++
	}
	if h >= 11 && w >= 42 {
		end -= 4
		row := func(label, down, up string) string {
			return pad + t.dim(fit(label, 14)) + rpad(color(t.A3, s.icon("↓ ", "D ")+down), 14) + "   " + color(t.A1, s.icon("↑ ", "U ")+up)
		}
		s.lines[end+1] = row(graphWindows[s.window].name+" average", rate(v.Average), rate(v.UpAverage))
		s.lines[end+2] = row("Peak", rate(float64(v.Peak.Down)), rate(float64(v.Peak.Up)))
		s.lines[end+3] = row("Today", qty(float64(v.Today.Down)), qty(float64(v.Today.Up)))
	}
	for i, line := range s.graph(v, end-y, s.window) {
		s.lines[y+i] = pad + line
	}
	s.statusRow("", "")
}
