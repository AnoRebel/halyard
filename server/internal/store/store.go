// Package store keeps halyard-server's state in SQLite: settings, bans, and
// per-day usage counters for quotas. No payloads, file names, or messages
// are ever stored.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// migrations[i] moves the schema from version i to i+1 (PRAGMA
// user_version). Append only.
var migrations = []string{
	`CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
	 CREATE TABLE bans (device_id TEXT PRIMARY KEY, reason TEXT NOT NULL, created_at INTEGER NOT NULL);
	 CREATE TABLE usage (day TEXT NOT NULL, subject TEXT NOT NULL, bytes INTEGER NOT NULL,
	                     PRIMARY KEY (day, subject)) WITHOUT ROWID;`,
}

// Store is the server database.
type Store struct{ db *sql.DB }

// Open opens (creating) dir/halyard.db in WAL mode and migrates it.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	q := url.Values{}
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "synchronous(NORMAL)")
	q.Set("_txlock", "immediate") // writers queue instead of failing on upgrade
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "halyard.db")+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

// DB is the database handle (tests and admin tools).
func (s *Store) DB() *sql.DB { return s.db }

func (s *Store) migrate() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var v int
	if err := tx.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		return err
	}
	if v > len(migrations) {
		return fmt.Errorf("store: database schema %d is newer than this server (%d)", v, len(migrations))
	}
	for i := v; i < len(migrations); i++ {
		if _, err := tx.Exec(migrations[i]); err != nil {
			return fmt.Errorf("store: migration %d: %w", i+1, err)
		}
	}
	if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", len(migrations))); err != nil {
		return err
	}
	return tx.Commit()
}

// Setting returns a setting ("" and false when unset).
func (s *Store) Setting(ctx context.Context, key string) (string, bool, error) {
	var v string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = ?", key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return v, err == nil, err
}

// SetSetting stores a setting.
func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value", key, value)
	return err
}

// Ban is a banned device.
type Ban struct {
	DeviceID string    `json:"device_id"`
	Reason   string    `json:"reason"`
	At       time.Time `json:"at"`
}

// AddBan bans a device (replacing an earlier reason).
func (s *Store) AddBan(ctx context.Context, deviceID, reason string) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO bans (device_id, reason, created_at) VALUES (?, ?, ?) ON CONFLICT (device_id) DO UPDATE SET reason = excluded.reason", deviceID, reason, time.Now().Unix())
	return err
}

// RemoveBan lifts a ban; it reports whether there was one.
func (s *Store) RemoveBan(ctx context.Context, deviceID string) (bool, error) {
	r, err := s.db.ExecContext(ctx, "DELETE FROM bans WHERE device_id = ?", deviceID)
	if err != nil {
		return false, err
	}
	n, _ := r.RowsAffected()
	return n > 0, nil
}

// Banned reports whether a device is banned.
func (s *Store) Banned(ctx context.Context, deviceID string) (bool, error) {
	var one int
	err := s.db.QueryRowContext(ctx, "SELECT 1 FROM bans WHERE device_id = ?", deviceID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// Bans lists bans, oldest first.
func (s *Store) Bans(ctx context.Context) ([]Ban, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT device_id, reason, created_at FROM bans ORDER BY created_at, device_id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Ban
	for rows.Next() {
		var b Ban
		var at int64
		if err := rows.Scan(&b.DeviceID, &b.Reason, &at); err != nil {
			return nil, err
		}
		b.At = time.Unix(at, 0).UTC()
		out = append(out, b)
	}
	return out, rows.Err()
}

// Day is the usage key of t: its UTC date.
func Day(t time.Time) string { return t.UTC().Format(time.DateOnly) }

// AddUsage adds n bytes to subject's counter for day and returns the new
// total. Subjects are opaque keys such as "device:ID" or "ip:ADDR".
func (s *Store) AddUsage(ctx context.Context, day, subject string, n int64) (int64, error) {
	var total int64
	err := s.db.QueryRowContext(ctx, `INSERT INTO usage (day, subject, bytes) VALUES (?, ?, ?)
		ON CONFLICT (day, subject) DO UPDATE SET bytes = bytes + excluded.bytes RETURNING bytes`, day, subject, n).Scan(&total)
	return total, err
}

// Usage returns subject's bytes for day.
func (s *Store) Usage(ctx context.Context, day, subject string) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, "SELECT bytes FROM usage WHERE day = ? AND subject = ?", day, subject).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return n, err
}

// PruneUsage deletes counters of days before day (retention).
func (s *Store) PruneUsage(ctx context.Context, before string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM usage WHERE day < ?", before)
	return err
}
