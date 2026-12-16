package main

import (
	"fmt"
	"math"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"herodl/internal/traffic"
	"herodl/internal/transfer"
)

func (s *screen) section(title, note string, w int) string {
	label := bold(mix(s.t.BG, s.t.FG, .86), title)
	if note != "" {
		note = " " + note
	}
	n := w - lipgloss.Width(label+note) - 1
	if n < 1 {
		return pair(label, note, w)
	}
	return label + " " + s.rule(n) + note
}

// hue is the one color a transfer is drawn with.
func (s *screen) hue(j transfer.Job) string {
	t := s.t
	switch j.Status {
	case "running":
		return t.A3
	case "complete":
		return mix(t.Green, t.BG, .30)
	case "paused":
		return t.Yellow
	case "failed":
		return t.Red
	case "canceled":
		return t.faint()
	}
	return mix(t.BG, t.FG, .6)
}

func (s *screen) mark(j transfer.Job) string {
	hue := s.hue(j)
	glyph := ""
	switch j.Status {
	case "running":
		glyph = s.icon("●", "*")
		if s.a.cfg.Animations {
			wave := .5 + .5*math.Sin(s.clock()*2*math.Pi/1.8)
			hue = mix(hue, s.t.BG, .55*wave)
		}
	case "complete":
		glyph = s.icon("✓", "+")
	case "paused":
		glyph = s.icon("‖", "=")
	case "failed":
		glyph = s.icon("✕", "!")
	case "canceled":
		glyph = s.icon("×", "x")
	default:
		glyph = s.icon("○", ".")
	}
	return color(hue, glyph)
}

func (s *screen) word(j transfer.Job) string {
	switch j.Status {
	case "complete":
		return "done"
	case "":
		return "queued"
	}
	return j.Status
}

// meter draws a progress bar on a tinted track with eighth-cell precision.
// A running bar carries a soft highlight that drifts along its filled part.
func (s *screen) meter(x float64, hue string, w int, running bool) string {
	t := s.t
	x = math.Max(0, math.Min(1, x))
	if s.ascii {
		n := int(math.Round(x * float64(w)))
		return color(hue, strings.Repeat("#", n)) + color(t.edge(), strings.Repeat("-", w-n))
	}
	eighths := int(math.Round(x * float64(w) * 8))
	if x > 0 && eighths == 0 {
		eighths = 1
	}
	if x < 1 && eighths >= w*8 {
		eighths = w*8 - 1
	}
	full, part := eighths/8, eighths%8
	track := t.track()
	shimmer := running && s.a.cfg.Animations && full >= 4
	center := math.Mod(s.clock()*.7, 1.5)*float64(full+4) - 2
	var out strings.Builder
	run, runBG := 0, ""
	flush := func() {
		if run > 0 {
			out.WriteString(fill(runBG, t.FG, strings.Repeat(" ", run)))
			run = 0
		}
	}
	paint := func(bg string) {
		if bg != runBG {
			flush()
			runBG = bg
		}
		run++
	}
	for i := 0; i < full; i++ {
		bg := hue
		if shimmer {
			if k := 1 - math.Abs(float64(i)-center)/3; k > 0 {
				bg = mix(hue, t.FG, .32*k)
			}
		}
		paint(bg)
	}
	if part > 0 {
		flush()
		out.WriteString(fill(track, hue, string([]rune("▏▎▍▌▋▊▉")[part-1])))
	}
	for i := full + min(part, 1); i < w; i++ {
		paint(track)
	}
	flush()
	return out.String()
}

// plan chooses the columns that fit; the name takes whatever is left.
type plan struct {
	size, bar, speed, avg, eta bool
	barW                       int
}

func planFor(w int) plan {
	switch {
	case w >= 116:
		return plan{true, true, true, true, true, 18}
	case w >= 92:
		return plan{true, true, true, false, true, 14}
	case w >= 70:
		return plan{false, true, true, false, true, 12}
	case w >= 54:
		return plan{false, true, true, false, false, 10}
	case w >= 38:
		return plan{false, true, false, false, false, 8}
	}
	return plan{}
}

func (s *screen) tableRow(line string, selected, hover bool, w int) string {
	t := s.t
	mark := " "
	if selected {
		mark = color(t.accent(), s.icon("▎", ">"))
	}
	line = mark + fit(line, w-2) + " "
	if selected || hover {
		weight := .28
		if selected {
			weight = .70
		}
		return fill(mix(t.BG, t.Selection, weight), t.FG, line)
	}
	return line
}

