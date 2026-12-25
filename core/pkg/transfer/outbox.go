package transfer

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"

	"github.com/AnoRebel/halyard/core/pkg/chunkcodec"
	"github.com/AnoRebel/halyard/core/pkg/manifest"
	"github.com/AnoRebel/halyard/core/pkg/secure"
)

// The outbox keeps a sender's unfinished sessions across restarts:
//
//	<state>/outbox/<sid>/manifest.json  encoded manifest (as signed)
//	<state>/outbox/<sid>/sig            manifest signature
//	<state>/outbox/<sid>/sources.json   file index -> absolute source path
//	<state>/outbox/<sid>/key            content key (e2e only), 0600
//
// Everything is 0600 in a 0700 directory and removed when the session ends.

func outboxDir(state, sid string) string { return filepath.Join(state, "outbox", sid) }

// OutboxFile is the path of an extra file the host keeps with a saved
// session (e.g., where to reach each recipient).
func OutboxFile(state, sid, name string) string { return filepath.Join(outboxDir(state, sid), name) }

// SaveOutbox persists s so it can be served again after a restart.
func SaveOutbox(state string, s *Sender) error {
	sid := s.Manifest.SessionID
	if !ValidSID(sid) {
		return errors.New("transfer: unsafe session id")
	}
	dir := outboxDir(state, sid)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	src := map[string]string{}
	for i, p := range s.Sources {
		src[strconv.Itoa(i)] = p
	}
	sj, _ := json.Marshal(src)
	files := map[string][]byte{"manifest.json": s.Encoded, "sig": s.Sig, "sources.json": sj}
	if s.Key != nil {
		files["key"] = s.Key.Bytes()
	}
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// LoadOutbox restores a saved session.
func LoadOutbox(state, sid string, codec *chunkcodec.Codec) (*Sender, error) {
	if !ValidSID(sid) {
		return nil, errors.New("transfer: unsafe session id")
	}
	dir := outboxDir(state, sid)
	read := func(n string) ([]byte, error) { return os.ReadFile(filepath.Join(dir, n)) }
	enc, err := read("manifest.json")
	if err != nil {
		return nil, err
	}
	m, err := manifest.Decode(enc)
	if err != nil {
		return nil, err
	}
	sig, err := read("sig")
	if err != nil {
		return nil, err
	}
	sj, err := read("sources.json")
	if err != nil {
		return nil, err
	}
	var src map[string]string
	if err := json.Unmarshal(sj, &src); err != nil {
		return nil, err
	}
	s := &Sender{Manifest: m, Encoded: enc, Sig: sig, Sources: Sources{}, Codec: codec}
	for k, p := range src {
		i, err := strconv.Atoi(k)
		if err != nil {
			return nil, err
		}
		s.Sources[i] = p
	}
	if m.Mode == string(secure.ModeE2E) {
		k, err := read("key")
		if err != nil {
			return nil, err
		}
		if s.Key, err = secure.ContentKeyFromBytes(k, []byte(sid)); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// ListOutbox returns the IDs of saved, unfinished sending sessions.
func ListOutbox(state string) ([]string, error) {
	ents, err := os.ReadDir(filepath.Join(state, "outbox"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var out []string
	for _, e := range ents {
		if e.IsDir() && ValidSID(e.Name()) {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out, err
}

// RemoveOutbox deletes a saved session (completed or cancelled).
func RemoveOutbox(state, sid string) error {
	if !ValidSID(sid) {
		return errors.New("transfer: unsafe session id")
	}
	return os.RemoveAll(outboxDir(state, sid))
}

// ValidSID reports whether s is a session ID, and so safe in a path: the
// sending device chooses it.
func ValidSID(s string) bool {
	if len(s) == 0 || len(s) > 128 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}
