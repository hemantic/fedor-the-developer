package loop

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/hemantic/fedor-the-developer/internal/harness"
	"github.com/hemantic/fedor-the-developer/internal/machine"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/internal/safety"
	"github.com/hemantic/fedor-the-developer/internal/secrets"
	"github.com/hemantic/fedor-the-developer/internal/slot"
)

// launch starts one session. A harness that cannot start is a problem of the
// machine: all launches pause, and the task loses no retry.
func (s *Service) launch(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	item.Wait = retry.WaitRunning
	if in.halt.Halted || s.launchesPaused() {
		return item
	}
	if (!item.Provisioned || item.Stale) && !item.Update {
		item.Job = registry.JobProvision
		return s.stepJob(ctx, in, item)
	}
	if item.Phase == phaseCheck {
		return s.launchReview(ctx, in, item)
	}
	if item.Phase == phaseReview || item.Phase == phaseLanding {
		item = enterPhase(in, item, phaseImplement)
		in.layers.Process = processFor(in.policy, item.Policy, in.layers.Process)
	}
	launch := registry.Key(item.Issue)
	if !s.place(in, launch, kindOf(item)) {
		item.Reason = noPlace
		return item
	}
	item = s.mergeAuthor(ctx, item)
	entry, continues := s.nextSession(in, item)
	note := launchNote{Session: entry, Inbox: item.Inbox, Unread: item.Unread}
	prompt, err := s.sessionPrompt(ctx, in.layers, item, entry, continues)
	if err != nil {
		s.writeLog("no session started: " + err.Error())
		return item
	}
	s.noteLaunch(item, note)
	session, err := s.startSession(in, launch, harness.Request{Worktree: item.Worktree, Prompt: prompt, Log: entry.Log, Continue: continued(entry, continues)})
	if err != nil {
		return item
	}
	s.countLaunch(item, promptOf(item, entry, continues))
	note.Session.ID = session.Name
	item = launched(item, note)
	s.Sessions[item.Issue] = session
	item.SessionPID = session.PID
	item.SessionStart = session.Started
	item.SessionSince = s.now()
	item.Reason = ""
	item.LandStop, item.LandNotices = false, nil
	return s.setPhaseLabel(ctx, in, item, "")
}

func (s *Service) launchesPaused() bool {
	pause, _ := registry.LoadHarnessPause(s.Dir.HarnessPause())
	return retry.HarnessBlocked(pause, s.now())
}

// startSession fills in what every session of the instance shares. The caller
// has a place for this launch.
func (s *Service) startSession(in stepInput, launch string, request harness.Request) (*harness.Session, error) {
	pause, _ := registry.LoadHarnessPause(s.Dir.HarnessPause())
	keys, err := secrets.Load(s.Dir.Secrets())
	if err != nil {
		s.writeLog("no session started: " + err.Error())
		return nil, err
	}
	if launch == machine.KindImprove || launch == machine.KindCollect {
		// Its work goes to another repository, or it reads what strangers wrote.
		keys.Values = nil
	}
	request.Settings, request.Runner = in.layers.Harness, s.Runner
	request.Env = []string{"PATH=" + pathWithFedor()}
	for name, value := range keys.Values {
		request.Env = append(request.Env, name+"="+value)
	}
	session, err := harness.Start(request)
	if err != nil {
		s.writeLog("the harness did not start, launches pause: " + err.Error())
		policy := retry.PolicyFor(in.layers.Service.Retries, retry.KindAgentRun)
		_ = registry.SaveHarnessPause(s.Dir.HarnessPause(), retry.PauseHarness(pause, s.now(), policy))
		return nil, err
	}
	s.occupy(in, launch, session)
	if pause.Reason == "" {
		_ = registry.SaveHarnessPause(s.Dir.HarnessPause(), retry.HarnessReady())
	}
	go func() {
		session.Wait()
		s.wakeUp()
	}()
	return session, nil
}

// pathWithFedor lets a session run the fedor commands that its instructions
// name.
func pathWithFedor() string {
	program, _ := os.Executable()
	return filepath.Dir(program) + string(os.PathListSeparator) + os.Getenv("PATH")
}

func (s *Service) afterRun(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	since := item.SessionSince
	item = s.dropSession(item)
	if item.Phase == phaseCheck {
		item.Reading = nil
		return s.afterReview(ctx, in, item, since)
	}
	item, usable := s.endSession(in, item, since)
	if !usable {
		return item
	}
	item.Reading = nil
	if item.Phase == phasePlan {
		return s.afterPlan(ctx, in, item, harness.ReadOutcome(item.Worktree))
	}
	item.Job = registry.JobPublish
	return s.stepJob(ctx, in, item)
}

func (s *Service) afterPlan(ctx context.Context, in stepInput, item registry.Slot, outcome *safety.Outcome) registry.Slot {
	if outcome != nil && outcome.Valid && outcome.Status != "done" {
		return s.askAgentQuestion(ctx, in, item, outcome)
	}
	text, _ := os.ReadFile(filepath.Join(item.Worktree, ".dispatch", "plan.md"))
	plan := strings.TrimSpace(string(text))
	done := safety.MarksFinished(outcome)
	if done && plan == "" {
		plan = outcome.Summary
	}
	if !slot.AfterPlanning(plan != "", !done, false).AwaitPlan {
		return s.failKind(ctx, in, item, retry.KindPlanning, "no plan", registry.NextAgent)
	}
	item.Plan = plan
	item.Approved = false
	item.Wait = retry.WaitPerson
	item.Reason = "the plan waits for approval"
	item = s.ask(ctx, in, item, plan+"\n\nTo approve this plan, comment `/approve` or set the `"+in.layers.Process.Labels.Approved+"` label. A comment with changes sends it back to the agent.")
	return s.setPhaseLabel(ctx, in, item, in.layers.Process.Labels.Plan)
}

