// Package traffic keeps one hour of per-second payload counters and calendar totals.
package traffic

import (
	"math"
	"sync"
	"time"

	"herodl/internal/store"
)

type Bytes struct{ Down, Up int64 }

func (b *Bytes) add(x Bytes) { b.Down += x.Down; b.Up += x.Up }

type point struct {
	Bytes
	Jobs map[int]int64 `json:",omitempty"`
}
type history struct {
	Seconds map[int64]point
	Days    map[string]Bytes
}
type Meter struct {
	mu, write sync.Mutex
	path      string
	data      history
	start     time.Time
	session   Bytes
	last      int64
}

func Load(path string) (*Meter, error) {
	m := &Meter{path: path, start: time.Now()}
	if err := store.Read(path, &m.data); err != nil {
		return nil, err
	}
	if m.data.Seconds == nil {
		m.data.Seconds = map[int64]point{}
	}
	if m.data.Days == nil {
		m.data.Days = map[string]Bytes{}
	}
	m.trim(m.start)
	return m, nil
}

func (m *Meter) trim(now time.Time) {
	if now.Unix()-m.last < 60 {
		return
	}
	m.last = now.Unix()
	for s := range m.data.Seconds {
		if s < m.last-3600 {
			delete(m.data.Seconds, s)
		}
	}
	cut := now.AddDate(0, 0, -32).Format(time.DateOnly)
	for d := range m.data.Days {
		if d < cut {
			delete(m.data.Days, d)
		}
	}
}
func (m *Meter) Add(id int, down, up int64) {
	m.record(time.Now(), id, Bytes{down, up})
}
func (m *Meter) record(now time.Time, id int, b Bytes) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.trim(now)
	p := m.data.Seconds[now.Unix()]
	p.add(b)
	if id > 0 {
		if p.Jobs == nil {
			p.Jobs = map[int]int64{}
		}
		p.Jobs[id] += b.Down
	}
	m.data.Seconds[now.Unix()] = p
	d := now.Format(time.DateOnly)
	total := m.data.Days[d]
	total.add(b)
	m.data.Days[d] = total
	m.session.add(b)
}
func (m *Meter) Save() error {
	m.write.Lock()
	defer m.write.Unlock()
	m.mu.Lock()
	m.trim(time.Now())
	h := history{Seconds: make(map[int64]point, len(m.data.Seconds)), Days: make(map[string]Bytes)}
	for k, v := range m.data.Seconds {
		jobs := make(map[int]int64, len(v.Jobs))
		for id, n := range v.Jobs {
			jobs[id] = n
		}
		v.Jobs = jobs
		h.Seconds[k] = v
	}
	for k, v := range m.data.Days {
		h.Days[k] = v
	}
	m.mu.Unlock()
	return store.Write(m.path, h)
}

type View struct {
	Today, Week, Month, Current, Peak Bytes
	Session, Average, UpAverage       float64
	Down, Up, Job                     []float64
}

func (m *Meter) View(now time.Time, id, window, width int, smooth bool) View {
	m.mu.Lock()
	defer m.mu.Unlock()
	width, window = max(1, width), max(1, window)
	v := View{Down: make([]float64, width), Up: make([]float64, width), Job: make([]float64, width)}
	d := now.Format(time.DateOnly)
	v.Today = m.data.Days[d]
	start := now.AddDate(0, 0, -(int(now.Weekday())+6)%7).Format(time.DateOnly)
	for k, b := range m.data.Days {
		if k > d {
			continue
		}
		if k >= start {
			v.Week.add(b)
		}
		if len(k) >= 7 && k[:7] == d[:7] {
			v.Month.add(b)
		}
	}
	v.Session = float64(m.session.Down) / max(1, now.Sub(m.start).Seconds())
	offset := 0.0
	if smooth {
		offset = float64(now.Nanosecond()) / 1e9
	}
	// A partial second is a byte count, not a rate. Hold the newest complete
	// sample at the live edge instead of drawing a dip every second.
	step := float64(window) / float64(width)
	var newer point
	pixel := 0
	for i := 0; i < window; i++ {
		p := m.data.Seconds[now.Unix()-1-int64(i)]
		if i == 0 {
			v.Current = p.Bytes
			newer = p
		}
		v.Peak.Down = max(v.Peak.Down, p.Down)
		v.Peak.Up = max(v.Peak.Up, p.Up)
		v.Average += float64(p.Down) / float64(window)
		v.UpAverage += float64(p.Up) / float64(window)
		// Average overlapping seconds on narrow plots, interpolate the line
		// between measurements when several pixels fit inside one second.
		if step < 1 {
			center := float64(i) + .5 + offset
			for pixel < width {
				at := (float64(pixel) + .5) * step
				if at > center && i < window-1 {
					break
				}
				j, f := width-1-pixel, max(0, min(1, center-at))
				v.Down[j] = f*float64(newer.Down) + (1-f)*float64(p.Down)
				v.Up[j] = f*float64(newer.Up) + (1-f)*float64(p.Up)
				v.Job[j] = f*float64(newer.Jobs[id]) + (1-f)*float64(p.Jobs[id])
				pixel++
			}
			newer = p
			continue
		}
		start, end := float64(i)+offset, float64(i+1)+offset
		if i == 0 {
			start = 0
		}
		for j := int(start / step); j < width && float64(j)*step < end; j++ {
			weight := min(float64(j+1), end/step) - max(float64(j), start/step)
			v.Down[width-1-j] += float64(p.Down) * weight
			v.Up[width-1-j] += float64(p.Up) * weight
			v.Job[width-1-j] += float64(p.Jobs[id]) * weight
		}
	}
	return v
}
func Peak(values []float64) float64 {
	var peak float64
	for _, x := range values {
		peak = max(x, peak)
	}
	return peak
}
func Spark(values []float64, peak float64, ascii bool) string {
	chars := []rune(" ▁▂▃▄▅▆▇█")
	if ascii {
		chars = []rune(" .:-=+*#@")
	}
	out := make([]rune, len(values))
	for i, v := range values {
		n := 0
		if peak > 0 && v > 0 {
			n = int(math.Ceil(min(1, v/peak) * 8))
		}
		out[i] = chars[n]
	}
	return string(out)
}