func (s *screen) queue(w, h int) []string {
	t := s.t
	p := planFor(w)
	gap := "  "
	if w < 76 {
		gap = " "
	}
	rest := 4 // percentage
	if p.size {
		rest += len(gap) + 10
	}
	rest += len(gap)
	if p.bar {
		rest += p.barW + 1
	}
	if p.speed {
		rest += len(gap) + 11
	}
	if p.avg {
		rest += len(gap) + 11
	}
	if p.eta {
		rest += len(gap) + 8
	}
	nameW := max(6, w-2-2-rest)
	if p.bar && nameW > 34 {
		grow := min(nameW-34, 34-p.barW)
		if grow > 0 {
			p.barW += grow
			nameW -= grow
		}
	}
	build := func(mark, name, size, bar, pct, speed, avg, eta string) string {
		var b strings.Builder
		b.WriteString(mark + " ")
		b.WriteString(fit(name, nameW))
		if p.size {
			b.WriteString(gap + rpad(size, 10))
		}
		b.WriteString(gap)
		if p.bar {
			b.WriteString(bar + " ")
		}
		b.WriteString(rpad(pct, 4))
		if p.speed {
			b.WriteString(gap + rpad(speed, 11))
		}
		if p.avg {
			b.WriteString(gap + rpad(avg, 11))
		}
		if p.eta {
			b.WriteString(gap + rpad(eta, 8))
		}
		return b.String()
	}
	head := h >= 5
	count := h
	if head {
		count--
	}
	n := len(s.jobs)
	count = max(1, count)
	first := max(0, min(s.selected-count/2, n-count))
	var lines []string
	if head {
		note := ""
		if n > count {
			note = fmt.Sprintf("%d / %d", s.selected+1, n)
		}
		titles := build(" ", "NAME", "SIZE", fit("PROGRESS", p.barW), "", "SPEED", "AVG", "ETA")
		titles = " " + pair(titles, note, w-2)
		lines = append(lines, color(t.faint(), titles))
	}
	for i := first; i < min(n, first+count); i++ {
		j := s.jobs[i]
		selected := i == s.selected
		hover := s.target(hit{s.px, s.top + len(lines), w, 1, "job", i})
		if s.a.cfg.Animations && math.Abs(s.glide-float64(i)) < .45 {
			hover = true
		}
		frac := fraction(j)
		shown := frac
		if v, ok := s.eased[j.ID]; ok && s.a.cfg.Animations && j.Status == "running" {
			shown = v
		}
		pct := fmt.Sprintf("%d%%", int(frac*100))
		if j.Total <= 0 && j.Status != "complete" {
			pct = "--"
		}
		pct = color(mix(t.BG, t.FG, .8), pct)
		if j.Status == "complete" {
			pct = t.dim(pct)
		}
		name := clean(filepath.Base(j.Path))
		switch {
		case selected:
			name = bold(t.FG, name)
		case j.Status == "complete":
			name = color(mix(t.BG, t.FG, .7), name)
		case j.Status == "canceled":
			name = color(t.faint(), name)
		}
		size := t.dim("?")
		if j.Total > 0 {
			size = t.dim(qty(float64(j.Total)))
		}
		avg := t.dim("--")
		if j.Elapsed > 0 && j.Received > 0 {
			avg = t.dim(rate(j.Average()))
		}
		speed, eta := t.dim(s.word(j)), t.dim("--")
		switch j.Status {
		case "running":
			speed = color(t.A3, rate(j.Speed))
			if d := j.ETA(); d > 0 {
				eta = dur(d)
			}
		case "complete":
			if j.Elapsed > 0 {
				eta = t.dim("in " + dur(j.Elapsed))
			}
		case "failed":
			speed = color(t.Red, "failed")
		}
		line := build(s.mark(j), name, size, s.meter(shown, s.hue(j), p.barW, j.Status == "running"), pct, speed, avg, eta)
		lines = append(lines, s.tableRow(line, selected, hover, w))
	}
	return lines
}

