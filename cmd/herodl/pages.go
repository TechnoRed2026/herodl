package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"herodl/internal/traffic"
)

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
		actions := []string{"a Add URL or list", "v Paste", "j/k Select file", "Space Pause / resume", "r Retry", "x Cancel", "o Open file", "d Open folder", "n Rename", "f Move", "l Limit speed", "b Segments", "p File proxy", "g Graph window", "G Expand traffic", "t Speed test", "s Settings", "c Changes", "q Quit"}
		cols := 1
		if w >= 50 {
			cols = 2
		}
		for i, action := range actions {
			k, v, _ := strings.Cut(action, " ")
			if i%cols == 0 {
				lines = append(lines, "")
			}
			lines[i/cols] += fit(color(t.A3, fit(k, 7))+v, w/cols)
		}
	case "changes":
		title, note = "Changelog", "v"+version
		lines = []string{
			bold(t.Green, s.icon("\uf067  ", "+  ")+"New"),
			"   Quick add and paste on the first screen",
			"   Full-screen traffic with clickable time ranges", "",
			bold(t.A3, s.icon("\uf0e7  ", "*  ")+"Improved"),
			"   Separate download and upload traces with speed and time axes",
			"   File progress, transfer details and speed test history",
			"   Actions follow the selected transfer", "",
			bold(t.Yellow, s.icon("\uf0ad  ", "!  ")+"Fixed"),
			"   Steady transfers no longer dip at the live edge",
			"   Pasted URLs no longer trigger dashboard shortcuts",
			"   Enter waits for the clipboard in Add URL",
			"   Malformed links stay editable",
			"   Double-pasted links now use the original URL",
			"   Clearer errors for malformed links",
			"   Mouse targets now follow scrolling and resizing",
			"   Selection colors cover the entire row",
		}
	case "cancel":
		title = "Cancel download?"
		lines = []string{clean(filepath.Base(s.job().Path)), color(t.Yellow, "Partial data will be lost.")}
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
	if s.page == "license" || s.page == "cancel" {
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
		note = fmt.Sprintf("%d selected", count)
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
	if height < n && note == "" {
		note = fmt.Sprintf("%d / %d", index+1, n)
	}
	s.center(y, s.section(title, t.dim(note), w))
	y = s.bottom - height
	first := min(max(0, index-height/2), max(0, n-height))
	for i := first; i < min(n, first+height); i++ {
		line := ""
		switch s.page {
		case "files":
			f := s.pick.files[i]
			mark := "[ ]"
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
}

func (s *screen) setting(i, w int) string {
	c, p, t := s.a.cfg, s.prefs, s.t
	toggle := func(enabled bool) string {
		if enabled {
			return color(t.Green, s.icon("\uf205  ", "")+"On")
		}
		return t.dim(s.icon("\uf204  ", "") + "Off")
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

func (s *screen) speedLines(w int) []string {
	t, p := s.t, s.speed
	lines := []string{t.dim("Server    ") + s.speedServer()}
	if p.stop != nil {
		if progress := p.progress.Load(); progress != nil {
			lines = append(lines, s.section(strings.ToUpper(progress.Stage), "", w), color(t.A3, "DL "+qty(float64(progress.Down)))+"   "+color(t.A1, "UL "+qty(float64(progress.Up))))
		}
		v := s.readings(w, 0)
		return append(lines, s.graph(v, 8, 0)...)
	}
	if len(p.history) == 0 {
		return append(lines, "", t.dim("No saved tests"))
	}
	r := p.history[len(p.history)-1]
	lines = append(lines, "", clean(r.Backend+"  /  "+r.Server),
		fmt.Sprintf("Ping %.1f ms   Jitter %.1f ms", r.Ping, r.Jitter),
		bold(t.A3, fmt.Sprintf("DL %.2f Mbps", r.Down))+"   "+bold(t.A1, fmt.Sprintf("UL %.2f Mbps", r.Up)), "", s.section("History", t.dim("Mbps"), w))
	var down, up []float64
	for _, result := range p.history[max(0, len(p.history)-w+4):] {
		down = append(down, result.Down)
		up = append(up, result.Up)
	}
	lines = append(lines, color(t.A3, "DL  "+traffic.Spark(down, traffic.Peak(down), s.ascii)), color(t.A1, "UL  "+traffic.Spark(up, traffic.Peak(up), s.ascii)), "")
	for i := len(p.history) - 1; i >= 0 && len(lines) < s.h; i-- {
		v := p.history[i]
		lines = append(lines, t.dim(v.Time.Local().Format("Jan 02 15:04"))+fmt.Sprintf("  %6.1f ms  ", v.Ping)+color(t.A3, fmt.Sprintf("%8.2f", v.Down))+color(t.A1, fmt.Sprintf("%9.2f  ", v.Up))+clean(v.Server))
	}
	return lines
}
