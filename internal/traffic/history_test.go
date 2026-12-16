package traffic

import (
	"path/filepath"
	"testing"
	"time"
)

func TestHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	m, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	m.record(now, 1, Bytes{600, 180})
	m.record(now, 2, Bytes{60, 0})
	if err := m.Save(); err != nil {
		t.Fatal(err)
	}
	m, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	v := m.View(now, 1, 60, 30, false)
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
