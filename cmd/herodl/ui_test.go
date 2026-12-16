package main

import (
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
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

func TestDoublePasteThroughAddField(t *testing.T) {
	m := testModel(t)
	m.key("a")
	link := "https://cdn.test/" + strings.Repeat("folder/", 14) + "example.mkv"
	paste := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(link), Paste: true}
	m.Update(paste)
	m.Update(paste)
	_, submit := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	got := submit().(filesMsg)
	if got.err != nil || len(got.files) != 1 || got.files[0].URL != link || got.files[0].Source != "" {
		t.Fatalf("unexpected result: %+v", got)
	}
}

func TestDashboardStreamedURL(t *testing.T) {
	const link = "https://cdn.test/Series/S01/480p/Example.Dubbed.mkv"
	for _, chunkSize := range []int{1, 2, 8, len(link)} {
		for _, empty := range []bool{true, false} {
			m := testModel(t)
			if empty {
				m.jobs = nil
			}
			for i := 0; i < len(link); i += chunkSize {
				m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(link[i:min(len(link), i+chunkSize)])})
			}
			if m.page != "" || m.field != "add" || m.input.Value() != link {
				t.Fatalf("chunk size %d, empty %t: page=%q field=%q input=%q", chunkSize, empty, m.page, m.field, m.input.Value())
			}
			_, submit := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
			got := submit().(filesMsg)
			if got.err != nil || len(got.files) != 1 || got.files[0].URL != link {
				t.Fatalf("unexpected result: %+v", got)
			}
		}
	}
}

func TestAddKeepsInvalidInput(t *testing.T) {
	m := testModel(t)
	m.key("a")
	// Enter may arrive before the asynchronous clipboard response.
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.field != "add" {
		t.Fatal("empty submission lost focus")
	}
	const input = "https://cdn.test/episode. mkv"
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(input), Paste: true})
	_, submit := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	msg := submit()
	m.Update(msg)
	if m.field != "add" || m.input.Value() != input || !strings.Contains(ansi.Strip(m.View()), "Link 2") {
		t.Fatalf("missing input or error:\n%s", ansi.Strip(m.View()))
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m.key("a")
	m.Update(msg)
	if m.input.Value() != "" {
		t.Fatal("stale error replaced a new input")
	}
}

func TestAddAsyncClipboard(t *testing.T) {
	m := testModel(t)
	m.key("a")
	_, paste := m.Update(tea.KeyMsg{Type: tea.KeyCtrlV})
	if paste == nil {
		t.Fatal("clipboard read was not scheduled")
	}
	reply := clipboardMsg{editor: m.editor, text: "https://cdn.test/file.mkv"}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	_, submit := m.Update(reply)
	if submit == nil || m.field != "" {
		t.Fatal("Enter did not wait for the clipboard")
	}
	got := submit().(filesMsg)
	if got.err != nil || len(got.files) != 1 || got.files[0].URL != reply.text {
		t.Fatalf("unexpected result: %+v", got)
	}

	m.key("a")
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlV})
	reply.editor = m.editor
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m.key("a")
	m.Update(reply)
	if m.input.Value() != "" {
		t.Fatal("late clipboard response leaked into a different editor")
	}
}

func TestInvalidClipboardPrivacy(t *testing.T) {
	m := testModel(t)
	for _, text := range []string{"private text", "https://user:private@cdn.test/file"} {
		_, prepare := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Paste: true, Runes: []rune(text)})
		m.Update(prepare())
		if m.field != "" || strings.Contains(ansi.Strip(m.View()), "private") {
			t.Fatal("invalid clipboard contents exposed")
		}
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

