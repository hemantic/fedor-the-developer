// Package recovery decides when an instance looks at its stopped tasks, and
// which answers of the recovery skill it accepts. The skill changes nothing
// itself.
package recovery

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/heal"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
)

const (
	// Pile is how many unanswered needs-input tasks start the skill.
	Pile = 3
	// Unanswered is how long such a task waits before it counts.
	Unanswered = time.Hour
	// Again is when a stop whose cause was not a question is looked at again.
	Again = 24 * time.Hour
	// most is how many tasks one session looks at.
	most = 10
)

// The answers of the skill.
const (
	StatusGone       = "gone"
	StatusChange     = heal.StatusChange
	StatusRepository = heal.StatusRepository
	StatusDispatcher = heal.StatusDispatcher
	StatusWait       = "wait"
	StatusQuestion   = "question"
	StatusPerson     = "person"
	// StatusFailed is a session without a usable answer.
	StatusFailed = "failed"
)

// Stop is one task that does not go on by itself.
type Stop struct {
	Key     string
	Issue   int
	Blocked bool
	Reason  string
	// Tried means the skill continued this task once for the same failure.
	Tried bool
}

// Look is what the skill said about a stop.
type Look struct {
	// Since is when the stop was first seen.
	Since  time.Time `json:"since"`
	At     time.Time `json:"at"`
	Status string    `json:"status,omitempty"`
}

// File is state/recovery.json.
type File struct {
	// PID and Start find the running session after a restart. Fix means that it
	// makes the change of a repository cause.
	PID   int       `json:"pid,omitempty"`
	Start time.Time `json:"start"`
	At    time.Time `json:"at"`
	Fix   *Fix      `json:"fix,omitempty"`
	// Tasks are the stops that the session looks at.
	Tasks []int           `json:"tasks,omitempty"`
	Looks map[string]Look `json:"looks,omitempty"`
	// Retried names the failures for which the skill continued a task.
	Retried []string `json:"retried,omitempty"`
	// Issues are the issues that it opened, by number, with the cause.
	Issues map[string]string `json:"issues,omitempty"`
	Result string            `json:"result,omitempty"`
	// Unsent means that GitHub did not take the issue about the cause, so the
	// same answer is carried out again.
	Unsent bool `json:"unsent,omitempty"`
}

// SendAgain is how long an answer that GitHub does not take is tried again.
const SendAgain = time.Hour

// Fix is a change of the repository that a session makes.
type Fix struct {
	Issue  int    `json:"issue"`
	Title  string `json:"title"`
	Text   string `json:"text"`
	Branch string `json:"branch"`
}

// Stops lists the tasks that wait for a person, and tells blocked from
// needs-input by the label that each one wants.
func Stops(slots registry.File, retries retry.File, blocked, needsInput string, retried []string) []Stop {
	var out []Stop
	for _, key := range slices.Sorted(maps.Keys(slots.Slots)) {
		item := slots.Slots[key]
		if item.Holder != "" || item.Closed || item.Wait != retry.WaitPerson {
			continue
		}
		stop := Stop{Issue: item.Issue, Reason: item.Reason, Blocked: item.WantLabel == blocked}
		if !stop.Blocked && item.WantLabel != needsInput {
			continue
		}
		failure := string(item.Problem) + "/" + retries.Tasks[key].LastFailure[item.Problem]
		if !stop.Blocked {
			failure = "needs-input/" + item.Reason
		}
		stop.Key = fmt.Sprintf("%s/%d/%s", key, item.Attempt, failure)
		stop.Tried = slices.Contains(retried, stop.Key)
		out = append(out, stop)
	}
	return out
}

// Due forgets the stops that are over, and returns those that the skill should
// look at now.
func (f *File) Due(stops []Stop, now time.Time) []Stop {
	looks := map[string]Look{}
	var blocked, waiting []Stop
	for _, stop := range stops {
		look, known := f.Looks[stop.Key]
		if !known {
			look.Since = now
		}
		looks[stop.Key] = look
		switch {
		case !look.At.IsZero() && !look.again(stop, now):
		case stop.Blocked:
			blocked = append(blocked, stop)
		case now.Sub(look.Since) >= Unanswered:
			waiting = append(waiting, stop)
		}
	}
	f.Looks = looks
	if len(waiting) >= Pile {
		blocked = append(blocked, waiting...)
	}
	return blocked[:min(len(blocked), most)]
}

func (l Look) again(stop Stop, now time.Time) bool {
	return l.Status != StatusQuestion && l.Status != StatusWait && !stop.Tried && now.Sub(l.At) >= Again
}

