package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"herodl/internal/traffic"
)

func TestRaster(t *testing.T) {
	for _, inverted := range []bool{false, true} {
		grid := raster([]float64{0, 0, 10, 10}, 10, 4, inverted)
		low, high := 3, 0
		if inverted {
			low, high = high, low
		}
		if grid[low][0] == 0 || grid[high][1] == 0 || grid[high][0] != 0 || grid[low][1] != 0 {
			t.Fatalf("wrong endpoints (inverted=%t): %v", inverted, grid)
		}
		for _, row := range grid {
			// A full-height step crosses all four dot levels in every row.
			for _, level := range []byte{0x09, 0x12, 0x24, 0xc0} {
				if (row[0]|row[1])&level == 0 {
					t.Fatalf("disconnected trace: %v", grid)
				}
			}
		}
	}
}

func TestTrafficScale(t *testing.T) {
	for peak, want := range map[float64]string{
		.1: "1B/s", 1023: "1KiB/s", 1025: "1.5KiB/s", 255 << 10: "300KiB/s",
		20 << 20: "20MiB/s", (20 << 20) + .00000001: "20MiB/s", 1 << 60: "1EiB/s",
	} {
		if got := tickLabel(scale(peak)); got != want {
			t.Errorf("peak %g: got %q, want %q", peak, got, want)
		}
	}
}

func TestGraphLanes(t *testing.T) {
	m := testModel(t)
	s := screen{model: m, t: m.theme()}
	for _, w := range []int{26, 38, 48, 101} {
		for _, h := range []int{4, 7, 13} {
			for _, m.ascii = range []bool{false, true} {
				for _, b := range []traffic.Bytes{{}, {Down: 20 << 20}, {Up: 300 << 10}, {Down: 20 << 20, Up: 300 << 10}} {
					v := s.readings(w, 0)
					v.Current = b
					v.Down[0], v.Up[0] = float64(b.Down), float64(b.Up)
					lines := s.graph(v, h, 0)
					plot := ansi.Strip(strings.Join(lines, "\n"))
					if len(lines) != h || !strings.Contains(plot, "-60s") || !strings.HasSuffix(plot, "now") ||
						strings.Contains(plot, "No traffic") != (b == (traffic.Bytes{})) ||
						strings.Contains(plot, "20MiB/s") != (b.Down > 0) || strings.Contains(plot, "300KiB/s") != (b.Up > 0) {
						t.Fatalf("incorrect labels for %+v:\n%s", b, plot)
					}
					if m.ascii && strings.IndexFunc(plot, func(r rune) bool { return r > 127 }) >= 0 {
						t.Fatalf("non-ASCII chart:\n%s", plot)
					}
					for _, line := range lines {
						if lipgloss.Width(line) > w {
							t.Fatalf("chart exceeds width %d:\n%s", w, plot)
						}
					}
					if h == 13 && b.Down*b.Up > 0 {
						if !strings.Contains(lines[6], "0") || !strings.Contains(lines[3], "10MiB/s") || !strings.Contains(lines[9], "150KiB/s") {
							t.Fatalf("mirrored axes misaligned:\n%s", plot)
						}
					}
				}
			}
		}
	}
}

func TestTrafficControls(t *testing.T) {
	m := testModel(t)
	m.a.meter.Add(1, 20<<20, 300<<10)
	m.last = time.Now().Add(time.Second)
	for _, i := range []int{1, 0, 2} {
		clickLabel(t, m, graphWindows[i].name)
		if m.window != i || m.page != "" {
			t.Fatalf("wrong range %d, page %q", m.window, m.page)
		}
	}
	clickLabel(t, m, "now")
	view := ansi.Strip(m.View())
	if m.page != "traffic" || !strings.Contains(view, "1h average") || !strings.Contains(view, "Peak") ||
		!strings.Contains(view, "20.0 MiB/s") || !strings.Contains(view, "300.0 KiB/s") {
		t.Fatalf("missing expanded statistics:\n%s", view)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("g")})
	if m.window != 0 {
		t.Fatal("window didn't wrap")
	}
	m.w, m.h, m.ascii = 30, 9, true
	clickLabel(t, m, "5m")
	view = ansi.Strip(m.View())
	if m.window != 1 || !strings.Contains(view, "-2:30") || !strings.Contains(view, "now") || lipgloss.Height(view) != m.h {
		t.Fatalf("narrow traffic view:\n%s", view)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.page != "" || m.window != 1 {
		t.Fatal("returning to transfers lost window selection")
	}
	m.jobs = nil
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("G")})
	if m.page != "traffic" {
		t.Fatal("history unavailable with empty queue")
	}
	m.key("G")
	if m.page != "" {
		t.Fatal("G did not collapse")
	}
}
