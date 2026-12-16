package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// row is one selectable line of a list page.
func (s *screen) row(line string, selected, hover bool, w int) string {
	t := s.t
	label := "  "
	if selected {
		label = color(t.accent(), s.icon("▎ ", "> "))
	}
	line = label + fit(line, w-3) + " "
	if selected || hover {
		weight := .28
		if selected {
			weight = .70
		}
		return fill(mix(t.BG, t.Selection, weight), t.FG, line)
	}
	return line
}

// dialog draws a framed message and returns the row below it.
func (s *screen) dialog(y, w int, title, hue string, body []string) int {
	t := s.t
	h, v, c := s.icon("─", "-"), s.icon("│", "|"), [4]string{s.icon("╭", "+"), s.icon("╮", "+"), s.icon("╰", "+"), s.icon("╯", "+")}
	s.center(y, color(hue, c[0]+h+" ")+bold(t.FG, title)+color(hue, " "+strings.Repeat(h, max(0, w-5-lipgloss.Width(title)))+c[1]))
	y++
	edge := color(hue, v)
	pad := s.bottom-y > len(body)+2
	if pad {
		s.center(y, edge+strings.Repeat(" ", w-2)+edge)
		y++
	}
	for _, line := range body {
		s.center(y, edge+" "+fit(line, w-4)+" "+edge)
		y++
	}
	if pad {
		s.center(y, edge+strings.Repeat(" ", w-2)+edge)
		y++
	}
	s.center(y, color(hue, c[2]+strings.Repeat(h, w-2)+c[3]))
	return y + 1
}

type group struct {
	title string
	keys  [][2]string
}

func (s *screen) helpLines(w int) []string {
	t := s.t
	arrows := s.icon("↑ ↓", "up down")
	groups := []group{
		{"Downloads", [][2]string{{"a", "Add URL or list"}, {"v", "Paste from clipboard"}, {"space", "Pause or resume"}, {"x", "Cancel"}, {"r", "Retry"}, {"o", "Open file"}, {"d", "Open folder"}, {"n", "Rename"}, {"f", "Move to folder"}, {"l", "Limit speed"}, {"b", "Segments"}, {"p", "Proxy for this file"}}},
		{"Navigate", [][2]string{{"1 - 4", "Switch page"}, {"tab", "Next page"}, {"j k " + arrows, "Select"}, {"esc", "Back"}, {"?", "This help"}, {"q", "Quit"}}},
		{"Views", [][2]string{{"g", "Graph time range"}, {"G", "Expand traffic"}, {"t", "Speed test"}, {"s", "Settings"}, {"c", "Changes"}}},
	}
	render := func(g group, kw, cw int) []string {
		lines := []string{bold(mix(t.BG, t.FG, .86), g.title)}
		for _, k := range g.keys {
			lines = append(lines, fit(bold(t.accent(), fit(k[0], kw))+k[1], cw))
		}
		return lines
	}
	if w >= 64 {
		half := w / 2
		left := render(groups[0], 9, half-2)
		right := append(render(groups[1], 11, half-2), "")
		right = append(right, render(groups[2], 11, half-2)...)
		var lines []string
		for i := 0; i < max(len(left), len(right)); i++ {
			lines = append(lines, fit(at(left, i), half)+at(right, i))
		}
		return lines
	}
	var lines []string
	for i, g := range groups {
		if i > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, render(g, 11, w)...)
	}
	return lines
}

func (s *screen) changeLines() []string {
	t := s.t
	head := func(hue, icon, ascii, name string) string {
		return bold(hue, s.icon(icon, ascii)+name)
	}
	return []string{
		head(t.Green, "  ", "+  ", "New"),
		"   Page tabs on the top bar; press 1-4 or Tab to switch",
		"   Downloads as a table: size, progress, speed, average and ETA",
		"   Live highlight on running transfers, pulsing status marker", "",
		head(t.A3, "  ", "*  ", "Improved"),
		"   Calmer palette; color now only marks data, state and selection",
		"   Traffic graph with a smooth filled area and fewer guides",
		"   Footer shows only the keys that apply to the current page",
		"   Selected transfer card with source, segments and proxy",
		"   Settings explain the highlighted option",
		"   Clearer dialogs, help and speed test results", "",
		head(t.Yellow, "  ", "!  ", "Fixed"),
		"   Progress no longer repeats the same numbers on every row",
		"   Rates are written with a space, such as 4.4 MiB/s",
	}
}

var settingHints = map[string]string{
	"Theme":             "Colors for the whole interface; the preview updates as you move.",
	"Layout":            "full, split, compact or minimal. Split needs a wide terminal.",
	"Font family":       "Nerd Font used for icons. Pick an installed one, or use --no-icons.",
	"Animations":        "Smooth progress, selection glide and the live highlight.",
	"Default folder":    "Where new downloads are saved.",
	"Segments":          "Parallel connections for each file, 1 to 32.",
	"Concurrent files":  "How many files download at the same time, 1 to 32.",
	"Speed limit (B/s)": "Total cap in bytes per second. 0 means unlimited.",
	"Proxy":             "system, none or a named proxy, used for every transfer.",
	"Test proxy":        "Checks the proxy and reports latency and exit address.",
	"Notifications":     "Show a message when a transfer finishes or fails.",
	"Changelog":         "What changed in this version.",
}

