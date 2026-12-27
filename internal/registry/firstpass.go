package registry

import (
	"path/filepath"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/home"
	"github.com/hemantic/fedor-the-developer/internal/sdlc"
)

// FirstRunFile holds, for each repository of the machine, whether a person
// chose the minimal setup.
const FirstRunFile = "first-run.json"

// FirstRuns are the recorded choices by the identity of the repository.
type FirstRuns map[string]sdlc.Authorization

// LoadFirstRuns reads the recorded choices. Without them no first pass runs.
func LoadFirstRuns(paths home.Paths) FirstRuns {
	runs := FirstRuns{}
	_ = loadJSON(filepath.Join(paths.Machine(), FirstRunFile), &runs)
	return runs
}

// ConsumeFirstRun records that the first pass of a repository has begun, so no
// other instance of the machine begins one.
func ConsumeFirstRun(paths home.Paths, repository string) error {
	runs := LoadFirstRuns(paths)
	runs[repository] = sdlc.AuthConsumed
	return durable.WriteJSON(filepath.Join(paths.Machine(), FirstRunFile), runs)
}

// PassStatus is what became of one issue in the first pass.
type PassStatus string

const (
	// PassPending waits for its turn.
	PassPending PassStatus = "pending"
	// PassUnchecked waits because its links could not be read.
	PassUnchecked PassStatus = "unchecked"
	// PassAdmitted became a task.
	PassAdmitted PassStatus = "admitted"
	// PassSkipped does not start from the pass.
	PassSkipped PassStatus = "skipped"
)

// Disposition is the state of one issue in the first pass.
type Disposition struct {
	Status PassStatus `json:"status"`
	Reason string     `json:"reason,omitempty"`
}

// Inventory is state/inventory.json: the issues that stood open at a minimal
// setup. There is one for each repository, and nothing joins it later.
type Inventory struct {
	Repository string                 `json:"repository"`
	Cutoff     time.Time              `json:"cutoff"`
	Consumed   bool                   `json:"consumed"`
	Issues     map[string]Disposition `json:"issues"`
}

// Waits reports whether an issue may still start from the pass.
func (i Inventory) Waits(key string) bool {
	status := i.Issues[key].Status
	return status == PassPending || status == PassUnchecked
}

// Set records what became of an issue.
func (i Inventory) Set(key string, status PassStatus, reason string) {
	i.Issues[key] = Disposition{Status: status, Reason: reason}
}

// LoadInventory reads the first pass. Without a file there is none.
func LoadInventory(path string) (Inventory, error) {
	var file Inventory
	err := loadJSON(path, &file)
	return file, err
}

// SaveInventory writes the first pass.
func SaveInventory(path string, file Inventory) error { return durable.WriteJSON(path, file) }
