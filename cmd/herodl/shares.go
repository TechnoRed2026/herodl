package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"
	"herodl/internal/resolve"
	"herodl/internal/transfer"
)

func refresh(ctx context.Context, c *http.Client, r transfer.Request) (transfer.Request, error) {
	files, err := resolve.New(ctx, c, "").Resolve(r.Source)
	if err != nil {
		if errors.Is(err, resolve.ErrPassword) {
			return r, errors.New("password not saved; add the protected share again")
		}
		return r, err
	}
	for _, f := range files {
		if f.Name == r.SourceName && (f.Size < 0 || r.Size < 0 || f.Size == r.Size) {
			r.Headers, r.URL = f.Headers, f.URL
			return r, nil
		}
	}
	return r, errors.New("file no longer listed; reopen share")
}

type selection struct {
	files  []transfer.Request
	chosen []bool
	cursor int
}

func (m *model) choose(k string) tea.Cmd {
	s := &m.pick
	switch k {
	case "up", "k":
		s.cursor = max(0, s.cursor-1)
	case "down", "j":
		s.cursor = min(len(s.files)-1, s.cursor+1)
	case " ":
		s.chosen[s.cursor] = !s.chosen[s.cursor]
	case "a":
		v := !s.chosen[s.cursor]
		for i := range s.chosen {
			s.chosen[i] = v
		}
	case "esc":
		m.page = ""
		m.pick = selection{}
	case "enter":
		var files []transfer.Request
		for i, v := range s.chosen {
			if v {
				files = append(files, s.files[i])
			}
		}
		if len(files) == 0 {
			m.status = "Select at least one file"
			return nil
		}
		m.page = ""
		m.pick = selection{}
		return m.enqueue(files)
	}
	return nil
}
func (m *model) checklist() []string {
	s := m.pick
	lines := []string{color(m.theme().A3, fmt.Sprintf("SELECT FILES   %d / %d", s.cursor+1, len(s.files)))}
	for i := max(0, s.cursor-m.h+7); i < len(s.files) && len(lines) < m.h-5; i++ {
		mark := "[ ]"
		if s.chosen[i] {
			mark = "[x]"
		}
		f := s.files[i]
		line := fmt.Sprintf("%s  %-10s %s", mark, qty(float64(f.Size)), clean(filepath.Base(f.Path)))
		if i == s.cursor {
			line = color(m.theme().A1, "> "+line)
		} else {
			line = "  " + line
		}
		lines = append(lines, line)
	}
	return lines
}
