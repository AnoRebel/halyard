// Package stats keeps local, opt-in statistics about finished transfers.
// Nothing is recorded unless the settings say so, and rows never leave the
// device: no file names, peers or content, only what a transfer was like.
package stats

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// Row is one finished transfer run.
type Row struct {
	Start      time.Time `json:"start"`
	End        time.Time `json:"end"`
	Direction  string    `json:"direction"` // send | receive
	Recipients int       `json:"recipients"`
	Bytes      int64     `json:"bytes"`
	Chunks     int       `json:"chunks"`
	DurationMS int64     `json:"duration_ms"`
	Path       string    `json:"path,omitempty"` // transport, e.g. lan, relay
	Mode       string    `json:"mode,omitempty"` // e2e | transport | none
	Anonymous  bool      `json:"anonymous,omitempty"`
	Result     string    `json:"result"` // completed | failed | declined
}

// Settings are the opt-ins, kept in stats.json in the state directory.
type Settings struct {
	Enabled bool `json:"enabled"`
	// IncludeAnonymous records anonymous transfers too; without it they
	// leave no history at all.
	IncludeAnonymous bool `json:"include_anonymous"`
}

// Store keeps rows. JSONL (the default) is a JSON-lines file; an embedder
// can pass another (stats/sqlitestats).
type Store interface {
	Add(Row) error
	Rows() ([]Row, error)
	Clear() error
}

const (
	settingsFile = "stats.json"
	rowsFile     = "stats.jsonl"
)

// LoadSettings reads the opt-ins for stateDir (all off when unset).
func LoadSettings(stateDir string) (Settings, error) {
	var s Settings
	b, err := os.ReadFile(filepath.Join(stateDir, settingsFile))
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	return s, json.Unmarshal(b, &s)
}

// SaveSettings writes the opt-ins for stateDir.
func SaveSettings(stateDir string, s Settings) error {
	b, _ := json.Marshal(s)
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(stateDir, settingsFile), b, 0o600)
}

// Recorder adds a row to a device's store when its settings allow it. A
// device's anonymous engines record through it too.
type Recorder struct {
	StateDir string
	Store    Store
}

// Record adds r if stats are on (and, for an anonymous run, included).
// With stats off it touches nothing.
func (rc Recorder) Record(r Row) error {
	s, err := LoadSettings(rc.StateDir)
	if err != nil || !s.Enabled || (r.Anonymous && !s.IncludeAnonymous) {
		return err
	}
	return rc.Store.Add(r)
}

// Totals sums rows.
type Totals struct {
	Sessions  int   `json:"sessions"`
	Completed int   `json:"completed"`
	Failed    int   `json:"failed"`
	Sent      int64 `json:"bytes_sent"`
	Received  int64 `json:"bytes_received"`
}

// Sum totals rows.
func Sum(rows []Row) Totals {
	var t Totals
	for _, r := range rows {
		t.Sessions++
		switch r.Result {
		case "completed":
			t.Completed++
		case "failed":
			t.Failed++
		}
		if r.Direction == "send" {
			t.Sent += r.Bytes
		} else {
			t.Received += r.Bytes
		}
	}
	return t
}

// JSONL is a Store in a JSON-lines file (stats.jsonl in the state
// directory). Appends from several processes on one device are safe: each
// row is one short write to a file opened for appending.
type JSONL struct {
	path string
	mu   sync.Mutex
}

// OpenJSONL returns the default store for stateDir; it creates nothing
// until the first row.
func OpenJSONL(stateDir string) *JSONL { return &JSONL{path: filepath.Join(stateDir, rowsFile)} }

func (j *JSONL) Add(r Row) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	f, err := os.OpenFile(j.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func (j *JSONL) Rows() ([]Row, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	f, err := os.Open(j.path)
	if errors.Is(err, os.ErrNotExist) {
		return []Row{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := []Row{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var r Row
		if json.Unmarshal(sc.Bytes(), &r) == nil { // a torn last line is skipped
			out = append(out, r)
		}
	}
	return out, sc.Err()
}

func (j *JSONL) Clear() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if err := os.Remove(j.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// WriteCSV writes rows as CSV with a header line (times in UTC, RFC 3339).
func WriteCSV(w io.Writer, rows []Row) error {
	cw := csv.NewWriter(w)
	cw.Write([]string{"start", "end", "direction", "recipients", "bytes", "chunks", "duration_ms", "path", "mode", "anonymous", "result"})
	for _, r := range rows {
		cw.Write([]string{r.Start.UTC().Format(time.RFC3339), r.End.UTC().Format(time.RFC3339), r.Direction,
			strconv.Itoa(r.Recipients), strconv.FormatInt(r.Bytes, 10), strconv.Itoa(r.Chunks),
			strconv.FormatInt(r.DurationMS, 10), r.Path, r.Mode, strconv.FormatBool(r.Anonymous), r.Result})
	}
	cw.Flush()
	return cw.Error()
}
