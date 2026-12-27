package loop

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/harness"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
)

// ReadSession is the internal entry with which the agent of a slot reads
// another session of its task. It is not an operator command.
const ReadSession = "__session"

const (
	catalogName = "sessions.json"
	taskFile    = "task.md"
)

// sideOf names the narrow fixes that get a session of their own. It is empty
// for work of the primary session.
func sideOf(kind retry.Kind) string {
	switch kind {
	case retry.KindCheckFailed:
		return "ci"
	case retry.KindPrepush:
		return "prepush"
	case retry.KindConflict:
		return "conflict"
	case retry.KindAgentRun, retry.KindPlanning, retry.KindProvision, retry.KindCIInfra, retry.KindCIMissing, retry.KindCIUnresolved, retry.KindSource:
	}
	return ""
}

// nextSession chooses the session of the next run. The primary session goes
// on. A narrow fix gets a fresh one, and an interrupted fix goes on in its own.
func (s *Service) nextSession(in stepInput, item registry.Slot) (registry.Session, bool) {
	role, purpose := registry.RolePrimary, ""
	if item.Side != "" && len(item.Unread) == 0 {
		role, purpose = registry.RoleSide, item.Side
	}
	for i := len(item.Sessions) - 1; i >= 0; i-- {
		last := item.Sessions[i]
		if last.Role != role || last.For != purpose {
			continue
		}
		if last.ID != "" && last.Kind == in.layers.Harness.Kind && (role == registry.RolePrimary || last.Cut) {
			return last, true
		}
		break
	}
	return s.newSession(in, item, role, purpose), false
}

func (s *Service) newSession(in stepInput, item registry.Slot, role, purpose string) registry.Session {
	name := registry.Key(len(item.Sessions) + 1)
	return registry.Session{
		Name: name, Role: role, For: purpose, Kind: in.layers.Harness.Kind, Model: in.layers.Harness.Model,
		Started: s.now(), Log: "sessions/" + name + ".log", Version: s.version,
	}
}

func continued(entry registry.Session, continues bool) string {
	if continues {
		return entry.ID
	}
	return ""
}

// recordSession puts the running session at the end of the catalog.
func recordSession(item registry.Slot, entry registry.Session) registry.Slot {
	entry.Policy, entry.Phase = item.Policy, item.Phase
	var sessions []registry.Session
	for _, other := range item.Sessions {
		if other.Name != entry.Name {
			sessions = append(sessions, other)
		}
	}
	item.Sessions = append(sessions, entry)
	writeCatalog(item)
	return item
}

// launchFile holds what the session gets, from right before it starts. A
// service that is killed before it saves the task finds it there.
const launchFile = "launch.json"

type launchNote struct {
	Session registry.Session `json:"session"`
	Inbox   string           `json:"inbox,omitempty"`
	Unread  []int            `json:"unread,omitempty"`
}

func (s *Service) noteLaunch(item registry.Slot, note launchNote) {
	data, _ := json.Marshal(note)
	s.logFailure(writeSlotFile(s.sessionDir(item), launchFile, string(data)))
}

// launched records the session that started and what it was given.
func launched(item registry.Slot, note launchNote) registry.Slot {
	item = recordSession(item, note.Session)
	item.Given = note.Inbox
	item.Inbox = strings.TrimPrefix(strings.TrimPrefix(item.Inbox, note.Inbox), "\n\n")
	item.Reading = append(item.Reading, note.Unread...)
	item.Unread = slices.DeleteFunc(slices.Clone(item.Unread), func(id int) bool { return slices.Contains(note.Unread, id) })
	return item
}

func writeCatalog(item registry.Slot) {
	data, _ := json.MarshalIndent(item.Sessions, "", "  ")
	_ = writeSlotFile(item.Worktree, catalogName, string(data)+"\n")
}

// unknownSession is how a harness says that it lost a session.
var unknownSession = regexp.MustCompile(`(?i)no conversation|(session|thread|conversation).*not found|no such (session|thread)`)

