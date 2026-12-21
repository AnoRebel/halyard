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
	`CREATE TABLE drops (id TEXT PRIMARY KEY, sender TEXT NOT NULL, recipient TEXT NOT NULL,
	                     size INTEGER NOT NULL, received INTEGER NOT NULL DEFAULT 0,
	                     token_hash BLOB NOT NULL, expires INTEGER NOT NULL) WITHOUT ROWID;
	 CREATE INDEX drops_recipient ON drops (recipient);`,
	`CREATE TABLE stats (day TEXT NOT NULL, path TEXT NOT NULL, mode TEXT NOT NULL, result TEXT NOT NULL,
	                     sessions INTEGER NOT NULL, bytes INTEGER NOT NULL,
	                     PRIMARY KEY (day, path, mode, result)) WITHOUT ROWID;`,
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

// Drop is a store-and-forward upload: Received of Size bytes so far.
// Recipient is "" for a link drop.
type Drop struct {
	ID, Sender, Recipient string
	Size, Received        int64
	TokenHash             []byte
	Expires               time.Time
}

// Complete reports whether every byte has been uploaded.
func (d Drop) Complete() bool { return d.Received == d.Size }

func (s *Store) CreateDrop(ctx context.Context, d Drop) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO drops (id, sender, recipient, size, token_hash, expires) VALUES (?, ?, ?, ?, ?, ?)`,
		d.ID, d.Sender, d.Recipient, d.Size, d.TokenHash, d.Expires.Unix())
	return err
}

const dropCols = `id, sender, recipient, size, received, token_hash, expires`

func scanDrop(r interface{ Scan(...any) error }) (Drop, error) {
	var d Drop
	var exp int64
	err := r.Scan(&d.ID, &d.Sender, &d.Recipient, &d.Size, &d.Received, &d.TokenHash, &exp)
	d.Expires = time.Unix(exp, 0).UTC()
	return d, err
}

// GetDrop returns the drop, or ok=false.
func (s *Store) GetDrop(ctx context.Context, id string) (d Drop, ok bool, err error) {
	d, err = scanDrop(s.db.QueryRowContext(ctx, `SELECT `+dropCols+` FROM drops WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Drop{}, false, nil
	}
	return d, err == nil, err
}

// SetReceived records upload progress.
func (s *Store) SetReceived(ctx context.Context, id string, n int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE drops SET received = ? WHERE id = ?`, n, id)
	return err
}

// DropsFor lists complete drops sealed to recipient, oldest first.
func (s *Store) DropsFor(ctx context.Context, recipient string) ([]Drop, error) {
	return s.drops(ctx, `WHERE recipient = ? AND received = size ORDER BY expires`, recipient)
}

// ExpiredDrops lists drops that expired at or before t.
func (s *Store) ExpiredDrops(ctx context.Context, t time.Time) ([]Drop, error) {
	return s.drops(ctx, `WHERE expires <= ?`, t.Unix())
}

func (s *Store) drops(ctx context.Context, where string, args ...any) ([]Drop, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+dropCols+` FROM drops `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Drop
	for rows.Next() {
		d, err := scanDrop(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// DeleteDrop removes the drop's record.
func (s *Store) DeleteDrop(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM drops WHERE id = ?`, id)
	return err
}

// DropBytes is the space every drop reserves (their declared sizes).
func (s *Store) DropBytes(ctx context.Context) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(size), 0) FROM drops`).Scan(&n)
	return n, err
}

// StatRow is one aggregate counter: sessions and bytes for a UTC day by
// path, mode and result. Path "all" (mode and result empty) is the day's
// total, anonymous sessions included.
type StatRow struct {
	Day      string `json:"day"`
	Path     string `json:"path"`
	Mode     string `json:"mode,omitempty"`
	Result   string `json:"result,omitempty"`
	Sessions int64  `json:"sessions"`
	Bytes    int64  `json:"bytes"`
}

// AddStat adds one session of n bytes to a counter.
func (s *Store) AddStat(ctx context.Context, day, path, mode, result string, n int64) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO stats (day, path, mode, result, sessions, bytes) VALUES (?, ?, ?, ?, 1, ?)
		ON CONFLICT (day, path, mode, result) DO UPDATE SET sessions = sessions + 1, bytes = bytes + excluded.bytes`, day, path, mode, result, n)
	return err
}

// Stats lists every counter, newest day first.
func (s *Store) Stats(ctx context.Context) ([]StatRow, error) {
	q, err := s.db.QueryContext(ctx, `SELECT day, path, mode, result, sessions, bytes FROM stats ORDER BY day DESC, path, mode, result`)
	if err != nil {
		return nil, err
	}
	defer q.Close()
	out := []StatRow{}
	for q.Next() {
		var r StatRow
		if err := q.Scan(&r.Day, &r.Path, &r.Mode, &r.Result, &r.Sessions, &r.Bytes); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, q.Err()
}

// ClearStats deletes every counter.
func (s *Store) ClearStats(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM stats`)
	return err
}

// StatTotals sums every counter over all days, by path, mode and result.
func (s *Store) StatTotals(ctx context.Context) ([]StatRow, error) {
	q, err := s.db.QueryContext(ctx, `SELECT path, mode, result, SUM(sessions), SUM(bytes) FROM stats GROUP BY path, mode, result`)
	if err != nil {
		return nil, err
	}
	defer q.Close()
	var out []StatRow
	for q.Next() {
		var r StatRow
		if err := q.Scan(&r.Path, &r.Mode, &r.Result, &r.Sessions, &r.Bytes); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, q.Err()
}
