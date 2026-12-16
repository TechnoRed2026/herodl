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
	"herodl/internal/transfer"
)

func (s *screen) section(title, note string, w int) string {
	label := bold(s.t.A1, title)
	if note != "" {
		note = " " + note
	}
	n := w - lipgloss.Width(label+note) - 1
	if n < 1 {
		return pair(label, note, w)
	}
	return label + " " + s.rule(n) + note
}

func (s *screen) state(j transfer.Job) (string, string) {
	t := s.t
	switch j.Status {
	case "running":
		return t.A3, s.icon("\uf019 ", "") + "Running"
	case "complete":
		return t.Green, s.icon("\uf00c ", "") + "Complete"
	case "paused":
		return t.Yellow, s.icon("\uf04c ", "") + "Paused"
	case "failed":
		return t.Red, s.icon("\uf071 ", "") + "Failed"
	case "canceled":
		return mix(t.BG, t.FG, .68), s.icon("\uf00d ", "") + "Canceled"
	default:
		return t.FG, s.icon("\uf017 ", "") + "Queued"
	}
}

func (s *screen) progress(j transfer.Job, hue string, w int) string {
	x := fraction(j)
	if v, ok := s.eased[j.ID]; ok && s.a.cfg.Animations && j.Status == "running" {
		x = v
	}
	n := int(math.Round(x * float64(w)))
	return color(hue, strings.Repeat(s.icon("━", "#"), n)) + color(s.t.edge(), strings.Repeat(s.icon("─", "-"), w-n))
}

func (s *screen) row(line string, selected, hover bool, w int) string {
	t := s.t
	label := "  "
	if selected {
		label = color(t.A1, s.icon("▌ ", "> "))
	}
	line = label + fit(line, w-3) + " "
	if selected || hover {
		weight := .30
		if selected {
			weight = .68
		}
		return fill(mix(t.BG, t.Selection, weight), t.FG, line)
	}
	return line
}

func (s *screen) queue(w, h int) []string {
	t := s.t
	running := 0
	for _, j := range s.jobs {
		if j.Status == "running" {
			running++
		}
	}
	info := fmt.Sprintf("%d files", len(s.jobs))
	if len(s.jobs) == 1 {
		info = "1 file"
	}
	if running > 0 && w >= 38 {
		info = fmt.Sprintf("%d active  /  %s", running, info)
	}
	stride := 2
	if s.a.cfg.Layout == "minimal" || s.a.cfg.Layout == "compact" || h < 6 {
		stride = 1
	} else if h >= 14 && len(s.jobs) <= (h-1)/3 {
		stride = 3
	}
	count := max(1, (h-1)/stride)
	first := max(0, s.selected-count+1)
	if count < len(s.jobs) {
		info = fmt.Sprintf("%d / %d", s.selected+1, len(s.jobs))
	}
	lines := []string{s.section(s.icon("\uf0ca  ", "")+"Downloads", t.dim(info), w)}
	if stride == 3 && h-1 > count*stride {
		lines = append(lines, "")
	}
	for i := first; i < min(len(s.jobs), first+count); i++ {
		j := s.jobs[i]
		hover := s.target(hit{1, s.top + len(lines), w, min(2, stride), "job", i})
		if s.a.cfg.Animations && math.Abs(s.glide-float64(i)) < .45 {
			hover = true
		}
		hue, state := s.state(j)
		pct := fmt.Sprintf("%3d%%", int(fraction(j)*100))
		if j.Total <= 0 && j.Status != "complete" {
			pct = "  --"
		}
		name := clean(filepath.Base(j.Path))
		right := color(hue, state)
		now := color(t.A3, rate(j.Speed))
		if j.Status != "running" && stride == 1 {
			now = t.dim(qty(float64(j.Total)))
		} else if j.Status != "running" {
			now = t.dim(j.Elapsed.Round(time.Second).String())
			if j.Elapsed == 0 {
				now = t.dim("--")
			}
		}
		if stride == 1 {
			right = fit(right, 11) + " " + color(hue, pct)
			if w >= 50 {
				right += "  " + fit(now, 11)
			}
			if w >= 75 {
				right += t.dim("  avg " + fit(rate(j.Average()), 11))
			}
		} else if w >= 50 {
			right = fit(right, 11) + pair("", now, 12)
		}
		available := w - 4 - lipgloss.Width(right)
		name = ansi.Truncate(name, available, s.icon("…", "~"))
		if i == s.selected {
			name = bold(t.FG, name)
		}
		lines = append(lines, s.row(pair(name, right, w-3), i == s.selected, hover, w))
		if stride == 1 {
			continue
		}
		detail := ""
		if w >= 40 {
			detail = t.dim(pair("", qty(float64(j.Done)), 11) + " / " + fit(qty(float64(j.Total)), 9))
		}
		if w >= 57 {
			avg := rate(j.Average())
			if j.Elapsed == 0 {
				avg = "--"
			}
			detail += t.dim("  avg" + pair("", avg, 12))
		}
		bw := min(45, max(4, w-9-lipgloss.Width(detail)))
		bar := s.progress(j, hue, bw) + " " + color(hue, pct)
		lines = append(lines, s.row(pair(bar, detail, w-3), i == s.selected, hover, w))
		if stride == 3 {
			lines = append(lines, "")
		}
	}
	return lines
}