func (s *screen) pageView() {
	t, w := s.t, min(78, s.w-4)
	y := s.top
	if s.bottom-y >= 16 {
		y += min(3, (s.bottom-y-14)/2)
	}
	var title, note string
	var lines []string
	switch s.page {
	case "settings", "picker", "files", "servers":
		s.options(y, w)
		return
	case "help":
		title = "Keyboard shortcuts"
		lines = s.helpLines(w)
	case "changes":
		title, note = "Changelog", "v"+version
		lines = s.changeLines()
	case "cancel":
		y = max(s.top, (s.top+s.bottom-9)/2)
		s.dialog(y, min(w, 56), "Cancel download?", t.Yellow, []string{bold(t.FG, ansi.Truncate(clean(filepath.Base(s.job().Path)), min(w, 56)-4, s.icon("…", "~"))), color(t.Yellow, "Partial data will be lost.")})
		return
	case "license":
		title = "Speed test"
		lines = strings.Split(ansi.Wrap(speedNotice, w, ""), "\n")
	case "speed":
		title, note = "Speed test", "Built-in HTTP"
		if s.speed.stop == nil && len(s.speed.history) == 0 && s.bottom-s.top >= 9 {
			y = (s.top + s.bottom - 6) / 2
			s.center(y, s.section(title, t.dim(note), w))
			s.center(y+2, t.dim("Server  ")+s.speedServer())
			s.buttons(y+5, []string{"enter Run test", "s Server"}, true)
			return
		}
		lines = s.speedLines(w)
	}
	if s.page == "license" {
		y = max(s.top, (s.top+s.bottom-len(lines)-3)/2)
	}
	n := s.bottom - y - 1
	if n > len(lines) {
		lines = append([]string{""}, lines...)
	}
	s.scroll = min(s.scroll, max(0, len(lines)-n))
	if n < len(lines) {
		note = fmt.Sprintf("%d / %d", s.scroll+n, len(lines))
	}
	s.center(y, s.section(title, t.dim(note), w))
	for i, line := range lines[s.scroll:min(len(lines), s.scroll+n)] {
		s.center(y+1+i, fit(line, w))
	}
}

func (s *screen) options(y, w int) {
	t, p := s.t, s.prefs
	title, index, n := "Settings", p.row, len(labels)
	note := ""
	switch s.page {
	case "files":
		title, index, n = "Select files", s.pick.cursor, len(s.pick.files)
		count := 0
		for _, v := range s.pick.chosen {
			if v {
				count++
			}
		}
		note = fmt.Sprintf("%d of %d selected", count, n)
	case "servers":
		title, index, n = "Server", s.speed.index, len(s.speed.servers)
		note = "Ookla / Cloudflare"
	case "picker":
		title, index, n = labels[p.row], p.cursor, len(p.options)
	}
	height := s.bottom - y - 1
	if height > n {
		height--
	}
	describe := s.page == "settings" && height >= n+3
	if describe {
		height -= 2
	}
	if height < n && note == "" {
		note = fmt.Sprintf("%d / %d", index+1, n)
	}
	s.center(y, s.section(title, t.dim(note), w))
	y = y + 1
	if height >= n {
		y++
	}
	first := min(max(0, index-height/2), max(0, n-height))
	for i := first; i < min(n, first+height); i++ {
		line := ""
		switch s.page {
		case "files":
			f := s.pick.files[i]
			mark := t.dim("[ ]")
			if s.pick.chosen[i] {
				mark = color(t.Green, "[x]")
			}
			line = pair(mark+"  "+clean(filepath.Base(f.Path)), t.dim("  "+qty(float64(f.Size))), w-3)
		case "servers":
			host := s.speed.servers[i]
			line = pair(clean(host.Name), t.dim("  "+clean(host.ID)), w-3)
		default:
			line = s.setting(i, w-3)
		}
		hover := s.target(hit{(s.w - w) / 2, y, w, 1, "option", i})
		s.center(y, s.row(line, i == index, hover, w))
		y++
	}
	if describe {
		s.center(y+1, t.dim(fit(settingHints[labels[index]], w)))
	}
}