func (s *screen) totals(v traffic.View, w int) []string {
	t := s.t
	lines := []string{s.section("Usage", t.dim("session avg "+rate(v.Session)), w)}
	for _, row := range []struct {
		label string
		b     traffic.Bytes
	}{{"Today", v.Today}, {"Week", v.Week}, {"Month", v.Month}} {
		lines = append(lines, t.dim(fit(row.label, 9))+rpad(color(t.A3, s.icon("↓ ", "D ")+qty(float64(row.b.Down))), 14)+"   "+color(t.A1, s.icon("↑ ", "U ")+qty(float64(row.b.Up))))
	}
	return lines
}

// source names where a transfer comes from.
func source(j transfer.Job) string {
	raw := j.URL
	if j.Source != "" {
		raw = j.Source
	}
	if u, err := url.Parse(raw); err == nil && u.Hostname() != "" {
		return clean(u.Hostname())
	}
	return ""
}

func (s *screen) selectedCard(v traffic.View, w, rows int) []string {
	t, j := s.t, s.job()
	if rows <= 0 {
		return nil
	}
	lines := []string{s.section("Selected", t.dim(fmt.Sprintf("#%d", j.ID)), w)}
	if j.ID == 0 {
		return lines
	}
	lines = append(lines, bold(t.FG, ansi.Truncate(clean(filepath.Base(j.Path)), w, s.icon("…", "~"))))
	var meta []string
	if host := source(j); host != "" {
		meta = append(meta, host)
	}
	meta = append(meta, fmt.Sprintf("%d segments", max(1, j.Segments)))
	if j.Proxy != "" {
		meta = append(meta, "via "+clean(j.Proxy))
	}
	line := strings.Join(meta, s.icon("  ·  ", "  |  "))
	if j.Error != "" {
		line = color(t.Red, clean(j.Error))
	}
	lines = append(lines, t.dim(ansi.Truncate(line, w, s.icon("…", "~"))))
	frac := fraction(j)
	size := t.dim(qty(float64(j.Done)) + " / " + qty(float64(j.Total)))
	if j.Total <= 0 {
		size = t.dim(qty(float64(j.Done)))
	}
	bw := max(6, w-5-lipgloss.Width(size)-2)
	lines = append(lines, pair(s.meter(frac, s.hue(j), bw, j.Status == "running")+" "+rpad(fmt.Sprintf("%d%%", int(frac*100)), 4), size, w))
	eta := "--"
	if d := j.ETA(); d > 0 {
		eta = dur(d)
	}
	cell := w / 2
	kv := func(a, av, b, bv string) string {
		left := t.dim(fit(a, 9)) + av
		if b == "" {
			return left
		}
		return fit(left, cell) + t.dim(fit(b, 9)) + bv
	}
	if w >= 46 {
		lines = append(lines,
			kv("Speed", color(t.A3, rate(j.Speed)), "Average", rate(j.Average())),
			kv("Peak", rate(j.Peak), "ETA", eta),
			kv("Elapsed", dur(j.Elapsed), "Received", qty(float64(j.Received))))
	} else {
		lines = append(lines,
			kv("Speed", color(t.A3, rate(j.Speed)), "", ""),
			kv("Average", rate(j.Average()), "", ""),
			kv("ETA", eta, "", ""))
	}
	if traffic.Peak(v.Job) > 0 {
		mini := s.trace(lane{values: v.Job, mini: true}, 1, s.window)
		lines = append(lines, t.dim(fit(graphWindows[s.window].name, gutter))+mini[0])
	}
	return lines[:min(len(lines), rows)]
}

type panelMode int

const (
	panelStack panelMode = iota // graph under the list
	panelSide                   // graph, selected card and usage in one column
	panelGraph                  // graph, statistics and usage; the card sits by the list
)

// stats shows averages and peaks for the chosen time range.
func (s *screen) stats(v traffic.View, w int) []string {
	t := s.t
	row := func(label string, down, up float64) string {
		return t.dim(fit(label, 9)) + rpad(color(t.A3, s.icon("↓ ", "D ")+rate(down)), 14) + "   " + color(t.A1, s.icon("↑ ", "U ")+rate(up))
	}
	return []string{
		s.section("Last "+graphWindows[s.window].name, "", w),
		row("Average", v.Average, v.UpAverage),
		row("Peak", float64(v.Peak.Down), float64(v.Peak.Up)),
	}
}

