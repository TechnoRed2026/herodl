package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"herodl/internal/transfer"
)

func TestTabKeys(t *testing.T) {
	m := testModel(t)
	m.a.cfg.Accepted = true
	for _, c := range [][2]string{{"2", "traffic"}, {"4", "settings"}, {"3", "speed"}, {"1", ""}} {
		m.key(c[0])
		if m.page != c[1] {
			t.Fatalf("key %s opened %q, want %q", c[0], m.page, c[1])
		}
	}
	for _, want := range []string{"traffic", "speed", "settings", ""} {
		m.key("tab")
		if m.page != want {
			t.Fatalf("tab opened %q, want %q", m.page, want)
		}
	}
	m.key("shift+tab")
	if m.page != "settings" {
		t.Fatalf("shift+tab opened %q", m.page)
	}
	m.a.cfg.Accepted = false
	m.key("3")
	if m.page != "license" {
		t.Fatal("speed test skipped the notice")
	}
	// A confirmation owns the keyboard.
	m.page = ""
	m.key("x")
	m.key("2")
	if m.page != "cancel" {
		t.Fatal("tab key left a confirmation")
	}
}

func TestTabClicks(t *testing.T) {
	m := testModel(t)
	m.a.cfg.Accepted = true
	for _, name := range []string{"Traffic", "Speed test", "Settings", "Downloads"} {
		clickLabel(t, m, name)
		want := map[string]string{"Traffic": "traffic", "Speed test": "speed", "Settings": "settings", "Downloads": ""}[name]
		if m.page != want {
			t.Fatalf("clicking %q opened %q", name, m.page)
		}
	}
}

func TestMeterWidth(t *testing.T) {
	m := testModel(t)
	s := screen{model: m, t: m.theme()}
	for _, ascii := range []bool{false, true} {
		for _, anim := range []bool{false, true} {
			m.ascii, m.a.cfg.Animations = ascii, anim
			m.last = m.start.Add(1300 * time.Millisecond)
			for w := 1; w <= 40; w++ {
				for i := 0; i <= 100; i++ {
					x := float64(i) / 100
					got := s.meter(x, s.t.A3, w, i%2 == 0)
					if lipgloss.Width(got) != w {
						t.Fatalf("ascii=%t w=%d x=%.2f: width %d", ascii, w, x, lipgloss.Width(got))
					}
				}
			}
		}
	}
	m.ascii = true
	if got := ansi.Strip(s.meter(.5, s.t.A3, 10, false)); got != "#####-----" {
		t.Fatalf("ascii bar %q", got)
	}
	m.ascii = false
	if got := ansi.Strip(s.meter(0, s.t.A3, 4, false)); got != "    " {
		t.Fatalf("empty bar %q", got)
	}
	// Eighths of a cell: 3/8 of 4 cells is one cell and a partial one.
	if got := ansi.Strip(s.meter(.375, s.t.A3, 4, false)); got != " ▌  " && got != "  ▌ " && !strings.Contains(got, "▌") {
		t.Fatalf("partial cell %q", got)
	}
	// Never look finished before the last byte, never look idle after the first.
	if got := ansi.Strip(s.meter(.999, s.t.A3, 4, false)); !strings.ContainsAny(got, "▏▎▍▌▋▊▉") {
		t.Fatalf("almost-done bar looks complete: %q", got)
	}
	if got := ansi.Strip(s.meter(.0001, s.t.A3, 4, false)); !strings.Contains(got, "▏") {
		t.Fatalf("started bar looks empty: %q", got)
	}
}

func TestFormatting(t *testing.T) {
	for in, want := range map[float64]string{0: "0 B", 1023: "1023 B", 1024: "1.0 KiB", 4.4 * (1 << 20): "4.4 MiB", 2 << 30: "2.0 GiB", -1: "?"} {
		if got := qty(in); got != want {
			t.Errorf("qty(%g) = %q, want %q", in, got, want)
		}
	}
	if got := rate(1536); got != "1.5 KiB/s" {
		t.Errorf("rate: %q", got)
	}
	for in, want := range map[time.Duration]string{0: "0s", 900 * time.Millisecond: "1s", 59 * time.Second: "59s", 61 * time.Second: "1m01s",
		time.Hour + 2*time.Minute + 59*time.Second: "1h02m", 50*time.Hour + 30*time.Minute: "50h30m", 120 * time.Hour: "5d00h"} {
		if got := dur(in); got != want {
			t.Errorf("dur(%v) = %q, want %q", in, got, want)
		}
	}
	if got := joinFit([]string{"2 active", "1 queued", "3 done"}, " | ", 20); got != "2 active | 1 queued" {
		t.Errorf("joinFit kept %q", got)
	}
	if got := joinFit([]string{"averylongfirstpart"}, " | ", 5); got != "" {
		t.Errorf("joinFit overflowed: %q", got)
	}
}

