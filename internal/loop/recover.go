package loop

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/harness"
	"github.com/hemantic/fedor-the-developer/internal/heal"
	"github.com/hemantic/fedor-the-developer/internal/machine"
	"github.com/hemantic/fedor-the-developer/internal/recovery"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/skills"
)

const recoveryPrefix = "recovery-"

func (s *Service) recoveryDir() string { return filepath.Join(s.Dir.State(), "recovery") }

func (s *Service) recoveryProposal() string {
	return filepath.Join(s.recoveryDir(), ".dispatch", "recovery.json")
}

func (s *Service) fixTree(fix recovery.Fix) string {
	return filepath.Join(s.Dir.Worktrees(), fix.Branch)
}

// LoadRecovery reads what recovery did. A damaged file starts again.
func LoadRecovery(path string) recovery.File {
	var state recovery.File
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &state) != nil {
		return recovery.File{}
	}
	return state
}

func (s *Service) saveRecovery(state recovery.File) {
	s.logFailure(durable.WriteJSON(s.Dir.Recovery(), state))
}

func (s *Service) stopsNow(in stepInput, slots registry.File, state recovery.File) []recovery.Stop {
	labels := in.layers.Process.Labels
	return recovery.Stops(slots, *in.retries, labels.Blocked, labels.NeedsInput, state.Retried)
}

// stepRecovery runs the recovery skill for tasks that stopped. The other tasks
// do not wait for it.
func (s *Service) stepRecovery(ctx context.Context, in stepInput, slots *registry.File) {
	state := LoadRecovery(s.Dir.Recovery())
	if state.PID != 0 {
		s.collectRecovery(ctx, in, slots, state)
		return
	}
	if !in.layers.Service.Recovery || !in.githubOK || in.halt.Halted || s.launchesPaused() {
		return
	}
	if state.Fix != nil {
		s.startFix(ctx, in, state)
		return
	}
	state.Retried = slices.DeleteFunc(state.Retried, func(key string) bool {
		number, _, _ := strings.Cut(key, "/")
		_, open := slots.Slots[number]
		return !open
	})
	known := len(state.Looks) > 0
	due := state.Due(s.stopsNow(in, *slots, state), s.now())
	if len(due) > 0 && s.place(in, machine.KindRecovery, machine.KindRecovery) {
		state = s.startRecovery(in, state, due)
	}
	if known || len(state.Looks) > 0 {
		s.saveRecovery(state)
	}
}

func (s *Service) startRecovery(in stepInput, state recovery.File, due []recovery.Stop) recovery.File {
	_ = os.Remove(s.recoveryProposal())
	if err := os.MkdirAll(s.recoveryDir(), 0o755); err != nil {
		s.writeLog(err.Error())
		return state
	}
	about := s.healContext(heal.Finding{})
	in.layers.Harness.Permissions = config.PermissionsNarrow
	prompt := recovery.Prompt(skills.BlockedRecovery, recovery.Context{
		Instance: s.Dir.Name, Repository: s.Owner + "/" + s.Repo, Stops: due, Issues: state.Issues, Proposal: s.recoveryProposal(),
		Service: about.Service, Harness: about.Harness, Notes: about.Notes, Log: about.Log,
	})
	session, err := s.startSession(in, machine.KindRecovery, harness.Request{Worktree: s.recoveryDir(), Prompt: prompt})
	if err != nil {
		return state
	}
	state.PID, state.Start, state.At, state.Tasks = session.PID, session.Started, s.now(), nil
	for _, stop := range due {
		state.Tasks = append(state.Tasks, stop.Issue)
	}
	s.writeLog("recovery looks at " + issueList(state.Tasks))
	return state
}

func issueList(issues []int) string {
	var out []string
	for _, issue := range issues {
		out = append(out, "#"+registry.Key(issue))
	}
	return strings.Join(out, ", ")
}

