package main

import (
	"context"
	"errors"
	"fmt"
	"herodl/internal/store"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/atotto/clipboard"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"herodl/internal/resolve"
	"herodl/internal/setup"
	"herodl/internal/transfer"
)

type frame time.Time
type notice struct {
	text string
	err  error
}
type filesMsg struct {
	files  []transfer.Request
	err    error
	source string
}
type clipboardMsg struct {
	editor int
	text   string
	err    error
}
type model struct {
	prefs                       preferences
	speed                       speedPanel
	saving, dirty               bool
	pick                        selection
	pending                     string
	waiting                     []filesMsg
	a                           *app
	ctx                         context.Context
	ascii                       bool
	w, h, selected, window      int
	mouseX, mouseY, scroll      int
	hits                        []hit
	page, field, status, update string
	input                       textinput.Model
	editor                      int
	pasting, submitAfterPaste   bool
	addError                    string
	jobs                        []transfer.Job
	start, last, saved          time.Time
	noticeUntil                 time.Time
	eased                       map[int]float64
	glide                       float64
}
type savedMsg struct{ err error }

func (m *model) persist() tea.Cmd {
	if m.saving {
		m.dirty = true
		return nil
	}
	m.saving = true
	cfg, path := m.a.cfg, filepath.Join(m.a.base, "settings.json")
	return func() tea.Msg { return savedMsg{store.Write(path, cfg)} }
}

func dashboard(ctx context.Context, a *app, ascii bool) error {
	defer restoreConsole()()
	now := time.Now()
	m := &model{ctx: ctx, a: a, ascii: ascii, input: textinput.New(), start: now, last: now, saved: now, eased: map[int]float64{}}
	a.q.Start(a.options())
	m.jobs = a.q.Jobs()
	_, err := tea.NewProgram(m, tea.WithContext(ctx), tea.WithAltScreen(), tea.WithMouseAllMotion()).Run()
	if errors.Is(err, tea.ErrProgramKilled) && ctx.Err() != nil {
		return nil
	}
	return err
}
func (m *model) tick() tea.Cmd {
	delay := time.Second / 20
	if !m.a.cfg.Animations || len(m.jobs) == 0 && time.Since(m.start) > time.Second {
		delay = time.Second / 4
	}
	return tea.Tick(delay, func(t time.Time) tea.Msg { return frame(t) })
}

type updateMsg string

func (m *model) Init() tea.Cmd {
	p := m.a.cfg.Proxy
	return tea.Batch(m.tick(), func() tea.Msg {
		client, err := p.Client("")
		if err != nil {
			return updateMsg("proxy unavailable")
		}
		defer client.CloseIdleConnections()
		return updateMsg(setup.Check(client, version, build))
	})
}
func approach(cur, target, rate, dt float64) float64 {
	return cur + (target-cur)*(1-math.Exp(-rate*dt))
}
func fraction(j transfer.Job) float64 {
	if j.Status == "complete" {
		return 1
	}
	if j.Total <= 0 {
		return 0
	}
	return min(1, float64(j.Done)/float64(j.Total))
}
func (m *model) animate(now time.Time) tea.Cmd {
	dt := now.Sub(m.last).Seconds()
	m.last = now
	if !m.noticeUntil.IsZero() && now.After(m.noticeUntil) {
		m.status = ""
		m.noticeUntil = time.Time{}
	}
	if jobs, ok := m.a.q.TryJobs(); ok {
		if m.a.cfg.Notifications {
			for i, j := range jobs {
				if i < len(m.jobs) && j.Status != m.jobs[i].Status && (j.Status == "complete" || j.Status == "failed") {
					m.status = clean(j.Status + "  " + filepath.Base(j.Path) + "  " + j.Error)
				}
			}
		}
		m.jobs = jobs
	}
	m.selected = max(0, min(m.selected, len(m.jobs)-1))
	m.glide = approach(m.glide, float64(m.selected), 18, dt)
	for _, j := range m.jobs {
		m.eased[j.ID] = approach(m.eased[j.ID], fraction(j), 12, dt)
	}
	if now.Sub(m.saved) >= 10*time.Second {
		m.saved = now
		meter := m.a.meter
		return tea.Batch(m.tick(), func() tea.Msg { return notice{err: meter.Save()} })
	}
	return m.tick()
}
func (m *model) edit(field, value string) tea.Cmd {
	m.status, m.addError = "", ""
	m.editor++
	m.pasting, m.submitAfterPaste = false, false
	m.field = field
	m.input = textinput.New()
	m.input.Prompt = ""
	m.input.CharLimit = 16384
	m.input.Width = max(5, m.fieldWidth()-5)
	m.input.SetValue(value)
	m.input.CursorEnd()
	return m.input.Focus()
}

func (m *model) pasteIntoEditor() tea.Cmd {
	if m.pasting {
		return nil
	}
	m.pasting = true
	editor := m.editor
	return func() tea.Msg {
		text, err := clipboard.ReadAll()
		return clipboardMsg{editor, text, err}
	}
}

func (m *model) prepare(raw string, clip bool) tea.Cmd {
	return m.resolve(raw, clip, "")
}
func (m *model) resolve(raw string, clip bool, password string) tea.Cmd {
	cfg := m.a.cfg
	ctx := m.ctx
	m.status = "Reading sources..."
	return func() tea.Msg {
		if clip {
			s, err := clipboard.ReadAll()
			if err != nil {
				return notice{err: err}
			}
			raw = s
		}
		files, err := prepare(ctx, []string{raw}, cfg, "", transfer.Request{Segments: cfg.Segments}, password)
		return filesMsg{files, err, raw}
	}
}
func (m *model) enqueue(files []transfer.Request) tea.Cmd {
	q, opts := m.a.q, m.a.options()
	return func() tea.Msg {
		ids, err := q.Add(files)
		if err == nil {
			q.Start(opts)
		}
		return notice{fmt.Sprintf("Added %d file(s)", len(ids)), err}
	}
}
func (m *model) job() transfer.Job {
	if m.selected >= len(m.jobs) {
		return transfer.Job{}
	}
	return m.jobs[m.selected]
}
func (m *model) act(action, value string) tea.Cmd {
	q, opts, j := m.a.q, m.a.options(), m.job()
	return func() tea.Msg {
		if action == "open" || action == "show" {
			return notice{err: openJob(j, action == "show")}
		}
		err := q.Action(j.ID, action, value)
		if err == nil {
			q.Start(opts)
		}
		return notice{fmt.Sprintf("#%d  %s", j.ID, action), err}
	}
}
func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	previousStatus := m.status
	switch x := msg.(type) {
	case fontsMsg:
		m.prefs.fonts = x
	case updateMsg:
		m.update = string(x)
	case savedMsg:
		m.saving = false
		if x.err != nil {
			m.status = clean(x.err.Error())
		}
		if m.dirty {
			m.dirty = false
			cmd = m.persist()
		}
	case speedMsg:
		if x.history != nil {
			m.speed.history = x.history
		}
		if x.finished {
			m.speed.stop = nil
			m.status = "Test complete"
		}
		if x.servers != nil && m.page == "speed" && m.speed.stop == nil {
			m.page, m.status = "servers", ""
			m.speed.servers, m.speed.index = x.servers, 0
			for i, host := range x.servers {
				if host.ID == m.a.cfg.SpeedID {
					m.speed.index = i
					break
				}
			}
		}
		if x.err != nil {
			m.status = clean(x.err.Error())
		}
	case tea.WindowSizeMsg:
		m.w, m.h = x.Width, x.Height
		m.input.Width = max(5, m.fieldWidth()-5)
		if m.field != "" {
			m.input.SetCursor(m.input.Position())
		}
		m.hits = nil
	case frame:
		cmd = m.animate(time.Time(x))
	case notice:
		if x.err != nil {
			m.status = clean(x.err.Error())
		} else if x.text != "" {
			m.status = clean(x.text)
		}
	case clipboardMsg:
		if m.field != "add" || x.editor != m.editor {
			break
		}
		m.pasting = false
		submit := m.submitAfterPaste
		m.submitAfterPaste = false
		if x.err != nil || trimSource(x.text) == "" {
			m.addError = "No clipboard text available; paste the link in the terminal"
			break
		}
		m.addError = ""
		m.input, cmd = m.input.Update(tea.KeyMsg{Type: tea.KeyRunes, Paste: true, Runes: []rune(x.text)})
		if submit {
			return m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		}
	case filesMsg:
		if (m.field != "" || m.page != "") && (len(x.files) > 1 || errors.Is(x.err, resolve.ErrPassword)) {
			// A folder lookup may finish while another dialog owns the keyboard.
			m.waiting = append(m.waiting, x)
		} else if errors.Is(x.err, resolve.ErrPassword) {
			m.pending = x.source
			cmd = m.edit("folder password", "")
			m.input.EchoMode = textinput.EchoPassword
			m.input.EchoCharacter = '*'
		} else if errors.Is(x.err, resolve.ErrInvalidURL) && m.field == "" && m.page == "" &&
			x.source == m.input.Value() && !strings.Contains(x.source, "@") {
			// Only restore text the user already had in this editor, never a
			// background clipboard read, list file contents or embedded credentials.
			cmd = m.edit("add", x.source)
			m.addError = clean(x.err.Error())
		} else if x.err != nil {
			m.status = clean(x.err.Error())
		} else if len(x.files) > 1 {
			m.page, m.status = "files", ""
			m.pick = selection{files: x.files, chosen: make([]bool, len(x.files))}
			for i := range m.pick.chosen {
				m.pick.chosen[i] = true
			}
		} else {
			cmd = m.enqueue(x.files)
		}
	case tea.MouseMsg:
		m.mouseX, m.mouseY = x.X, x.Y
		switch x.Button {
		case tea.MouseButtonWheelUp:
			if m.field == "" {
				cmd = m.key("up")
			}
		case tea.MouseButtonWheelDown:
			if m.field == "" {
				cmd = m.key("down")
			}
		case tea.MouseButtonLeft:
			if x.Action != tea.MouseActionPress {
				break
			}
			for _, b := range m.hits {
				if !b.contains(x.X, x.Y) {
					continue
				}
				if m.field != "" {
					key := tea.KeyEnter
					if b.key == "esc" {
						key = tea.KeyEsc
					}
					return m.Update(tea.KeyMsg{Type: key})
				}
				switch b.key {
				case "window":
					m.window = b.index
				case "job":
					m.selected = b.index
				case "option":
					cmd = m.clickOption(b.index)
				default:
					cmd = m.key(b.key)
				}
				break
			}
		}
	case tea.KeyMsg:
		if x.String() == "ctrl+c" {
			return m, tea.Quit
		}
		if m.field != "" {
			if m.field == "add" && x.Type == tea.KeyCtrlV {
				return m, m.pasteIntoEditor()
			}
			switch x.String() {
			case "esc":
				m.input.Reset()
				m.pending = ""
				m.addError = ""
				m.field = ""
			case "enter":
				f, value := m.field, m.input.Value()
				if f == "add" && (m.pasting || trimSource(value) == "") {
					m.submitAfterPaste = m.pasting
					break
				}
				m.field = ""
				if m.page == "settings" {
					cmd = m.applySetting(f, value)
				} else if f == "proxy" && validateProxy(m.a.cfg.Proxy, value) != nil {
					m.status = "Invalid proxy; use a name, none, or system"
				} else if f == "add" {
					cmd = m.prepare(value, false)
				} else if f == "folder password" {
					m.input.Reset()
					cmd = m.resolve(m.pending, false, value)
					m.pending = ""
				} else {
					cmd = m.act(f, value)
				}
			default:
				m.addError = ""
				m.submitAfterPaste = false
				m.input, cmd = m.input.Update(msg)
			}
		} else if x.Paste && m.page == "" {
			cmd = m.prepare(string(x.Runes), false)
		} else if m.page == "" && x.Type == tea.KeyRunes && !x.Alt &&
			(len(x.Runes) > 1 || strings.ContainsAny(string(x.Runes), "hH[/<")) {
			// Windows can deliver a pasted URL one character at a time.
			// Capture the initial h before the t triggers the speed test.
			cmd = m.edit("add", string(x.Runes))
		} else {
			cmd = m.key(x.String())
		}
	default:
		if m.field != "" {
			m.input, cmd = m.input.Update(msg)
		}
	}
	if m.field == "" && m.page == "" && len(m.waiting) > 0 {
		next := m.waiting[0]
		m.waiting[0] = filesMsg{}
		m.waiting = m.waiting[1:]
		_, prompt := m.Update(next)
		cmd = tea.Batch(cmd, prompt)
	}
	if previousStatus != m.status {
		m.noticeUntil = m.last.Add(6 * time.Second)
	}
	return m, cmd
}

