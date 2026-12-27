package registry

import (
	"encoding/json"
	"os"
	"strconv"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/claims"
	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/internal/safety"
	"github.com/hemantic/fedor-the-developer/internal/sdlc"
	"github.com/hemantic/fedor-the-developer/internal/slot"
)

// Next is what a task does when its retry is due.
type Next string

const (
	// NextAgent starts an agent session.
	NextAgent Next = ""
	// NextProvision prepares the worktree again.
	NextProvision Next = "provision"
	// NextPublish publishes again without an agent.
	NextPublish Next = "publish"
	// NextCI starts the missing or failed CI run again.
	NextCI Next = "ci"
)

// Job is work of a slot that runs outside the tick.
type Job string

const (
	// JobNone means no work runs outside the tick.
	JobNone Job = ""
	// JobProvision prepares the worktree.
	JobProvision Job = "provision"
	// JobPublish runs the project's checks and publishes.
	JobPublish Job = "publish"
)

// Slot is the durable state of one claimed issue.
type Slot struct {
	Issue         int               `json:"issue"`
	Attempt       int               `json:"attempt"`
	Generation    int               `json:"generation"`
	Phase         string            `json:"phase"`
	Owner         slot.Owner        `json:"owner"`
	Wait          retry.Wait        `json:"wait"`
	Problem       retry.Kind        `json:"problem"`
	Next          Next              `json:"next"`
	Job           Job               `json:"job"`
	Policy        string            `json:"policy"`
	Stored        safety.StoredText `json:"stored"`
	Slug          string            `json:"slug"`
	Branch        string            `json:"branch"`
	SavedBranch   string            `json:"savedBranch"`
	Worktree      string            `json:"worktree"`
	Provisioned   bool              `json:"provisioned"`
	SessionPID    int               `json:"sessionPid"`
	SessionStart  time.Time         `json:"sessionStart"`
	SessionSince  time.Time         `json:"sessionSince"`
	PR            int               `json:"pr"`
	Closed        bool              `json:"closed"`
	SeenComments  []int             `json:"seenComments"`
	NoticedLabels []string          `json:"noticedLabels"`
	WantLabel     string            `json:"wantLabel"`
	PhaseLabels   []string          `json:"phaseLabels"`
	EditNoticed   bool              `json:"editNoticed"`
	Inbox         string            `json:"inbox"`
	Reason        string            `json:"reason"`
	// Unsent is what the person who is asked has not been told yet, because
	// GitHub did not take the comment.
	Unsent     string    `json:"unsent,omitempty"`
	Plan       string    `json:"plan"`
	Approved   bool      `json:"approved"`
	HeadSHA    string    `json:"headSha"`
	BaseSHA    string    `json:"baseSha"`
	CISince    time.Time `json:"ciSince"`
	CIRunID    int       `json:"ciRunId"`
	ChatNotice string    `json:"chatNotice"`
	// Draft means the dispatcher opened the pull request as a draft and makes
	// it ready itself.
	Draft bool `json:"draft,omitempty"`
	// Land is a request to merge. It stays until the task lands or a person
	// withdraws it. LandLabel means the label shows the request on GitHub.
	Land      bool `json:"land,omitempty"`
	LandLabel bool `json:"landLabel,omitempty"`
	// LandStop holds the merge until a person asks again.
	LandStop    bool      `json:"landStop,omitempty"`
	LandNotices []string  `json:"landNotices,omitempty"`
	LandSince   time.Time `json:"landSince,omitzero"`
	// MergeSent is when a merge or a push was sent whose result GitHub has not
	// shown yet. Candidate is the pushed commit.
	MergeSent  time.Time `json:"mergeSent,omitzero"`
	Candidate  string    `json:"candidate,omitempty"`
	QueueFails int       `json:"queueFails,omitempty"`
	// Reviewed and ReviewBlocked are the heads with a clear and with a blocking
	// review of the dispatcher.
	Reviewed      string `json:"reviewed,omitempty"`
	ReviewBlocked string `json:"reviewBlocked,omitempty"`
	ReviewRounds  int    `json:"reviewRounds,omitempty"`
	// Announced means that the ticket shows which instance works on it.
	Announced bool `json:"announced,omitempty"`
	// Unread and Reading are the comments that no finished run has read yet.
	Unread  []int `json:"unread,omitempty"`
	Reading []int `json:"reading,omitempty"`
	// Sessions are the harness sessions of the task, the oldest first.
	Sessions []Session `json:"sessions,omitempty"`
	// Side is the fix that the next session is for. Empty means that the
	// primary session goes on.
	Side string `json:"side,omitempty"`
	// Given is the part of the inbox that the running session got.
	Given string `json:"given,omitempty"`
	// Taken means that the task is a pull request of somebody else, whose number
	// is Issue and PR. Its branch is never deleted or pushed over. Update means
	// that it is a dependency update, which only lands and gets no agent.
	Taken  bool `json:"taken,omitempty"`
	Update bool `json:"update,omitempty"`
	// Stale means that the base branch was merged into the worktree after it was
	// prepared, so its dependencies may have changed.
	Stale bool `json:"stale,omitempty"`
	// BaseIssue is the issue about the broken base branch that people were told
	// about here.
	BaseIssue int `json:"baseIssue,omitempty"`
	// Holder owns a task that only lands through this instance, and Return is
	// what it gets back. Such a slot is never saved.
	Holder string         `json:"-"`
	Return *claims.Return `json:"-"`
}