func (s *Service) collectRecovery(ctx context.Context, in stepInput, slots *registry.File, state recovery.File) {
	dir := s.recoveryDir()
	if state.Fix != nil {
		dir = s.fixTree(*state.Fix)
	}
	session := harness.Attach(state.PID, state.Start, dir)
	if !session.Ended() {
		limit := time.Duration(in.layers.Service.RunTimeoutMin) * time.Minute
		if limit > 0 && s.now().Sub(state.At) >= limit {
			_ = stopSession(session)
		}
		return
	}
	// The answer goes to GitHub.
	if !in.githubOK {
		return
	}
	pid, tasks := state.PID, state.Tasks
	state.PID, state.Unsent = 0, false
	if state.Fix != nil {
		state.Result = s.publishFix(ctx, in, *state.Fix)
		state.Fix = nil
	} else {
		state = s.endRecovery(ctx, in, slots, state)
	}
	if state.Unsent && s.now().Sub(state.At) < recovery.SendAgain {
		state.PID, state.Tasks = pid, tasks
	}
	s.saveRecovery(state)
	s.writeLog("recovery ended: " + state.Result)
}

// endRecovery carries the answer out for the tasks that still stand where the
// skill saw them.
func (s *Service) endRecovery(ctx context.Context, in stepInput, slots *registry.File, state recovery.File) recovery.File {
	stops := slices.DeleteFunc(s.stopsNow(in, *slots, state), func(stop recovery.Stop) bool { return !slices.Contains(state.Tasks, stop.Issue) })
	state.Tasks = nil
	if len(stops) == 0 {
		state.Result = "the tasks went on by themselves"
		return state
	}
	data, err := os.ReadFile(s.recoveryProposal())
	if err != nil {
		state.Saw(stops, recovery.StatusFailed, s.now())
		state.Result = "the session proposed nothing"
		return state
	}
	proposal, about, err := recovery.Parse(data, stops)
	if err != nil {
		state.Saw(stops, recovery.StatusFailed, s.now())
		state.Result = "the proposal was refused: " + err.Error()
		return state
	}
	state.Saw(about, proposal.Status, s.now())
	switch proposal.Status {
	case recovery.StatusGone:
		return s.goOn(ctx, in, slots, state, about, proposal.Summary)
	case recovery.StatusChange:
		change := s.applyHeal(proposal.Proposal)
		if !strings.HasPrefix(change, "changed ") {
			state.Result = change
			return state
		}
		return s.goOn(ctx, in, slots, state, about, proposal.Summary)
	case recovery.StatusRepository, recovery.StatusDispatcher:
		return s.reportCause(ctx, in, state, about, proposal)
	}
	what := map[string]string{
		recovery.StatusWait:     "The task only waits, and that is right: ",
		recovery.StatusQuestion: "This needs the decision of a person: ",
		recovery.StatusPerson:   "Fedor cannot continue without a person: ",
	}[proposal.Status]
	s.tellStopped(ctx, in, about, what+proposal.Summary)
	state.Result = proposal.Status + ": " + proposal.Summary
	return state
}

func (s *Service) tellStopped(ctx context.Context, in stepInput, about []recovery.Stop, text string) {
	for _, stop := range about {
		s.comment(ctx, in, stop.Issue, "Recovery looked at this task. "+text)
	}
}

// goOn continues the tasks whose cause is gone, once for each failure. The
// counts of tries come back when the failure does.
func (s *Service) goOn(ctx context.Context, in stepInput, slots *registry.File, state recovery.File, about []recovery.Stop, why string) recovery.File {
	var done []int
	for _, stop := range about {
		if err := in.client.Comment(ctx, stop.Issue, "/retry\n\nRecovery: "+why); err != nil {
			s.writeLog(fmt.Sprintf("issue %d: not continued: %v", stop.Issue, err))
			// The look stays, so no new session starts at once.
			continue
		}
		key := registry.Key(stop.Issue)
		in.retries.Tasks[key] = retry.AgentRetry(in.retries.Tasks[key])
		slots.Slots[key] = continueNow(slots.Slots[key])
		state.Retried = append(state.Retried, stop.Key)
		// When the failure comes back, it is a new stop.
		delete(state.Looks, stop.Key)
		done = append(done, stop.Issue)
	}
	state.Result = "continued " + cmp.Or(issueList(done), "nothing") + ": " + why
	s.wakeUp()
	return state
}

