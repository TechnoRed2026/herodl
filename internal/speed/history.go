package speed

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

var historyMu sync.Mutex

// Load returns results in insertion order. A missing file is an empty history.
func Load(path string) ([]Result, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var results []Result
	if err := json.Unmarshal(data, &results); err != nil {
		return nil, err
	}
	return results, nil
}

// Save appends a result by atomically replacing the JSON history. Writes
// within one process are serialized; separate processes need external locking.
func Save(path string, r Result) error {
	historyMu.Lock()
	defer historyMu.Unlock()
	results, err := Load(path)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".speed-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(append(results, r))
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

// Don't let untrusted directory names become spreadsheet formulas.
func csvText(s string) string {
	if v := strings.TrimSpace(s); v != "" && strings.ContainsAny(v[:1], "=+-@") {
		return "'" + s
	}
	return s
}

// CSV writes a header and one row per result, with UTC timestamps.
func CSV(w io.Writer, results []Result) error {
	out := csv.NewWriter(w)
	if err := out.Write([]string{"time", "server", "backend", "ping_ms", "jitter_ms", "down_mbps", "up_mbps"}); err != nil {
		return err
	}
	for _, r := range results {
		row := []string{r.Time.UTC().Format(time.RFC3339Nano), csvText(r.Server), csvText(r.Backend)}
		for _, v := range []float64{r.Ping, r.Jitter, r.Down, r.Up} {
			row = append(row, strconv.FormatFloat(v, 'f', -1, 64))
		}
		if err := out.Write(row); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}