// The roles of a session in a slot.
const (
	RolePrimary = "primary"
	RoleSide    = "side"
	RoleReview  = "review"
)

// Session is one harness session of a task.
type Session struct {
	Name  string `json:"name"`
	Role  string `json:"role"`
	For   string `json:"for,omitempty"`
	Kind  string `json:"kind"`
	Model string `json:"model,omitempty"`
	// ID is how the harness finds the session again.
	ID      string    `json:"id,omitempty"`
	Started time.Time `json:"started"`
	// Policy is the process version whose instructions the session has.
	Policy string `json:"policy"`
	// Version is the installed dispatcher whose commands the session runs.
	Version string `json:"version,omitempty"`
	Phase   string `json:"phase"`
	// Cut means the last run ended without a result.
	Cut bool   `json:"cut,omitempty"`
	Log string `json:"log"`
}

// File is the slot registry of one instance.
type File struct {
	Slots     map[string]Slot `json:"slots"`
	Attempts  map[string]int  `json:"attempts"`
	StartSeen map[string]int  `json:"startSeen"`
}

// PolicyFile is the active and retained process versions.
type PolicyFile struct {
	Active     sdlc.Version              `json:"active"`
	Process    config.Process            `json:"process"`
	Text       string                    `json:"text"`
	Snapshots  map[string]sdlc.Version   `json:"snapshots"`
	Processes  map[string]config.Process `json:"processes"`
	Mismatch   string                    `json:"mismatch"`
	Reported   bool                      `json:"reported"`
	Digest     string                    `json:"digest"`
	Validation string                    `json:"validation"`
}

// HaltFile is the missing-label stop state.
type HaltFile struct {
	Halted  bool     `json:"halted"`
	Missing []string `json:"missing"`
	Notice  bool     `json:"notice"`
}

// Claiming is whether the service takes new work.
type Claiming struct {
	Paused bool `json:"paused"`
	// Setup means the pause ends by itself when the setup pull request merges.
	Setup bool `json:"setup,omitempty"`
}

// SetupBranch carries the files that connect a repository. Each instance has
// its own, so setup never overwrites somebody else's branch.
func SetupBranch(instanceName string) string { return "fedor-setup-" + instanceName }

// Setup is how far the connection of the repository got. An interrupted
// connection continues from it.
type Setup struct {
	Config string            `json:"config"`
	Base   string            `json:"base"`
	Files  map[string]string `json:"files"`
	Labels []string          `json:"labels"`
	// Roles are the roles of the repository that this instance takes over.
	Roles  []string `json:"roles"`
	PR     int      `json:"pr"`
	Merged bool     `json:"merged"`
	Done   bool     `json:"done"`
}

// Service is what the operator chose about the service.
type Service struct {
	Disabled bool `json:"disabled"`
}

// LoadSetup reads setup.json.
func LoadSetup(path string) (Setup, error) {
	var file Setup
	return file, loadJSON(path, &file)
}

// SaveSetup writes setup.json.
func SaveSetup(path string, file Setup) error { return durable.WriteJSON(path, file) }

// LoadService reads the service choices. Missing means enabled.
func LoadService(path string) (Service, error) {
	var file Service
	return file, loadJSON(path, &file)
}

// SaveService writes the service choices.
func SaveService(path string, file Service) error { return durable.WriteJSON(path, file) }

// HealFile is the state of self-heal. Seen names the problems it already
// looked at, and PID and Start find a running session after a restart.
type HealFile struct {
	Seen   []string  `json:"seen"`
	At     time.Time `json:"at"`
	PID    int       `json:"pid,omitempty"`
	Start  time.Time `json:"start"`
	Issue  int       `json:"issue,omitempty"`
	Text   string    `json:"text,omitempty"`
	Result string    `json:"result,omitempty"`
}

// LoadHeal reads self-heal.json.
func LoadHeal(path string) (HealFile, error) {
	var file HealFile
	return file, loadJSON(path, &file)
}

// SaveHeal writes self-heal.json.
func SaveHeal(path string, file HealFile) error { return durable.WriteJSON(path, file) }