func clickLabel(t *testing.T, m *model, text string) {
	t.Helper()
	view := ansi.Strip(m.View())
	for y, line := range strings.Split(view, "\n") {
		if before, _, ok := strings.Cut(line, text); ok {
			m.Update(tea.MouseMsg{X: lipgloss.Width(before), Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
			return
		}
	}
	t.Fatalf("no %q in:\n%s", text, view)
}

func TestEmptyQueueAndComposer(t *testing.T) {
	m := testModel(t)
	m.jobs = nil
	view := ansi.Strip(m.View())
	for _, s := range []string{"Pause", "Cancel", "Traffic", "0B/s"} {
		if strings.Contains(view, s) {
			t.Errorf("idle screen shows %q", s)
		}
	}
	clickLabel(t, m, "URL or .txt")
	if m.field != "add" {
		t.Fatal("composer not focused")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("https://example.org/" + strings.Repeat("data/", 20) + "archive.zip")})
	m.Update(tea.WindowSizeMsg{Width: 42, Height: 12})
	if !strings.Contains(ansi.Strip(m.View()), "archive.zip") {
		t.Fatal("input cursor scrolled out of view")
	}
	clickLabel(t, m, "Back")
	if m.field != "" {
		t.Fatal("back didn't close input")
	}
	clickLabel(t, m, "Add URL")
	if m.field != "add" {
		t.Fatal("add action not clickable")
	}
}

func TestMouseTargetsFollowLayout(t *testing.T) {
	m := testModel(t)
	for id := 2; id <= 22; id++ {
		m.jobs = append(m.jobs, transfer.Job{ID: id, Status: "paused", Request: transfer.Request{Path: fmt.Sprintf("part-%02d", id)}})
	}
	for _, layout := range []string{"full", "split", "compact", "minimal"} {
		m.a.cfg.Layout = layout
		m.selected = 21
		clickLabel(t, m, "part-21")
		if m.selected != 20 || !strings.Contains(ansi.Strip(m.View()), "Resume") {
			t.Fatalf("%s: wrong job or actions", layout)
		}
	}
	m.a.cfg.Layout = "split"
	clickLabel(t, m, "Traffic")
	if m.window != 1 {
		t.Fatal("traffic title didn't change window")
	}
	clickLabel(t, m, "Settings")
	m.Update(tea.WindowSizeMsg{Width: 54, Height: 11})
	clickLabel(t, m, "Theme")
	for range 15 {
		m.key("down")
	}
	clickLabel(t, m, "synthwave")
	if m.a.cfg.Theme != "synthwave" || m.page != "settings" {
		t.Fatal("scrolled theme click failed")
	}
}

func TestSmallPagesAndASCII(t *testing.T) {
	m := testModel(t)
	m.ascii = true
	for _, page := range []string{"", "settings", "help", "changes", "license", "speed", "cancel"} {
		m.page = page
		for _, size := range [][2]int{{30, 9}, {64, 15}, {90, 22}, {150, 43}} {
			m.w, m.h = size[0], size[1]
			view := ansi.Strip(m.View())
			if strings.IndexFunc(view, func(r rune) bool { return r > 127 }) != -1 || lipgloss.Height(view) != m.h {
				t.Fatalf("invalid ASCII %s:\n%s", page, view)
			}
			for _, line := range strings.Split(view, "\n") {
				if lipgloss.Width(line) != m.w {
					t.Fatalf("%s: uneven line %q", page, line)
				}
			}
		}
	}
	m.w, m.h, m.page = 32, 9, "license"
	for range 10 {
		m.key("down")
	}
	view := ansi.Strip(m.View())
	if !strings.Contains(strings.Join(strings.Fields(view), " "), "Transfers use data.") || m.a.cfg.Accepted {
		t.Fatalf("notice cannot be read before consent:\n%s", view)
	}
}

func TestPlotAndStableProgress(t *testing.T) {
	m := testModel(t)
	s := screen{model: m, t: m.theme()}
	v := traffic.View{Up: []float64{0, 2, 0}, Down: []float64{0, 0, 4}}
	lines := s.graph(v, 2)
	if len(lines) != 2 || !strings.HasSuffix(ansi.Strip(lines[0]), " █") || !strings.HasSuffix(ansi.Strip(lines[1]), "██") {
		t.Fatalf("incorrect scale: %q", lines)
	}
	m.jobs[0].Total = 1 << 31
	m.jobs[0].Done = 1 << 30
	m.jobs = append(m.jobs, transfer.Job{ID: 2, Status: "complete", Total: 901, Done: 901})
	rows := s.queue(62, 16)
	column := -1
	for _, row := range rows {
		if before, _, ok := strings.Cut(ansi.Strip(row), "%"); ok {
			if column >= 0 && column != lipgloss.Width(before) {
				t.Fatalf("progress shifted: %q", rows)
			}
			column = lipgloss.Width(before)
		}
	}
	if column < 0 {
		t.Fatal("missing progress")
	}
}