// The two directions share a scale. Keep the leading edge bright and
// shade the area underneath so a sustained transfer doesn't fill the pane.
func (s *screen) graph(v traffic.View, h int) []string {
	peak := max(traffic.Peak(v.Down), traffic.Peak(v.Up))
	lines := make([]string, h)
	if peak == 0 {
		lines[h/2] = s.t.dim("No traffic in this window")
		return lines
	}
	glyphs := []rune(s.icon(" ▁▂▃▄▅▆▇█", " .:-=+*#@"))
	for y := 0; y < h; y++ {
		var line strings.Builder
		hue := ""
		var run strings.Builder
		base := float64(h-y-1) * peak / float64(h)
		opacity := .16 + .30*float64(h-y)/float64(h)
		downFill, upFill := mix(s.t.BG, s.t.A3, opacity), mix(s.t.BG, s.t.A1, opacity)
		grid := mix(s.t.BG, s.t.FG, .25)
		for i, d := range v.Down {
			value, ink, shade := d, s.t.A3, downFill
			if v.Up[i] > base && (d <= base || v.Up[i] < d) {
				value, ink, shade = v.Up[i], s.t.A1, upFill
			}
			n := int(math.Ceil((value - base) * float64(h*8) / peak))
			glyph := glyphs[min(8, max(0, n))]
			if n > 8 {
				ink = shade
			} else if n <= 0 && !s.ascii && i%4 == 0 {
				glyph, ink = '·', grid
			}
			if ink != hue && run.Len() > 0 {
				line.WriteString(color(hue, run.String()))
				run.Reset()
			}
			hue = ink
			run.WriteRune(glyph)
		}
		lines[y] = line.String() + color(hue, run.String())
	}
	return lines
}

func (s *screen) totals(v traffic.View, w int) []string {
	t := s.t
	lines := []string{s.section("Usage", "", w)}
	for _, row := range []struct {
		label string
		b     traffic.Bytes
	}{{"Today", v.Today}, {"Week", v.Week}, {"Month", v.Month}} {
		lines = append(lines, pair(t.dim(row.label), color(t.A3, s.icon("↓ ", "D ")+fit(qty(float64(row.b.Down)), 10))+color(t.A1, s.icon("↑ ", "U ")+fit(qty(float64(row.b.Up)), 9)), w))
	}
	return lines
}

