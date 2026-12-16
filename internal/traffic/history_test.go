package traffic

import (
	"math"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	m, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Minute)
	m.record(now, 1, Bytes{600, 180})
	m.record(now, 2, Bytes{60, 0})
	if err := m.Save(); err != nil {
		t.Fatal(err)
	}
	m, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	v := m.View(now.Add(time.Second), 1, 60, 30, false)
	if v.Average != 11 || v.Today.Down != 660 || v.Week.Up != 180 || v.Month.Up != 180 || v.Session != 0 || v.Job[29] != 300 || v.Down[29] != 330 {
		t.Fatal(v)
	}
	if got := Spark([]float64{0, 1, 5, 10}, 10, false); got != " ▁▄█" {
		t.Fatal(got)
	}
	if got := Spark([]float64{0, 1, 5, 10}, 10, true); got != " .=@" {
		t.Fatal(got)
	}
}

func TestSteadySignalAcrossFrames(t *testing.T) {
	m, err := Load(filepath.Join(t.TempDir(), "traffic"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Second)
	for i := 1; i <= 3600; i++ {
		m.record(now.Add(-time.Duration(i)*time.Second), 7, Bytes{1024, 8})
	}
	m.record(now, 7, Bytes{90, 1}) // incomplete
	for _, seconds := range []int{60, 300, 3600} {
		for _, width := range []int{1, 43, 60, 72, 254, 301} {
			for _, ms := range []int{0, 7, 500, 999} {
				v := m.View(now.Add(time.Duration(ms)*time.Millisecond), 7, seconds, width, true)
				if v.Current != (Bytes{1024, 8}) || v.Peak != v.Current ||
					math.Abs(v.Average-1024) > 1e-8 || math.Abs(v.UpAverage-8) > 1e-8 {
					t.Fatal("inconsistent readout", v)
				}
				for i, x := range v.Down {
					if math.Abs(x-1024) > 1e-8 || math.Abs(v.Up[i]-8) > 1e-8 || v.Job[i] != x {
						t.Fatalf("window=%d width=%d t=%d column=%d: %v", seconds, width, ms, i, v)
					}
				}
			}
		}
	}
}

func TestTrafficResolution(t *testing.T) {
	m, err := Load(filepath.Join(t.TempDir(), "traffic"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Second)
	m.record(now.Add(-time.Second), 7, Bytes{100, 8})
	m.record(now.Add(-2*time.Second), 8, Bytes{20, 12})
	v := m.View(now.Add(800*time.Millisecond), 7, 2, 4, false)
	if !slices.Equal(v.Down, []float64{20, 40, 80, 100}) ||
		!slices.Equal(v.Job, []float64{0, 25, 75, 100}) || !slices.Equal(v.Up, []float64{12, 11, 9, 8}) {
		t.Fatal(v)
	}
	v = m.View(now, 7, 2, 1, false)
	if v.Peak != (Bytes{100, 12}) || v.Down[0] != 60 || v.Job[0] != 50 || v.Up[0] != 10 {
		t.Fatal(v)
	}
}