// reportCause opens one issue about a cause outside the instance.
func (s *Service) reportCause(ctx context.Context, in stepInput, state recovery.File, about []recovery.Stop, proposal recovery.Proposal) recovery.File {
	var stopped []int
	for _, stop := range about {
		stopped = append(stopped, stop.Issue)
	}
	number := proposal.Issue
	title, _, _ := strings.Cut(proposal.Summary, "\n")
	known := number > 0 && state.Issues[registry.Key(number)] != ""
	if !known {
		body := fmt.Sprintf("%s\n\nThis stops the work on %s. Fedor starts no work on this issue by itself.", proposal.Summary, issueList(stopped))
		if proposal.Status == recovery.StatusDispatcher {
			body = "This looks like a defect of the dispatcher, not of this repository.\n\n" + body
		}
		var err error
		if number, err = in.client.CreateIssue(ctx, title, body); err != nil {
			// The look stays, so no new session starts at once.
			state.Unsent = true
			state.Result = "no issue was opened: " + err.Error()
			return state
		}
		if state.Issues == nil {
			state.Issues = map[string]string{}
		}
		state.Issues[registry.Key(number)] = title
	}
	s.tellStopped(ctx, in, about, fmt.Sprintf("The cause is described in #%d. When it is repaired, comment `/retry`.", number))
	state.Result = fmt.Sprintf("the cause is in issue %d", number)
	if proposal.Status == recovery.StatusRepository && proposal.Fix != "" && !known {
		state.Fix = &recovery.Fix{Issue: number, Title: title, Text: proposal.Fix, Branch: recoveryPrefix + registry.Key(number)}
	}
	return state
}

// startFix starts the session that repairs a repository cause.
func (s *Service) startFix(ctx context.Context, in stepInput, state recovery.File) {
	if !s.place(in, machine.KindRecovery, machine.KindRecovery) {
		return
	}
	tree, base := s.fixTree(*state.Fix), in.layers.Process.BaseBranch
	_, _ = git(ctx, s.Runner, s.Checkout, "worktree", "remove", "--force", tree)
	_, err := git(ctx, s.Runner, s.Checkout, "worktree", "add", "--no-track", "-B", state.Fix.Branch, tree, remoteBase(base))
	if err == nil {
		var session *harness.Session
		if session, err = s.startSession(in, machine.KindRecovery, harness.Request{Worktree: tree, Prompt: recovery.FixPrompt(*state.Fix)}); err == nil {
			state.PID, state.Start, state.At = session.PID, session.Started, s.now()
		}
	}
	if err != nil {
		state.Fix, state.Result = nil, fmt.Sprintf("the repair for issue %d did not start: %v", state.Fix.Issue, err)
	}
	s.saveRecovery(state)
}

// publishFix opens a pull request for a person to merge.
func (s *Service) publishFix(ctx context.Context, in stepInput, fix recovery.Fix) string {
	tree, base := s.fixTree(fix), in.layers.Process.BaseBranch
	failed := func(err error) string { return fmt.Sprintf("the repair for issue %d failed: %v", fix.Issue, err) }
	outcome := harness.ReadOutcome(tree)
	if outcome == nil || !outcome.Valid || outcome.Status != "done" {
		return fmt.Sprintf("the session made no repair for issue %d", fix.Issue)
	}
	if err := commitAll(ctx, s.Runner, tree, fix.Title, false); err != nil {
		return failed(err)
	}
	diff, err := git(ctx, s.Runner, tree, "diff", "--name-only", remoteBase(base)+"...HEAD")
	if err != nil {
		return failed(err)
	}
	for name := range strings.SplitSeq(diff, "\n") {
		if diff == "" || forbiddenRepair(name) {
			return fmt.Sprintf("the repair for issue %d was refused, because it changed %s", fix.Issue, cmp.Or(name, "nothing"))
		}
	}
	if err := pushTo(ctx, s.Runner, tree, fix.Branch); err != nil {
		return failed(err)
	}
	number, err := in.client.CreatePR(ctx, fix.Title, fmt.Sprintf("Fixes #%d\n\n%s", fix.Issue, outcome.Summary), fix.Branch, base, false)
	if err != nil {
		return failed(err)
	}
	return fmt.Sprintf("opened pull request %d for issue %d", number, fix.Issue)
}

// forbiddenRepair names the files that only people change.
func forbiddenRepair(name string) bool {
	return strings.HasPrefix(name, ".fedor/") || slices.Contains([]string{"SDLC.md", "AGENTS.md", "CLAUDE.md"}, path.Base(name))
}