func (s *screen) panel(v traffic.View, w, h int, window string) []string {
	t, j := s.t, s.job()
	eta := "--"
	if d := j.ETA(); d > 0 {
		eta = d.Round(time.Second).String()
	}
	label := s.icon("\uf080  ", "") + "Traffic"
	peak := max(traffic.Peak(v.Down), traffic.Peak(v.Up))
	scale := ""
	if peak > 0 && w >= 38 {
		scale = t.dim("Max " + rate(peak) + "  ")
	}
	heading := s.section(label, scale+color(t.A3, window), w)
	down := color(t.A3, s.icon("↓ ", "DL ")+rate(float64(v.Current.Down)))
	up := color(t.A1, s.icon("↑ ", "UL ")+rate(float64(v.Current.Up)))
	lines := []string{heading, pair(down, up, w)}
	if h < 12 {
		if w >= 60 {
			lines[1] = pair(down+"   "+up, t.dim("Peak ")+rate(j.Peak)+t.dim("   ETA ")+eta, w)
		}
		return append(lines, s.graph(v, max(1, h-2))...)
	}
	gh := min(6, max(2, h-11))
	if h >= 16 {
		gh = min(7, h-14)
	}
	lines = append(lines, s.graph(v, gh)...)
	lines = append(lines, "", s.section("Selected", t.dim(fmt.Sprintf("#%d", j.ID)), w),
		bold(t.FG, ansi.Truncate(clean(filepath.Base(j.Path)), w, s.icon("…", "~"))))
	if j.Error != "" {
		lines = append(lines, color(t.Red, clean(j.Error)))
	}
	metric := func(a, b, x, y string) string {
		return fit(t.dim(fit(a, 8))+x, w/2) + t.dim(fit(b, 5)) + y
	}
	lines = append(lines, metric("Now", "Avg", rate(j.Speed), rate(j.Average())),
		metric("Peak", "ETA", rate(j.Peak), eta), t.dim("Elapsed ")+j.Elapsed.Round(time.Second).String())
	if traffic.Peak(v.Job) > 0 {
		lines = append(lines, color(t.A3, traffic.Spark(v.Job, traffic.Peak(v.Job), s.ascii)))
	}
	if h-len(lines) >= 4 {
		for len(lines) < h-4 {
			lines = append(lines, "")
		}
		lines = append(lines, s.totals(v, w)...)
	}
	return lines
}

func (s *screen) transfers() {
	t := s.t
	h, w := s.bottom-s.top, s.w-2
	split := s.a.cfg.Layout == "split" && w >= 96 && h >= 12
	pw, qw, qh := w, w, h
	if split {
		pw = min(58, w*2/5)
		qw = w - pw - 3
	} else if s.a.cfg.Layout != "minimal" && h >= 10 && w >= 42 {
		qh -= min(7, h/2)
	}
	window := []string{"60s", "5m", "1h"}[s.window]
	v := s.a.meter.View(s.last, s.job().ID, []int{60, 300, 3600}[s.window], pw, s.a.cfg.Animations)
	lines := s.queue(qw, qh)
	for i := 0; i < qh; i++ {
		s.lines[s.top+i] = " " + fit(at(lines, i), qw)
	}
	if split {
		s.target(hit{s.w - 1 - pw, s.top, pw, 1, "g", 0})
		panel := s.panel(v, pw, h, window)
		for i := 0; i < h; i++ {
			s.lines[s.top+i] += color(t.edge(), s.icon(" │ ", " | ")) + fit(at(panel, i), pw)
		}
	} else if qh < h {
		s.target(hit{1, s.top + qh, w, 1, "g", 0})
		panel := s.panel(v, pw, h-qh, window)
		for i := qh; i < h; i++ {
			s.lines[s.top+i] = " " + fit(at(panel, i-qh), pw)
		}
	}
	status := t.dim("Session avg ") + rate(v.Session) + t.dim("   "+window+" avg ") + rate(v.Average)
	if qh == h && !split {
		status = color(t.A3, s.icon("↓ ", "DL ")+rate(float64(v.Current.Down))) + "  " + status
	}
	dir := t.dim(s.icon("\uf07b  ", "") + clean(filepath.Dir(s.job().Path)))
	if lipgloss.Width(dir+status)+3 > w {
		dir = ""
	}
	s.lines[s.noticeRow] = " " + pair(status, dir, w)
	if !split && s.job().Error != "" {
		s.lines[s.noticeRow] = " " + color(t.Red, clean(s.job().Error))
	}
}
