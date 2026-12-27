package durable

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
)

// Lock is the process lock stored with pid and start time.
type Lock struct {
	PID       int       `json:"pid"`
	StartedAt time.Time `json:"startedAt"`
}

// WriteAtomic writes data to a temporary file and renames it.
func WriteAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return ferr.Wrap(ferr.KindIO, "state directory", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return ferr.Wrap(ferr.KindIO, "write temporary state", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return ferr.Wrap(ferr.KindIO, "rename state", err)
	}
	return nil
}

// WriteJSON writes value as indented JSON through WriteAtomic.
func WriteJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return ferr.Wrap(ferr.KindIO, "encode "+filepath.Base(path), err)
	}
	return WriteAtomic(path, append(data, '\n'))
}

// Held reports whether lock still belongs to a live process with the same
// start time. A reused pid is not a lock.
func Held(lock Lock, pid int, startedAt time.Time, alive bool) bool {
	if !alive || lock.PID == 0 {
		return false
	}
	if lock.PID != pid {
		return false
	}
	return lock.StartedAt.Equal(startedAt)
}

// ReadLock loads a lock file. A damaged file is not held.
func ReadLock(path string) (Lock, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Lock{}, nil
		}
		return Lock{}, ferr.Wrap(ferr.KindIO, "read lock", err)
	}
	var lock Lock
	if err := json.Unmarshal(data, &lock); err != nil {
		return Lock{}, ferr.Wrap(ferr.KindConfig, "lock file", err)
	}
	return lock, nil
}
