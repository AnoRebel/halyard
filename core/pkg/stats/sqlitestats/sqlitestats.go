// Package sqlitestats is an optional stats.Store in an SQLite database
// (pure Go, modernc.org/sqlite), for embedders that want to query their
// statistics. Only builds that import it carry SQLite; the CLI does with
// -tags sqlitestats.
package sqlitestats

import (
	"database/sql"
	"net/url"
	"path/filepath"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/stats"
	_ "modernc.org/sqlite"
)

// Store keeps rows in stats.db in the state directory.
type Store struct{ db *sql.DB }

// Open opens (creating) stats.db in stateDir. The file appears only once a
// row is added or the store is read, not when stats are off.
func Open(stateDir string) (*Store, error) {
	q := url.Values{}
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "busy_timeout(5000)")
	db, err := sql.Open("sqlite", "file:"+filepath.Join(stateDir, "stats.db")+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	return &Store{db: db}, nil
}

const schema = `CREATE TABLE IF NOT EXISTS runs (start INTEGER NOT NULL, end INTEGER NOT NULL,
	direction TEXT NOT NULL, recipients INTEGER NOT NULL, bytes INTEGER NOT NULL, chunks INTEGER NOT NULL,
	duration_ms INTEGER NOT NULL, path TEXT NOT NULL, mode TEXT NOT NULL, anonymous INTEGER NOT NULL, result TEXT NOT NULL)`

func (s *Store) Add(r stats.Row) error {
	if _, err := s.db.Exec(schema); err != nil {
		return err
	}
	_, err := s.db.Exec(`INSERT INTO runs VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, r.Start.UnixNano(), r.End.UnixNano(),
		r.Direction, r.Recipients, r.Bytes, r.Chunks, r.DurationMS, r.Path, r.Mode, r.Anonymous, r.Result)
	return err
}

func (s *Store) Rows() ([]stats.Row, error) {
	if _, err := s.db.Exec(schema); err != nil {
		return nil, err
	}
	q, err := s.db.Query(`SELECT start, end, direction, recipients, bytes, chunks, duration_ms, path, mode, anonymous, result FROM runs ORDER BY start`)
	if err != nil {
		return nil, err
	}
	defer q.Close()
	out := []stats.Row{}
	for q.Next() {
		var r stats.Row
		var start, end int64
		if err := q.Scan(&start, &end, &r.Direction, &r.Recipients, &r.Bytes, &r.Chunks, &r.DurationMS, &r.Path, &r.Mode, &r.Anonymous, &r.Result); err != nil {
			return nil, err
		}
		r.Start, r.End = time.Unix(0, start), time.Unix(0, end)
		out = append(out, r)
	}
	return out, q.Err()
}

func (s *Store) Clear() error {
	if _, err := s.db.Exec(schema); err != nil {
		return err
	}
	_, err := s.db.Exec(`DELETE FROM runs`)
	return err
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }
