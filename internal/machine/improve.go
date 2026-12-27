package machine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/home"
)

// Improve is ~/.fedor/machine/improve.json: the one self-improvement run of the
// machine, now or the last time.
type Improve struct {
	At time.Time `json:"at"`
	// Instance runs it. PID and Start find its session after a restart.
	Instance string    `json:"instance"`
	PID      int       `json:"pid"`
	Start    time.Time `json:"start"`
	Branch   string    `json:"branch"`
	Result   string    `json:"result"`
}

// Source is the repository of the dispatcher itself.
const Source = "hemantic/fedor-the-developer"

func improvePath(paths home.Paths) string { return filepath.Join(paths.Machine(), "improve.json") }

// ImproveLock is held while an instance decides about self-improvement.
func ImproveLock(paths home.Paths) string { return filepath.Join(paths.Machine(), "improve.lock") }

// ImproveClone is the dispatcher's own copy of its repository. No service runs
// from it.
func ImproveClone(paths home.Paths) string { return filepath.Join(paths.Machine(), "improve") }

// LoadImprove reads the last self-improvement run. A missing file is no run.
func LoadImprove(paths home.Paths) (Improve, error) {
	var out Improve
	data, err := os.ReadFile(improvePath(paths))
	if os.IsNotExist(err) {
		return out, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &out)
	}
	if err != nil {
		return Improve{}, ferr.Wrap(ferr.KindConfig, "machine/improve.json", err)
	}
	return out, nil
}

// SaveImprove writes the self-improvement run.
func SaveImprove(paths home.Paths, improve Improve) error {
	return durable.WriteJSON(improvePath(paths), improve)
}