func TestTableColumns(t *testing.T) {
	m := testModel(t)
	m.jobs = []transfer.Job{
		{ID: 1, Status: "running", Done: 5 << 20, Total: 20 << 20, Speed: 3 << 20, Elapsed: 4 * time.Second, Received: 5 << 20, Request: transfer.Request{Path: "/x/a-very-long-file-name-for-a-test.iso"}},
		{ID: 2, Status: "complete", Done: 9 << 20, Total: 9 << 20, Elapsed: 3 * time.Second, Received: 9 << 20, Request: transfer.Request{Path: "/x/b.zip"}},
		{ID: 3, Status: "failed", Done: 1, Total: 100, Request: transfer.Request{Path: "/x/c.bin"}},
		{ID: 4, Status: "queued", Request: transfer.Request{Path: "/x/d.bin"}},
	}
	s := screen{model: m, t: m.theme()}
	for _, ascii := range []bool{false, true} {
		m.ascii = ascii
		for _, w := range []int{26, 38, 54, 70, 92, 116, 150} {
			rows := s.queue(w, 12)
			if len(rows) != 5 {
				t.Fatalf("w=%d: want header and four rows, got %d", w, len(rows))
			}
			for _, row := range rows {
				if lipgloss.Width(row) > w {
					t.Fatalf("w=%d: row too wide (%d): %q", w, lipgloss.Width(row), ansi.Strip(row))
				}
			}
			head := ansi.Strip(rows[0])
			for col, show := range map[string]bool{"SIZE": w >= 92, "PROGRESS": w >= 38, "SPEED": w >= 54, "AVG": w >= 116, "ETA": w >= 70} {
				if strings.Contains(head, col) != show {
					t.Fatalf("w=%d: column %s shown=%t\n%s", w, col, !show, head)
				}
			}
		}
	}
	// The list keeps the selection in view and reports where it is.
	m.jobs = nil
	for i := 1; i <= 40; i++ {
		m.jobs = append(m.jobs, transfer.Job{ID: i, Status: "paused", Request: transfer.Request{Path: strings.Repeat("n", 3) + string(rune('a'+i%26))}})
	}
	m.selected = 33
	rows := s.queue(80, 10)
	if len(rows) != 10 || !strings.Contains(ansi.Strip(rows[0]), "34 / 40") {
		t.Fatalf("missing position note:\n%s", ansi.Strip(strings.Join(rows, "\n")))
	}
}

func TestStatusMarkers(t *testing.T) {
	m := testModel(t)
	s := screen{model: m, t: m.theme()}
	for _, status := range []string{"running", "complete", "paused", "failed", "canceled", "queued", ""} {
		for _, ascii := range []bool{false, true} {
			m.ascii = ascii
			got := ansi.Strip(s.mark(transfer.Job{Status: status}))
			if lipgloss.Width(got) != 1 {
				t.Errorf("%q ascii=%t: marker %q is not one cell", status, ascii, got)
			}
			if ascii && got[0] > 127 {
				t.Errorf("%q: non-ASCII marker", status)
			}
		}
	}
}

func TestHintsFitAndClick(t *testing.T) {
	m := testModel(t)
	for _, w := range []int{30, 44, 60, 80, 140} {
		m.w, m.h = w, 24
		view := ansi.Strip(m.View())
		last := strings.Split(view, "\n")[m.h-1]
		if lipgloss.Width(last) != w {
			t.Fatalf("w=%d: hint bar is %d wide", w, lipgloss.Width(last))
		}
		if !strings.Contains(last, "Add") {
			t.Fatalf("w=%d: primary hint dropped: %q", w, last)
		}
	}
	m.w, m.h = 100, 24
	clickLabel(t, m, "Pause")
	if m.status == "" && m.page != "" {
		t.Fatal("pause hint opened a page")
	}
	clickLabel(t, m, "Help")
	if m.page != "help" {
		t.Fatalf("help hint opened %q", m.page)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.page != "" {
		t.Fatal("esc did not leave help")
	}
}