// endSession learns from the log how the last run ended. It reports false when
// the harness itself failed: then the task lost nothing and waits for the next
// launch.
func (s *Service) endSession(in stepInput, item registry.Slot, since time.Time) (registry.Slot, bool) {
	if len(item.Sessions) == 0 {
		return item, true
	}
	last := len(item.Sessions) - 1
	entry := item.Sessions[last]
	report := harness.ReadReport(config.Harness{Kind: entry.Kind}, filepath.Join(item.Worktree, ".dispatch", entry.Log))
	s.countRun(item, since, entry, report)
	outcome := harness.ReadOutcome(item.Worktree)
	twice := entry.Cut
	entry.ID = cmp.Or(report.Session, entry.ID)
	entry.Cut = outcome == nil || !outcome.Valid
	if entry.Cut && (twice || unknownSession.MatchString(report.Detail)) {
		entry.ID = ""
	}
	if item.Reason == "" && entry.Cut {
		item.Reason = report.Detail
	}
	item.Sessions = append(item.Sessions[:last:last], entry)
	writeCatalog(item)
	given := item.Given
	item.Given = ""
	if entry.Cut && given != "" && (entry.ID == "" || report.Problem != harness.ProblemNone) {
		later := item.Inbox
		item.Inbox = given
		if later != "" {
			item = addInbox(item, later)
		}
	}
	return item, !entry.Cut || !s.harnessFailed(in, report)
}

// harnessFailed pauses all launches when the login or the usage limit of the
// harness stopped a run. A run that ended by itself lifts such a pause.
func (s *Service) harnessFailed(in stepInput, report harness.Report) bool {
	reason := ""
	switch report.Problem {
	case harness.ProblemNone:
		_ = registry.SaveHarnessPause(s.Dir.HarnessPause(), retry.HarnessReady())
		return false
	case harness.ProblemLogin:
		reason = "the harness is not logged in: "
	case harness.ProblemLimit:
		reason = "the usage limit of the harness is reached: "
	}
	pause, _ := registry.LoadHarnessPause(s.Dir.HarnessPause())
	pause = retry.PauseHarness(pause, s.now(), retry.PolicyFor(in.layers.Service.Retries, retry.KindAgentRun))
	pause.Reason = reason + report.Detail
	if report.Until.After(s.now()) {
		pause.Until = report.Until
	}
	_ = registry.SaveHarnessPause(s.Dir.HarnessPause(), pause)
	s.writeLog("launches pause until " + pause.Until.UTC().Format(time.RFC3339) + ": " + pause.Reason)
	return true
}

// catalogText lists the other sessions, not what was said in them.
func catalogText(item registry.Slot, current string) string {
	var lines []string
	for _, entry := range item.Sessions {
		if entry.Name != current {
			lines = append(lines, fmt.Sprintf("- %s: %s, %s, started %s", entry.Name, strings.TrimSpace(entry.Role+" "+entry.For), strings.TrimSpace(entry.Kind+" "+entry.Model), entry.Started.UTC().Format(time.RFC3339)))
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "Other sessions worked on this task:\n" + strings.Join(lines, "\n") +
		"\nWhen you need to know what was said in one, run `fedor " + ReadSession + " <number>` in this worktree."
}

// worktreeState is what a new session needs to go on after a lost one.
func (s *Service) worktreeState(ctx context.Context, item registry.Slot, base string) string {
	commits, _ := git(ctx, s.Runner, item.Worktree, "log", "--oneline", "-20", remoteBase(base)+"..HEAD")
	changes, _ := git(ctx, s.Runner, item.Worktree, "status", "--short")
	return "An earlier session worked here, and you go on from its state.\nCommits of this branch:\n" + cmp.Or(commits, "none") + "\nChanges without a commit:\n" + cmp.Or(changes, "none")
}

// SessionText returns what was said in one session of the slot that holds cwd.
func SessionText(cwd, name string) (string, error) {
	for dir := resolvePath(cwd); ; dir = filepath.Dir(dir) {
		data, err := os.ReadFile(filepath.Join(dir, ".dispatch", catalogName))
		if err != nil {
			if dir == filepath.Dir(dir) {
				return "", ferr.New(ferr.KindNotFound, "this directory is not the worktree of a slot")
			}
			continue
		}
		var sessions []registry.Session
		if err := json.Unmarshal(data, &sessions); err != nil {
			return "", ferr.Wrap(ferr.KindConfig, catalogName, err)
		}
		for _, entry := range sessions {
			if entry.Name == name {
				return harness.Messages(config.Harness{Kind: entry.Kind}, filepath.Join(dir, ".dispatch", entry.Log))
			}
		}
		return "", ferr.New(ferr.KindNotFound, "the task has no session "+name)
	}
}