// goTab opens one of the pages in the top bar.
func (m *model) goTab(i int) tea.Cmd {
	m.scroll = 0
	switch i {
	case 0:
		m.page = ""
	case 1:
		m.page, m.status = "traffic", ""
	case 2:
		if !m.a.cfg.Accepted {
			m.page = "license"
			return nil
		}
		return m.openSpeed()
	case 3:
		m.page = "settings"
		return func() tea.Msg { return fontsMsg(setup.Fonts()) }
	}
	return nil
}

func (m *model) key(k string) tea.Cmd {
	if m.page != "cancel" && m.page != "files" {
		switch k {
		case "1", "2", "3", "4":
			return m.goTab(int(k[0] - '1'))
		case "tab", "shift+tab":
			i := max(0, tabOf(m.page)) + 1
			if k == "shift+tab" {
				i += len(tabs) - 2
			}
			return m.goTab(i % len(tabs))
		}
	}
	if m.page == "" || m.page == "traffic" {
		switch k {
		case "g":
			m.window = (m.window + 1) % len(graphWindows)
			return nil
		case "G":
			if m.page == "" {
				m.page, m.status = "traffic", ""
			} else {
				m.page = ""
			}
			return nil
		}
	}
	if m.page == "settings" || m.page == "picker" {
		return m.settingsKey(k)
	}
	if m.page == "speed" || m.page == "servers" || m.page == "license" {
		return m.speedKey(k)
	}
	if m.page == "files" {
		return m.choose(k)
	}
	if m.page == "cancel" {
		switch k {
		case "y":
			m.page = ""
			return m.act("cancel", "")
		case "n", "esc":
			m.page = ""
		}
		return nil
	}
	if m.page != "" {
		if k == "esc" || k == "?" || k == "q" {
			m.page = ""
			m.scroll = 0
		} else if k == "up" || k == "k" {
			m.scroll = max(0, m.scroll-1)
		} else if k == "down" || k == "j" {
			m.scroll++
		}
		return nil
	}
	switch k {
	case "q":
		return tea.Quit
	case "?":
		m.page = "help"
	case "c":
		m.page = "changes"
	case "s":
		m.page = "settings"
		return func() tea.Msg { return fontsMsg(setup.Fonts()) }
	case "up", "k":
		m.selected = max(0, m.selected-1)
	case "down", "j":
		m.selected = max(0, min(len(m.jobs)-1, m.selected+1))
	case "home":
		m.selected = 0
	case "end":
		m.selected = max(0, len(m.jobs)-1)
	case "a":
		return m.edit("add", "")
	case "enter":
		if len(m.jobs) == 0 {
			return m.edit("add", "")
		}
		return m.act("open", "")
	case "v", "ctrl+v":
		return m.prepare("", true)
	case "t":
		if !m.a.cfg.Accepted {
			m.page = "license"
			return nil
		}
		return m.openSpeed()
	case "esc":
		m.status = ""
	default:
		j := m.job()
		if j.ID == 0 {
			return nil
		}
		switch k {
		case "l":
			return m.edit("limit", fmt.Sprint(j.Limit))
		case "b":
			return m.edit("segments", fmt.Sprint(j.Segments))
		case "p":
			return m.edit("proxy", j.Proxy)
		case " ":
			if j.Status == "running" || j.Status == "queued" {
				return m.act("pause", "")
			}
			return m.act("resume", "")
		case "x":
			m.page = "cancel"
		case "r":
			return m.act("retry", "")
		case "n":
			return m.edit("rename", filepath.Base(j.Path))
		case "f":
			return m.edit("folder", filepath.Dir(j.Path))
		case "o":
			return m.act("open", "")
		case "d":
			return m.act("show", "")
		}
	}
	return nil
}