// Heartbeat is the last tick time.
type Heartbeat struct {
	At    time.Time `json:"at"`
	Error string    `json:"error,omitempty"`
}

// LoadSlots reads slots.json. A missing file is empty.
func LoadSlots(path string) (File, error) {
	var file File
	if err := loadJSON(path, &file); err != nil {
		return File{}, err
	}
	if file.Slots == nil {
		file.Slots = map[string]Slot{}
	}
	if file.Attempts == nil {
		file.Attempts = map[string]int{}
	}
	if file.StartSeen == nil {
		file.StartSeen = map[string]int{}
	}
	return file, nil
}

// SaveSlots writes slots.json atomically.
func SaveSlots(path string, file File) error {
	if file.Slots == nil {
		file.Slots = map[string]Slot{}
	}
	if file.Attempts == nil {
		file.Attempts = map[string]int{}
	}
	if file.StartSeen == nil {
		file.StartSeen = map[string]int{}
	}
	return durable.WriteJSON(path, file)
}

// LoadPolicy reads policy.json.
func LoadPolicy(path string) (PolicyFile, error) {
	var file PolicyFile
	if err := loadJSON(path, &file); err != nil {
		return PolicyFile{}, err
	}
	if file.Snapshots == nil {
		file.Snapshots = map[string]sdlc.Version{}
	}
	if file.Processes == nil {
		file.Processes = map[string]config.Process{}
	}
	return file, nil
}

// SavePolicy writes policy.json.
func SavePolicy(path string, file PolicyFile) error {
	if file.Snapshots == nil {
		file.Snapshots = map[string]sdlc.Version{}
	}
	if file.Processes == nil {
		file.Processes = map[string]config.Process{}
	}
	return durable.WriteJSON(path, file)
}

// LoadHalt reads halt.json.
func LoadHalt(path string) (HaltFile, error) {
	var file HaltFile
	return file, loadJSON(path, &file)
}

// SaveHalt writes halt.json.
func SaveHalt(path string, file HaltFile) error {
	return durable.WriteJSON(path, file)
}

// LoadClaiming reads claiming.json. Missing means claiming is on.
func LoadClaiming(path string) (Claiming, error) {
	var file Claiming
	return file, loadJSON(path, &file)
}

// SaveClaiming writes claiming.json.
func SaveClaiming(path string, file Claiming) error {
	return durable.WriteJSON(path, file)
}

// SaveHeartbeat writes heartbeat.json.
func SaveHeartbeat(path string, beat Heartbeat) error {
	return durable.WriteJSON(path, beat)
}

// LoadHeartbeat reads heartbeat.json. A missing file is the zero heartbeat.
func LoadHeartbeat(path string) (Heartbeat, error) {
	var beat Heartbeat
	return beat, loadJSON(path, &beat)
}

// LoadHarnessPause reads the harness pause.
func LoadHarnessPause(path string) (retry.HarnessPause, error) {
	var pause retry.HarnessPause
	return pause, loadJSON(path, &pause)
}

// SaveHarnessPause writes the harness pause.
func SaveHarnessPause(path string, pause retry.HarnessPause) error {
	return durable.WriteJSON(path, pause)
}

// Key is the map key of one issue.
func Key(issue int) string {
	return strconv.Itoa(issue)
}

func loadJSON(path string, dest any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return ferr.Wrap(ferr.KindIO, "read "+path, err)
	}
	if err := json.Unmarshal(data, dest); err != nil {
		return ferr.Wrap(ferr.KindConfig, path, err)
	}
	return nil
}

// Skipped is state/skipped.json: why ready tickets were not taken.
type Skipped struct {
	// Reason stops every new ticket. Empty means that tickets are taken.
	Reason  string `json:"reason"`
	Tickets []Skip `json:"tickets"`
}

// Skip is one ticket that waits, and why.
type Skip struct {
	Issue  int    `json:"issue"`
	Reason string `json:"reason"`
	// Held means that the ticket itself is not free, so a free place would not
	// help it.
	Held bool `json:"held,omitempty"`
}

// LoadSkipped reads the last look at ready tickets.
func LoadSkipped(path string) (Skipped, error) {
	var file Skipped
	err := loadJSON(path, &file)
	return file, err
}

// SaveSkipped writes the last look at ready tickets.
func SaveSkipped(path string, file Skipped) error { return durable.WriteJSON(path, file) }

// Run is one saved session that belongs to no task.
type Run struct {
	PID   int       `json:"pid"`
	Start time.Time `json:"start"`
}

// LoadRun reads a saved session. A missing or damaged file is no session.
func LoadRun(path string) Run {
	var run Run
	_ = loadJSON(path, &run)
	return run
}

// SaveRun writes a session that belongs to no task.
func SaveRun(path string, run Run) error { return durable.WriteJSON(path, run) }