// askAgentQuestion parks the task with the agent's own words.
func (s *Service) askAgentQuestion(ctx context.Context, in stepInput, item registry.Slot, outcome *safety.Outcome) registry.Slot {
	labels := in.layers.Process.Labels
	switch outcome.Status {
	case "blocked":
		return s.askPerson(ctx, in, item, labels.Blocked, "The agent is blocked", outcome.Summary)
	case "no_change":
		return s.askPerson(ctx, in, item, labels.NeedsInput, "The agent found nothing to change", outcome.Summary)
	default:
		return s.askPerson(ctx, in, item, labels.NeedsInput, "The agent needs an answer", outcome.Summary)
	}
}

func (s *Service) askPerson(ctx context.Context, in stepInput, item registry.Slot, label, title, detail string) registry.Slot {
	item.Wait = retry.WaitPerson
	item.Reason = title
	text := title + "."
	if detail != "" {
		item.Reason = title + ": " + detail
		text += "\n\n" + detail
	}
	text += workLink(item) + "\n\nComment here to continue the task."
	item = s.ask(ctx, in, item, text)
	return s.setPhaseLabel(ctx, in, item, label)
}

func workLink(item registry.Slot) string {
	switch {
	case item.SavedBranch != "":
		return "\n\nThe unfinished work is in the branch `" + item.SavedBranch + "`."
	case item.PR > 0:
		return fmt.Sprintf("\n\nThe work so far is in #%d.", item.PR)
	default:
		return ""
	}
}

// failKind records one problem. The task waits for its next retry, or for a
// person when the retries are spent.
func (s *Service) failKind(ctx context.Context, in stepInput, item registry.Slot, kind retry.Kind, fingerprint string, next registry.Next) registry.Slot {
	policy := retry.PolicyFor(in.layers.Service.Retries, kind)
	task := retry.Report(taskOf(in, item.Issue), kind, fingerprint, s.now(), policy)
	in.retries.Tasks[registry.Key(item.Issue)] = task
	item.Next = next
	item.Problem = kind
	if side := sideOf(kind); side != "" && next == registry.NextAgent {
		item.Side = side
	}
	item.Wait = retry.WaitRetry
	if item.Reason == "" {
		item.Reason = fingerprint
	}
	s.writeLog(fmt.Sprintf("issue %d: %s, try %d: %s", item.Issue, kind, task.Counts[kind], item.Reason))
	if task.Wait != retry.WaitPerson {
		if next == registry.NextAgent && item.WantLabel == in.layers.Process.Labels.Review {
			// The work goes back to its agent, so it no longer waits for a merge.
			return s.setPhaseLabel(ctx, in, item, "")
		}
		return item
	}
	title := fmt.Sprintf("Fedor stopped after %d tries (%s)", task.Counts[kind], kind)
	return s.askPerson(ctx, in, item, in.layers.Process.Labels.Blocked, title, item.Reason+"\n\nWhen the cause is fixed, comment `/retry`.")
}

// ask writes what a person must answer. The task waits for that answer, so the
// text is kept until GitHub takes it.
func (s *Service) ask(ctx context.Context, in stepInput, item registry.Slot, text string) registry.Slot {
	item.Unsent = text
	return s.sendUnsent(ctx, in, item)
}

func (s *Service) sendUnsent(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	if item.Wait != retry.WaitPerson || item.Closed {
		// The task went on, so the question is over.
		item.Unsent = ""
	}
	if item.Unsent == "" || !in.githubOK {
		return item
	}
	if err := in.client.Comment(ctx, item.Issue, item.Unsent); err != nil {
		s.writeLog(fmt.Sprintf("issue %d: the question was not written and is sent again: %v", item.Issue, err))
		return item
	}
	item.Unsent = ""
	return item
}

func (s *Service) comment(ctx context.Context, in stepInput, issue int, text string) {
	if !in.githubOK {
		return
	}
	if err := in.client.Comment(ctx, issue, text); err != nil {
		s.writeLog(fmt.Sprintf("issue %d: no comment written: %v", issue, err))
	}
}

// setPhaseLabel names the one label that says what the task waits for.
func (s *Service) setPhaseLabel(ctx context.Context, in stepInput, item registry.Slot, label string) registry.Slot {
	item.WantLabel = label
	return s.syncLabel(ctx, in, item)
}

// syncLabel brings the labels on GitHub to the wanted one. What GitHub refused
// is tried again on the next tick.
func (s *Service) syncLabel(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	if in.halt.Halted && !item.Closed || !in.githubOK || in.noLabels {
		return item
	}
	var kept []string
	for _, old := range item.PhaseLabels {
		if old == item.WantLabel || !s.dropLabel(ctx, in, item.Issue, old) {
			kept = append(kept, old)
		}
	}
	if item.WantLabel != "" && !slices.Contains(kept, item.WantLabel) {
		if err := in.client.AddLabel(ctx, item.Issue, item.WantLabel); err != nil {
			s.writeLog(fmt.Sprintf("issue %d: label %s was not set: %v", item.Issue, item.WantLabel, err))
		} else {
			kept = append(kept, item.WantLabel)
		}
	}
	item.PhaseLabels = kept
	return item
}

// dropLabel reports whether the issue no longer has the label.
func (s *Service) dropLabel(ctx context.Context, in stepInput, issue int, label string) bool {
	if in.noLabels {
		return true
	}
	if err := in.client.RemoveLabel(ctx, issue, label); err != nil {
		s.writeLog(fmt.Sprintf("issue %d: label %s was not removed: %v", issue, label, err))
		return false
	}
	return true
}
