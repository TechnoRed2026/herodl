package main

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

type fontsMsg map[string]bool
type preferences struct {
	fonts       fontsMsg
	row, cursor int
	options     []string
}

var labels = []string{"Theme", "Layout", "Font family", "Animations", "Default folder", "Segments", "Concurrent files", "Speed limit (B/s)", "Proxy", "Test proxy", "Notifications", "Changelog"}

func (m *model) clickOption(i int) tea.Cmd {
	var index *int
	var n int
	key := "enter"
	switch m.page {
	case "files":
		index, n, key = &m.pick.cursor, len(m.pick.files), " "
	case "servers":
		index, n = &m.speed.index, len(m.speed.servers)
	case "settings":
		index, n = &m.prefs.row, len(labels)
	case "picker":
		index, n = &m.prefs.cursor, len(m.prefs.options)
	}
	if i < 0 || i >= n {
		return nil
	}
	*index = i
	return m.key(key)
}
func (m *model) settingsKey(k string) tea.Cmd {
	p, c := &m.prefs, &m.a.cfg
	index, n := &p.row, len(labels)
	if m.page == "picker" {
		index, n = &p.cursor, len(p.options)
	}
	switch k {
	case "esc", "q":
		if m.page == "picker" {
			m.page = "settings"
		} else {
			m.page = ""
		}
		return nil
	case "up", "k":
		*index = (*index + n - 1) % n
		return nil
	case "down", "j":
		*index = (*index + 1) % n
		return nil
	case "enter", " ":
	default:
		return nil
	}
	label := labels[p.row]
	if m.page == "picker" {
		m.page = "settings"
		return m.applySetting(label, p.options[p.cursor])
	}
	var current string
	switch label {
	case "Theme":
		p.options = nil
		for _, t := range themes {
			p.options = append(p.options, t.Name)
		}
		current = c.Theme
	case "Font family":
		p.options = slices.Sorted(maps.Keys(p.fonts))
		current = c.Font
	case "Proxy":
		p.options = append([]string{"system", "none"}, slices.Sorted(maps.Keys(c.Proxy.Named))...)
		current = c.Proxy.Default
	case "Layout":
		p.options = []string{"full", "split", "compact", "minimal"}
		current = c.Layout
	case "Test proxy":
		proxy, ctx := c.Proxy, m.ctx
		m.status = "Checking proxy..."
		return func() tea.Msg { text, err := proxy.Test(ctx, ""); return notice{text, err} }
	case "Changelog":
		m.page = "changes"
		return nil
	case "Default folder":
		return m.edit(label, c.Dir)
	case "Segments":
		return m.edit(label, fmt.Sprint(c.Segments))
	case "Concurrent files":
		return m.edit(label, fmt.Sprint(c.Jobs))
	case "Speed limit (B/s)":
		return m.edit(label, fmt.Sprint(c.Limit))
	default:
		return m.applySetting(label, "")
	}
	if len(p.options) > 0 {
		p.cursor = max(0, slices.Index(p.options, current))
		m.page = "picker"
	}
	return nil
}
func (m *model) applySetting(label, value string) tea.Cmd {
	c := &m.a.cfg
	switch label {
	case "Theme":
		c.Theme = value
	case "Font family":
		c.Font = value
	case "Layout":
		c.Layout = value
	case "Proxy":
		c.Proxy.Default = value
	case "Animations":
		c.Animations = !c.Animations
	case "Notifications":
		c.Notifications = !c.Notifications
	case "Default folder":
		if strings.TrimSpace(value) == "" {
			m.status = "Folder cannot be empty"
			return nil
		}
		c.Dir = value
	case "Segments", "Concurrent files", "Speed limit (B/s)":
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil || n < 0 || label != "Speed limit (B/s)" && (n < 1 || n > 32) {
			m.status = "Use 1-32 connections/files or a nonnegative byte limit"
			return nil
		}
		switch label {
		case "Segments":
			c.Segments = int(n)
		case "Concurrent files":
			c.Jobs = int(n)
		default:
			c.Limit = n
		}
	}
	q, opts := m.a.q, m.a.options()
	m.status = label + " updated"
	return tea.Batch(m.persist(), func() tea.Msg { q.Start(opts); return nil })
}