func (s *screen) setting(i, w int) string {
	c, p, t := s.a.cfg, s.prefs, s.t
	toggle := func(enabled bool) string {
		if enabled {
			return color(t.Green, s.icon("  ", "")+"On")
		}
		return t.dim(s.icon("  ", "") + "Off")
	}
	limit := "Unlimited"
	if c.Limit > 0 {
		limit = rate(float64(c.Limit))
	}
	values := []string{c.Theme, c.Layout, c.Font, toggle(c.Animations), clean(c.Dir), fmt.Sprint(c.Segments), fmt.Sprint(c.Jobs), limit, proxyLabel(c.Proxy.Default), s.icon("Run  ›", "Run >"), toggle(c.Notifications), "v" + version}
	label := ""
	if s.page == "picker" {
		values = p.options
	} else {
		n := min(23, w*2/5)
		label = t.dim(fit(ansi.Truncate(labels[i], n-1, s.icon("…", "~")), n))
		w -= n
	}
	value := values[i]
	kind := i
	if s.page == "picker" {
		kind = p.row
	}
	extra := ""
	switch kind {
	case 0:
		theme := themeByName(value)
		for _, hue := range []string{theme.A1, theme.A2, theme.A3, theme.Green, theme.Yellow, theme.Red} {
			extra += color(hue, s.icon("▄▄", "##")) + " "
		}
	case 2:
		if p.fonts != nil {
			extra = t.dim("  not installed")
			if p.fonts[value] {
				extra = color(t.Green, "  installed")
			}
		}
	}
	if w < 30 {
		extra = ""
	}
	return label + pair(value, extra, w)
}

func (s *screen) speedServer() string {
	id := clean(s.a.cfg.SpeedID)
	if id == "" {
		return "Automatic"
	} else if id == "cloudflare" {
		return "Cloudflare"
	}
	for _, host := range s.speed.servers {
		if host.ID == id {
			return clean(host.Name)
		}
	}
	return "Ookla #" + id
}

// tiles lays out labelled values in equal columns.
func (s *screen) tiles(w int, items [][2]string) []string {
	t := s.t
	cell := w / len(items)
	var label, value string
	for _, it := range items {
		label += t.dim(fit(it[0], cell))
		value += fit(it[1], cell)
	}
	return []string{label, value}
}

func (s *screen) speedLines(w int) []string {
	t, p := s.t, s.speed
	lines := []string{t.dim("Server  ") + s.speedServer()}
	if p.stop != nil {
		if progress := p.progress.Load(); progress != nil {
			lines = append(lines, "", s.section(strings.ToUpper(progress.Stage), "", w),
				color(t.A3, s.icon("↓ ", "D ")+bold(t.A3, qty(float64(progress.Down))))+"    "+color(t.A1, s.icon("↑ ", "U ")+bold(t.A1, qty(float64(progress.Up)))))
		}
		v := s.readings(w, 0)
		return append(lines, s.graph(v, 8, 0)...)
	}
	if len(p.history) == 0 {
		return append(lines, "", t.dim("No saved tests"))
	}
	r := p.history[len(p.history)-1]
	lines = append(lines, t.dim("Last result via "+clean(r.Backend+s.icon("  ·  ", "  |  ")+r.Server)), "")
	lines = append(lines, s.tiles(w, [][2]string{
		{"PING", bold(t.FG, fmt.Sprintf("%.1f", r.Ping)) + t.dim(" ms")},
		{"JITTER", bold(t.FG, fmt.Sprintf("%.1f", r.Jitter)) + t.dim(" ms")},
		{"DOWNLOAD", bold(t.A3, fmt.Sprintf("%.1f", r.Down)) + t.dim(" Mbps")},
		{"UPLOAD", bold(t.A1, fmt.Sprintf("%.1f", r.Up)) + t.dim(" Mbps")},
	})...)
	lines = append(lines, "", s.section("History", t.dim("Mbps"), w))
	var maxDown, maxUp float64
	for _, v := range p.history {
		maxDown, maxUp = max(maxDown, v.Down), max(maxUp, v.Up)
	}
	bars := w >= 66
	head := fit("DATE", 14) + rpad("PING", 9)
	if bars {
		head += "  " + fit("DOWNLOAD", 17) + "  " + fit("UPLOAD", 13)
	} else {
		head += rpad("DOWN", 9) + rpad("UP", 9)
	}
	lines = append(lines, color(t.faint(), fit(head+"  SERVER", w)))
	for i := len(p.history) - 1; i >= 0 && len(lines) < 200; i-- {
		v := p.history[i]
		line := t.dim(fit(v.Time.Local().Format("Jan 02 15:04"), 14)) + rpad(fmt.Sprintf("%.1f ms", v.Ping), 9)
		if bars {
			line += "  " + s.meter(v.Down/max(1, maxDown), t.A3, 8, false) + " " + color(t.A3, rpad(fmt.Sprintf("%.1f", v.Down), 8)) +
				"  " + s.meter(v.Up/max(1, maxUp), t.A1, 6, false) + " " + color(t.A1, rpad(fmt.Sprintf("%.1f", v.Up), 6))
		} else {
			line += color(t.A3, rpad(fmt.Sprintf("%.1f", v.Down), 9)) + color(t.A1, rpad(fmt.Sprintf("%.1f", v.Up), 9))
		}
		lines = append(lines, line+"  "+clean(v.Server))
	}
	return lines
}
