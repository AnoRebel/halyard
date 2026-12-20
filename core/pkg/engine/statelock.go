package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// LockFile in the state directory is held while an Engine uses it: two
// engines on one state would share session journals and the peer port.
const LockFile = "engine.lock"

// StateInUseError is returned by New when another process holds the state.
type StateInUseError struct {
	Dir string
	PID int // 0 if unknown
}

func (e *StateInUseError) Error() string {
	who := "another Halyard process"
	if e.PID > 0 {
		who += fmt.Sprintf(" (pid %d)", e.PID)
	}
	return fmt.Sprintf("%s is using %s: the desktop app or `halyard daemon` keeps it while running", who, e.Dir)
}

// errLocked is what tryLock returns when the lock is held elsewhere.
var errLocked = errors.New("locked")

// lockState takes the state directory's lock, writing this process's PID
// into the file so a refused process can say who holds it. The lock goes
// with the file handle: released by Close, or by the OS if the process dies.
func lockState(dir string) (*os.File, error) {
	path := filepath.Join(dir, LockFile)
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := tryLock(f); err != nil {
		f.Close()
		if errors.Is(err, errLocked) {
			b, _ := os.ReadFile(path)
			pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
			return nil, &StateInUseError{Dir: dir, PID: pid}
		}
		return nil, err
	}
	f.Truncate(0)
	f.WriteAt([]byte(strconv.Itoa(os.Getpid())+"\n"), 0)
	return f, nil
}