func (s *screen) panel(v traffic.View, x, y, w, h int, mode panelMode) []string {
	lines := []string{s.graphHeader(x, y, w)}
	if mode == panelStack {
		gh := h - 1
		s.target(hit{x, y + 1, w, gh, "G", 0})
		return append(lines, s.graph(v, gh, s.window)...)
	}
	card, stats, usage := 9, 0, 5
	if mode == panelGraph {
		card, stats = 0, 4
	}
	gh := h - 1 - card - stats - usage
	if mode == panelSide {
		gh--
	}
	showStats, showUsage := stats > 0, true
	if gh < 9 && showStats {
		gh += stats
		showStats = false
	}
	if gh < 9 {
		gh += usage
		showUsage = false
	}
	if gh < 8 && card > 0 {
		card = max(0, card-(8-gh))
		gh = 8
	}
	gh = min(gh, 22)
	s.target(hit{x, y + 1, w, gh, "G", 0})
	lines = append(lines, s.graph(v, gh, s.window)...)
	if mode == panelSide {
		lines = append(lines, "")
		lines = append(lines, s.selectedCard(v, w, card)...)
	}
	if showStats {
		lines = append(lines, "")
		lines = append(lines, s.stats(v, w)...)
	}
	if showUsage {
		for len(lines) < h-4 {
			lines = append(lines, "")
		}
		lines = append(lines, s.totals(v, w)...)
	}
	return lines
}

func (s *screen) transfers() {
	t := s.t
	px := s.px
	h, w := s.bottom-s.top, s.w-2*px
	layout := s.a.cfg.Layout
	split := layout == "split" && w >= 96 && h >= 12
	pw, qw, qh := w, w, h
	cardLeft := false
	if split {
		pw = min(60, w*2/5)
		qw = w - pw - 3
		cardLeft = h >= 22 && qw >= 46
	} else if layout != "minimal" && h >= 10 && w >= 42 {
		// Give the graph whatever the list does not need.
		panel := max(min(11, h/2), min(18, h-len(s.jobs)-2))
		qh -= min(panel, h-4)
	}
	v := s.readings(pw, s.window)
	pad := strings.Repeat(" ", px)
	lines := s.queue(qw, qh)
	if cardLeft {
		const cardH = 9
		qh = h - cardH - 1
		lines = s.queue(qw, qh)
		for len(lines) < qh {
			lines = append(lines, "")
		}
		lines = append(lines, "")
		lines = append(lines, s.selectedCard(s.readings(qw, s.window), qw, cardH)...)
	}
	for i := 0; i < min(h, len(lines)); i++ {
		s.lines[s.top+i] = pad + fit(at(lines, i), qw)
	}
	switch {
	case split:
		mode := panelSide
		if cardLeft {
			mode = panelGraph
		}
		panel := s.panel(v, s.w-px-pw, s.top, pw, h, mode)
		bar := color(t.edge(), s.icon(" │ ", " | "))
		for i := 0; i < h; i++ {
			s.lines[s.top+i] = pad + fit(at(lines, i), qw) + bar + fit(at(panel, i), pw)
		}
	case qh < h:
		panel := s.panel(v, px, s.top+qh, pw, h-qh, panelStack)
		for i := qh; i < h; i++ {
			s.lines[s.top+i] = pad + fit(at(panel, i-qh), pw)
		}
	}
	var counts []string
	for _, c := range []struct{ status, label string }{{"running", "active"}, {"queued", "queued"}, {"paused", "paused"}, {"failed", "failed"}, {"complete", "done"}} {
		n := 0
		for _, j := range s.jobs {
			if j.Status == c.status || c.status == "queued" && j.Status == "" {
				n++
			}
		}
		if n > 0 {
			counts = append(counts, fmt.Sprintf("%d %s", n, c.label))
		}
	}
	dot := s.icon("  ·  ", "  |  ")
	dir := t.dim(s.icon("\uf07b  ", "") + clean(filepath.Dir(s.job().Path)))
	room := w - lipgloss.Width(dir) - 3
	if room < 16 {
		dir, room = "", w
	}
	summary := t.dim(joinFit(counts, dot, room))
	if !split && s.job().Error != "" {
		summary = color(t.Red, s.icon("✕ ", "! ")+clean(s.job().Error))
	}
	s.statusRow(summary, dir)
}
