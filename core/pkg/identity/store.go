package identity

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/zalando/go-keyring"
)

// Backend names where the device key is stored.
const (
	BackendKeychain = "keychain"
	BackendFile     = "file"
)

const (
	keyringService = "halyard"
	keyringUser    = "device-key" // prefix; each state dir gets its own account
	keyFile        = "identity.key"
	backendFile    = "identity.backend"
)

// Loaded is the result of LoadOrCreate.
type Loaded struct {
	Identity Identity
	Backend  string // BackendKeychain or BackendFile
	Created  bool   // true on first run
	// Warning is set when the key had to go to the file fallback; show it to
	// the user.
	Warning string
}

// LoadOrCreate returns the device identity stored for stateDir, creating it on
// first run. It prefers the OS keychain and falls back to a 0600 file in
// stateDir. The chosen backend is recorded, so a keychain that is briefly
// unavailable later is reported as an error instead of silently producing a
// new identity.
func LoadOrCreate(stateDir string) (Loaded, error) { return loadOrCreate(stateDir, false) }

// LoadOrCreateFile is LoadOrCreate without the OS keychain: the key always
// lives in the 0600 file (headless setups, tests, portable profiles).
func LoadOrCreateFile(stateDir string) (Loaded, error) { return loadOrCreate(stateDir, true) }

func loadOrCreate(stateDir string, fileOnly bool) (Loaded, error) {
	marker := filepath.Join(stateDir, backendFile)
	b, err := os.ReadFile(marker)
	switch {
	case err == nil:
		// Marker: "<backend> [keychain account]".
		f := strings.Fields(string(b))
		if len(f) == 0 {
			return Loaded{}, errors.New("identity backend marker is empty")
		}
		account := keyringUser
		if len(f) > 1 {
			account = f[1]
		}
		return load(stateDir, f[0], account)
	case !errors.Is(err, os.ErrNotExist):
		return Loaded{}, err
	}

	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		return Loaded{}, err
	}
	l := Loaded{Identity: FromSeed(seed), Created: true, Backend: BackendKeychain}
	// A random account name per state dir, so several profiles (or a demo
	// with two state dirs) never overwrite each other's key.
	account := keyringUser + "-" + FromSeed(seed).ID()[:16]
	markerText := l.Backend + " " + account
	kerr := errors.New("file key store requested")
	if !fileOnly {
		kerr = keyring.Set(keyringService, account, base64.StdEncoding.EncodeToString(seed))
	}
	if kerr != nil {
		path := filepath.Join(stateDir, keyFile)
		if err := writeKeyFile(path, seed); err != nil {
			return Loaded{}, err
		}
		l.Backend, markerText = BackendFile, BackendFile
		if !fileOnly {
			l.Warning = fmt.Sprintf("OS keychain unavailable (%v); device key stored in %s (owner-only permissions)", kerr, path)
		}
	}
	if err := os.WriteFile(marker, []byte(markerText+"\n"), 0o600); err != nil {
		return Loaded{}, err
	}
	return l, nil
}

func load(stateDir, backend, account string) (Loaded, error) {
	var seed []byte
	switch backend {
	case BackendKeychain:
		s, err := keyring.Get(keyringService, account)
		if err != nil {
			return Loaded{}, fmt.Errorf("device key is in the OS keychain but could not be read: %w", err)
		}
		if seed, err = base64.StdEncoding.DecodeString(s); err != nil {
			return Loaded{}, errors.New("device key in the OS keychain is malformed")
		}
	case BackendFile:
		var err error
		if seed, err = readKeyFile(filepath.Join(stateDir, keyFile)); err != nil {
			return Loaded{}, err
		}
	default:
		return Loaded{}, fmt.Errorf("unknown identity backend %q", backend)
	}
	if len(seed) != ed25519.SeedSize {
		return Loaded{}, errors.New("device key has the wrong length")
	}
	return Loaded{Identity: FromSeed(seed), Backend: backend}, nil
}

func writeKeyFile(path string, seed []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(base64.StdEncoding.EncodeToString(seed) + "\n"); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func readKeyFile(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read device key file: %w", err)
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
	if err != nil {
		return nil, errors.New("device key file is malformed")
	}
	return seed, nil
}
