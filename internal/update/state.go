package update

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/home"
	"github.com/hemantic/fedor-the-developer/internal/instance"
)

// Step is how far a switch has come.
type Step string

const (
	// StepBarrier means that no service may start anything or write anywhere.
	StepBarrier Step = "barrier"
	// StepVerifying means that the new version is active and only reads.
	StepVerifying Step = "verifying"
	// StepRollingBack means that the earlier version comes back.
	StepRollingBack Step = "rollingBack"
)

// Unit names one service of an instance.
type Unit struct {
	Instance   string `json:"instance"`
	Collectors bool   `json:"collectors,omitempty"`
}

// Txn is the one switch that runs on this machine.
type Txn struct {
	ID  string `json:"id"`
	Old string `json:"old"`
	New string `json:"new"`
	// Previous is what the machine used before Old.
	Previous string    `json:"previous,omitempty"`
	Step     Step      `json:"step"`
	Since    time.Time `json:"since"`
	// Expected are the services that ran before the switch.
	Expected []Unit `json:"expected"`
	// Kept means that the files are saved, so they can be brought back.
	Kept bool `json:"kept,omitempty"`
	// Back means that a person left the version Old.
	Back bool `json:"back,omitempty"`
}

// Failure is why a version was not kept.
type Failure struct {
	Version string    `json:"version"`
	Reason  string    `json:"reason"`
	At      time.Time `json:"at"`
}

// Question is what a new version asks a person before it can take over.
type Question struct {
	Version    string `json:"version"`
	Instance   string `json:"instance"`
	Text       string `json:"text"`
	Repository string `json:"repository"`
	Issue      int    `json:"issue,omitempty"`
}

// Waiting is a release that this machine does not use yet.
type Waiting struct {
	Version string    `json:"version"`
	From    time.Time `json:"from"`
}

// State is ~/.fedor/machine/update.json. Only the holder of the update lock
// writes it.
type State struct {
	Checked  time.Time `json:"checked,omitzero"`
	Problem  string    `json:"problem,omitempty"`
	Waiting  *Waiting  `json:"waiting,omitempty"`
	Skipped  []string  `json:"skipped,omitempty"`
	Failure  *Failure  `json:"failure,omitempty"`
	Question *Question `json:"question,omitempty"`
	Txn      *Txn      `json:"switch,omitempty"`
}

func statePath(paths home.Paths) string { return filepath.Join(paths.Machine(), "update.json") }

func lockPath(paths home.Paths) string { return filepath.Join(paths.Machine(), "update.lock") }

// Log is where a switch without a terminal writes.
func Log(paths home.Paths) string { return filepath.Join(paths.Machine(), "update.log") }

// Load reads the update state of the machine.
func Load(paths home.Paths) (State, error) {
	var out State
	return out, readJSON(statePath(paths), &out)
}

func readJSON(path string, dest any) error {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return ferr.Wrap(ferr.KindIO, filepath.Base(path), err)
	}
	if err := json.Unmarshal(data, dest); err != nil {
		return ferr.Wrap(ferr.KindConfig, filepath.Base(path), err)
	}
	return nil
}

func save(paths home.Paths, state State) error { return durable.WriteJSON(statePath(paths), state) }

// Stage is what a service last did about a switch.
type Stage string

const (
	// StageHeld means that the service writes nothing more.
	StageHeld Stage = "held"
	// StageStarting means that it looks at its state.
	StageStarting Stage = "starting"
	// StageVerified means that it can work with this state.
	StageVerified Stage = "verified"
)

// Answer is what one service says about one switch.
type Answer struct {
	Txn     string `json:"switch"`
	Version string `json:"version"`
	Stage   Stage  `json:"stage"`
	Problem string `json:"problem,omitempty"`
	// Starts counts how often the new version began to look.
	Starts int `json:"starts,omitempty"`
}

func answerPath(paths home.Paths, unit Unit) string {
	name := "update.json"
	if unit.Collectors {
		name = "ingress-update.json"
	}
	return filepath.Join(instance.Dir{Home: paths, Name: unit.Instance}.State(), name)
}

// LoadAnswer reads the last answer of a service. One about another switch
// counts as none.
func LoadAnswer(paths home.Paths, unit Unit, txn string) Answer {
	var out Answer
	if readJSON(answerPath(paths, unit), &out) != nil || out.Txn != txn {
		return Answer{Txn: txn}
	}
	return out
}

// SaveAnswer writes the answer of a service.
func SaveAnswer(paths home.Paths, unit Unit, answer Answer) error {
	return durable.WriteJSON(answerPath(paths, unit), answer)
}