// Saw records the answer for some stops.
func (f *File) Saw(stops []Stop, status string, now time.Time) {
	for _, stop := range stops {
		look := f.Looks[stop.Key]
		look.At, look.Status = now, status
		f.Looks[stop.Key] = look
	}
}

// Proposal is the answer of the skill.
type Proposal struct {
	heal.Proposal
	Tasks    []int  `json:"tasks"`
	Evidence string `json:"evidence,omitempty"`
	Issue    int    `json:"issue,omitempty"`
	Fix      string `json:"fix,omitempty"`
}

// Parse reads an answer about some of the given stops. It returns the stops
// that the answer is about.
func Parse(data []byte, stops []Stop) (Proposal, []Stop, error) {
	var out Proposal
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil {
		return out, nil, err
	}
	out.Summary, out.Note, out.Fix = strings.TrimSpace(out.Summary), strings.TrimSpace(out.Note), strings.TrimSpace(out.Fix)
	var about []Stop
	for _, stop := range stops {
		if slices.Contains(out.Tasks, stop.Issue) {
			about = append(about, stop)
		}
	}
	return out, about, out.check(about)
}

func (p Proposal) check(about []Stop) error {
	continues := p.Status == StatusGone || p.Status == StatusChange
	switch {
	case p.Summary == "":
		return errors.New("the proposal has no summary")
	case len(about) == 0:
		return errors.New("the proposal names no stopped task")
	case continues && strings.TrimSpace(p.Evidence) == "":
		return errors.New("the proposal has no evidence that the cause is gone")
	case continues && slices.ContainsFunc(about, func(stop Stop) bool { return stop.Tried }):
		return errors.New("the same failure came back after the last recovery")
	case p.Status != StatusChange && len(p.Changed()) > 0:
		return errors.New("only the status change may change settings")
	}
	switch p.Status {
	case StatusChange:
		return p.CheckChange()
	case StatusGone, StatusRepository, StatusDispatcher, StatusWait, StatusQuestion, StatusPerson:
		return nil
	default:
		return fmt.Errorf("the proposal has the unknown status %q", p.Status)
	}
}

// Context is what the session gets besides the skill.
type Context struct {
	Instance   string
	Repository string
	Stops      []Stop
	Issues     map[string]string
	Service    string
	Harness    string
	Notes      string
	Log        string
	Proposal   string
}

// Marker is the first line of the prompt.
const Marker = "Recover stopped tasks of this dispatcher instance."

// Prompt gives the skill its task.
func Prompt(skill string, in Context) string {
	var tasks []string
	for _, stop := range in.Stops {
		label, tried := "needs-input", ""
		if stop.Blocked {
			label = "blocked"
		}
		if stop.Tried {
			tried = " It was already continued once for this failure."
		}
		tasks = append(tasks, fmt.Sprintf("- #%d, %s: %s%s", stop.Issue, label, strings.ReplaceAll(stop.Reason, "\n", "\n  "), tried))
	}
	known := []string{"none"}
	if len(in.Issues) > 0 {
		known = nil
		for _, number := range slices.Sorted(maps.Keys(in.Issues)) {
			known = append(known, "- #"+number+": "+in.Issues[number])
		}
	}
	if _, body, ok := strings.Cut(strings.TrimPrefix(skill, "---\n"), "\n---\n"); ok {
		skill = strings.TrimSpace(body)
	}
	return Marker + "\n\n" + skill + "\n\n## This time\n\nInstance: " + in.Instance + "\nRepository: " + in.Repository +
		"\nWrite the proposal to " + in.Proposal + "\n\nStopped tasks:\n" + strings.Join(tasks, "\n") +
		"\n\nIssues that recovery opened earlier:\n" + strings.Join(known, "\n") +
		"\n\nsettings/service.json:\n" + in.Service + "\n\nsettings/harness.json:\n" + in.Harness +
		"\n\nnotes.md:\n" + in.Notes + "\n\nLog:\n" + in.Log + "\n"
}

// FixPrompt asks for the change of a repository cause.
func FixPrompt(fix Fix) string {
	return fmt.Sprintf(`Make one small change in this repository. It repairs what stops the work of
other tasks, see issue #%d.

%s

Change only what this needs. Do not change SDLC.md, .fedor/, or the instruction
files for agents. Do not commit, push, or comment: the dispatcher does it. When
the change turns out to be large or unclear, change nothing.

When you stop, write .dispatch/outcome.json:

{"status": "done", "summary": "What you changed and why"}

Use the status "no_change" when you changed nothing.
`, fix.Issue, fix.Text)
}
