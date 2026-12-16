package speed

import (
	"bytes"
	"encoding/csv"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history", "speed.json")
	if got, err := Load(path); err != nil || len(got) != 0 {
		t.Fatalf("missing file: %+v %v", got, err)
	}
	want := []Result{
		{time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC), "London, UK", "Ookla", 11.25, 2.5, 800, 40},
		{time.Date(2026, 12, 16, 11, 0, 0, 0, time.UTC), "=1+2", "Cloudflare", 9, 0, 200, 80},
	}
	for _, r := range want {
		if err := Save(path, r); err != nil {
			t.Fatal(err)
		}
	}
	if err := Save(path, Result{Up: math.NaN()}); err == nil {
		t.Fatal("expected JSON encoding failure")
	}
	got, err := Load(path)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("load: %+v %v", got, err)
	}
	var buf bytes.Buffer
	if err := CSV(&buf, got); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(&buf).ReadAll()
	if err != nil || len(rows) != 3 || len(rows[0]) != 7 ||
		!reflect.DeepEqual(rows[1], []string{"2026-12-16T10:00:00Z", "London, UK", "Ookla", "11.25", "2.5", "800", "40"}) ||
		rows[2][1] != "'=1+2" {
		t.Fatalf("CSV: %v %v", rows, err)
	}
	if err := CSV(brokenWriter{}, got); !errors.Is(err, os.ErrPermission) {
		t.Errorf("CSV writer error: %v", err)
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, os.ErrPermission }

func TestPreserveInvalidHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "invalid.json")
	if err := os.WriteFile(path, []byte("["), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Save(path, Result{}); err == nil {
		t.Fatal("accepted malformed history")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "[" {
		t.Fatalf("malformed history changed: %q, %v", data, err)
	}
}

func TestConcurrentHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "speed.json")
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			if err := Save(path, Result{Ping: float64(i)}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	got, err := Load(path)
	if err != nil || len(got) != 8 {
		t.Fatalf("concurrent saves: %+v %v", got, err)
	}
}
