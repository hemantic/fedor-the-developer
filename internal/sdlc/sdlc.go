package sdlc

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/hemantic/fedor-the-developer/internal/config"
)

// LabelRead is the result of asking GitHub for configured labels.
type LabelRead string

const (
	// LabelsKnown means GitHub returned the current label set.
	LabelsKnown LabelRead = "known"
	// LabelsUnknown means the request failed. A failed request is not a missing label.
	LabelsUnknown LabelRead = "unknown"
)

// Halt is the missing-label stop state. Claiming and phase changes stop.
// Finishing and saving a closed issue continue.
type Halt struct {
	Halted  bool
	Missing []string
	Read    LabelRead
}

// EvaluateHalt decides whether configured labels are missing.
func EvaluateHalt(configured []string, present []string, read LabelRead) Halt {
	if read == LabelsUnknown {
		return Halt{Read: LabelsUnknown}
	}
	have := map[string]struct{}{}
	for _, name := range present {
		have[name] = struct{}{}
	}
	var missing []string
	for _, name := range configured {
		if name == "" {
			continue
		}
		if _, ok := have[name]; !ok {
			missing = append(missing, name)
		}
	}
	return Halt{Halted: len(missing) > 0, Missing: missing, Read: LabelsKnown}
}

// ConfiguredLabels returns the nine role names from process settings.
func ConfiguredLabels(labels config.Labels) []string {
	return []string{
		labels.Go,
		labels.PlanRequired,
		labels.Approved,
		labels.Land,
		labels.Claimed,
		labels.Plan,
		labels.Review,
		labels.NeedsInput,
		labels.Blocked,
	}
}

// Authorization is the minimal-setup first-run choice.
type Authorization string

const (
	// AuthAbsent means no explicit minimal choice was recorded.
	AuthAbsent Authorization = "absent"
	// AuthRecorded means a writer explicitly chose minimal setup.
	AuthRecorded Authorization = "recorded"
	// AuthConsumed means the one backlog pass already ran.
	AuthConsumed Authorization = "consumed"
)

// RecordMinimal records authorization only for an explicit choice.
func RecordMinimal(current Authorization, explicit bool) Authorization {
	if !explicit {
		return current
	}
	if current == AuthAbsent {
		return AuthRecorded
	}
	return current
}

// Version is one matched SDLC.md and .fedor pair.
type Version struct {
	ID     string
	SDLC   string
	Digest string
	// Revision is a commit of the base branch with this pair.
	Revision string
}

// DigestPair hashes SDLC.md and the compiled process text.
func DigestPair(sdlc, processJSON string) string {
	sum := sha256.Sum256([]byte(sdlc + "\n" + processJSON))
	return hex.EncodeToString(sum[:])
}

// Snapshot is the policy version saved when a phase starts.
type Snapshot struct {
	Task    string
	Phase   string
	Version string
}

// SelectForPhase keeps the saved version on retry and takes active on entry.
func SelectForPhase(saved Snapshot, active Version, entering bool) Snapshot {
	if !entering && saved.Version != "" {
		return saved
	}
	saved.Version = active.ID
	return saved
}

// Instructions is the ordered text a session receives.
type Instructions struct {
	SDLC       string
	Repository string
	Instance   string
	Notes      string
}

// Bundle joins session instructions. An earlier item wins over a later one.
func Bundle(in Instructions) string {
	parts := []string{in.SDLC, in.Repository, in.Instance, in.Notes}
	var kept []string
	for _, part := range parts {
		if strings.TrimSpace(part) == "" {
			continue
		}
		kept = append(kept, strings.TrimSpace(part))
	}
	return strings.Join(kept, "\n\n")
}

// CIEnabled reports whether the repository CI block is on.
func CIEnabled(ci config.CI) bool {
	return ci.Enabled
}
