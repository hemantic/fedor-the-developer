package sdlc

import (
	"encoding/json"
	"strings"

	"github.com/hemantic/fedor-the-developer/internal/config"
)

const (
	// StatusPending means the agent comparison has not finished.
	StatusPending = "pending"
	// StatusValid means the pair matched.
	StatusValid = "valid"
	// StatusInvalid means .fedor/process.json could not be read.
	StatusInvalid = "invalid"
	// StatusMismatch means SDLC.md and .fedor/ disagree.
	StatusMismatch = "mismatch"
)

// Check is the saved result of one SDLC.md and .fedor/ comparison.
type Check struct {
	Digest   string `json:"digest"`
	Status   string `json:"status"`
	Sentence string `json:"sentence,omitempty"`
	Setting  string `json:"setting,omitempty"`
}

// ScriptCheck reports names in process.json that SDLC.md does not mention.
func ScriptCheck(sdlcText string, process config.Process) Check {
	missing := config.NamesInSDLC(sdlcText, process)
	if len(missing) == 0 {
		return Check{Status: StatusPending}
	}
	return Check{
		Status:   StatusMismatch,
		Sentence: "SDLC.md does not mention " + missing[0],
		Setting:  missing[0],
	}
}

// ParseAgent reads a comparison written by the agent. A result for another
// digest is ignored.
func ParseAgent(text, digest string) (Check, bool) {
	var check Check
	if err := json.Unmarshal([]byte(text), &check); err != nil {
		return Check{}, false
	}
	if check.Digest != "" && check.Digest != digest {
		return Check{}, false
	}
	check.Digest = digest
	switch check.Status {
	case StatusValid, StatusMismatch, StatusInvalid:
		return check, true
	default:
		return Check{}, false
	}
}

// Current reports whether the saved comparison is for this digest and finished.
func Current(check Check, digest string) bool {
	if check.Digest != digest {
		return false
	}
	return check.Status == StatusValid || check.Status == StatusMismatch || check.Status == StatusInvalid
}

// Prompt asks a read-only session to compare SDLC.md and process.json.
func Prompt(digest, sdlcText, processJSON string) string {
	var b strings.Builder
	b.WriteString("Compare SDLC.md and .fedor/process.json. Read only. Do not edit files except .dispatch/sdlc-compare.json.\n")
	b.WriteString("digest ")
	b.WriteString(digest)
	b.WriteString("\nWrite {\"status\":\"valid\",\"digest\":\"")
	b.WriteString(digest)
	b.WriteString("\"} when they agree. On a mismatch write status mismatch, the sentence, and the setting.\n\nSDLC.md:\n")
	b.WriteString(sdlcText)
	b.WriteString("\n\nprocess.json:\n")
	b.WriteString(processJSON)
	return b.String()
}
