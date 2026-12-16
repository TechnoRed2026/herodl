package main

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"herodl/internal/resolve"
	"herodl/internal/traffic"
	"herodl/internal/transfer"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDelayedFolderPrompt(t *testing.T) {
	m := testModel(t)
	m.key("x")
	m.Update(filesMsg{err: resolve.ErrPassword, source: "first"})
	m.Update(filesMsg{files: make([]transfer.Request, 2)})
	if m.page != "cancel" || m.field != "" {
		t.Fatal("late resolver interrupted a confirmation")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.page != "" || m.field != "folder password" || m.pending != "first" {
		t.Fatal("password prompt lost")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.page != "files" || m.pending != "" || len(m.pick.files) != 2 {
		t.Fatal("checklist lost")
	}
}

func testModel(t *testing.T) *model {
	t.Helper()
	base := t.TempDir()
	meter, err := traffic.Load(filepath.Join(base, "traffic"))
	if err != nil {
		t.Fatal(err)
	}
	a := &app{base: base, meter: meter, cfg: settings{Layout: "split", Jobs: 1, Segments: 8}}
	a.q, err = transfer.Load(filepath.Join(base, "jobs"), a.options())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.q.Close() })
	return &model{ctx: t.Context(), a: a, w: 100, h: 24, last: time.Now(), eased: map[int]float64{}, jobs: []transfer.Job{{ID: 1, Status: "running", Request: transfer.Request{Path: strings.Repeat("x", 130)}}}}
}
func TestFrames(t *testing.T) {
	m := testModel(t)
	for _, m.ascii = range []bool{false, true} {
		for _, m.w = range []int{32, 78, 100, 165} {
			for _, m.h = range []int{9, 14, 24, 46} {
				view := m.View()
				if lipgloss.Width(view) != m.w || lipgloss.Height(view) != m.h {
					t.Fatalf("expected %dx%d:\n%s", m.w, m.h, view)
				}
				if m.ascii && strings.ContainsAny(view, "❯─↓↑") {
					t.Fatal("missing fallback")
				}
			}
		}
	}
}
func TestStrictConfirmation(t *testing.T) {
	m := testModel(t)
	m.key("x")
	for _, k := range []string{"enter", " ", "Y", "q", "down"} {
		if m.key(k) != nil || m.page != "cancel" {
			t.Fatal("accepted", k)
		}
	}
	m.key("esc")
	if m.page != "" {
		t.Fatal("escape ignored")
	}
}
func TestThemePreviewAndLicense(t *testing.T) {
	m := testModel(t)
	m.key("s")
	m.key("enter")
	m.key("down")
	if m.theme().Name != "dracula" {
		t.Fatal("missing preview")
	}
	m.key("esc")
	if m.theme().Name != "hero" {
		t.Fatal("saved unconfirmed preview")
	}
	m.key("esc")
	m.key("t")
	m.key("enter")
	if m.page != "license" || m.a.cfg.Accepted {
		t.Fatal("implicit consent")
	}
	m.key("n")
	if m.page != "" {
		t.Fatal("expected dashboard")
	}
}
