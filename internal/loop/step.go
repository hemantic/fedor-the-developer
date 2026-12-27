package loop

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/harness"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/internal/sdlc"
	"github.com/hemantic/fedor-the-developer/internal/slot"
)

const (
	phasePlan      = "plan"
	phaseImplement = "implement"
	phaseReview    = "review"
	// phaseCheck is the separate review by a reader. phaseReview means that
	// the work is ready and waits for people.
	phaseCheck   = "check"
	phaseLanding = "landing"
)

// stepOwned moves one task that the claim gives to this instance. A task on
// its way to another one only stops.
func (s *Service) stepOwned(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	if in.view != nil && in.view.Claims[item.Issue].Handover != nil {
		return s.yield(ctx, in, item)
	}
	item = s.repairWorktree(ctx, in, s.announce(ctx, in, item))
	if in.view != nil && !item.Announced && !in.halt.Halted && !item.Closed {
		return item
	}
	item = s.sendUnsent(ctx, in, item)
	return s.stepSlot(ctx, in, s.takeReturn(ctx, in, s.followLanding(in, item)))
}

func (s *Service) stepSlot(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	in.layers.Process = processFor(in.policy, item.Policy, in.layers.Process)
	if item.Job != registry.JobNone {
		return s.stepJob(ctx, in, item)
	}
	if !item.MergeSent.IsZero() && !item.Closed {
		if item = s.resolveMerge(ctx, in, item); !item.Closed {
			return item
		}
	}
	if in.githubOK {
		item = s.syncIssue(ctx, in, item)
	}
	if item.Closed {
		return s.finishClosed(ctx, in, item)
	}
	if slot.ChatKeepsTask(item.Owner) {
		return s.chatProblem(ctx, in, s.holdChat(item))
	}
	item = takeResume(in, item)
	switch item.Wait {
	case retry.WaitPerson:
		return s.awaitPerson(ctx, in, item)
	case retry.WaitLanding:
		return s.awaitTurn(ctx, in, item)
	case retry.WaitRetry:
		return s.awaitRetry(ctx, in, item)
	case retry.WaitCI:
		return s.watchCI(ctx, in, item)
	case retry.WaitBaseBroken:
		return s.watchBase(ctx, in, item)
	case retry.WaitRunning, retry.WaitChat:
	}
	return s.stepRunning(ctx, in, item)
}

// takeResume applies one fedor retry.
func takeResume(in stepInput, item registry.Slot) registry.Slot {
	key := registry.Key(item.Issue)
	task, ok := in.retries.Tasks[key]
	if !ok || !task.Resume {
		return item
	}
	task.Resume = false
	in.retries.Tasks[key] = task
	return continueNow(item)
}

// continueNow makes a stopped task due at once. A task that is running, or
// that waits for CI, already moves by itself.
func continueNow(item registry.Slot) registry.Slot {
	if item.LandStop {
		item.LandStop = false
		item.LandNotices = nil
	}
	if item.Phase == phaseReview || (item.Wait != retry.WaitPerson && item.Wait != retry.WaitRetry) {
		return item
	}
	item.Wait = retry.WaitRetry
	item.Problem = ""
	return item
}

func (s *Service) awaitPerson(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	if item.Phase == phaseReview {
		return s.awaitLand(ctx, in, item)
	}
	if item.Phase != phasePlan || item.Plan == "" || in.halt.Halted {
		return item
	}
	if !item.Approved && !s.approvedByLabel(ctx, in, item) {
		return item
	}
	s.dropLabel(ctx, in, item.Issue, in.layers.Process.Labels.Approved)
	item = enterPhase(in, item, phaseImplement)
	in.layers.Process = processFor(in.policy, item.Policy, in.layers.Process)
	return s.launch(ctx, in, item)
}

func (s *Service) awaitRetry(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	key := registry.Key(item.Issue)
	task := taskOf(in, item.Issue)
	if in.halt.Halted || item.Problem != "" && !retry.RetryDue(task, item.Problem, s.now()) {
		return item
	}
	task.Wait = retry.WaitRunning
	delete(task.NextAt, item.Problem)
	in.retries.Tasks[key] = task
	item.Problem = ""
	item.Wait = retry.WaitRunning
	next := item.Next
	item.Next = registry.NextAgent
	switch next {
	case registry.NextProvision:
		item.Job = registry.JobProvision
		return s.stepJob(ctx, in, item)
	case registry.NextPublish:
		item.Job = registry.JobPublish
		return s.stepJob(ctx, in, item)
	case registry.NextCI:
		return s.retriggerCI(ctx, in, item)
	case registry.NextAgent:
	}
	return s.launch(ctx, in, item)
}

func (s *Service) stepRunning(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	session := s.sessionOf(item)
	if session == nil {
		item, session = s.recover(in, item)
	}
	if session == nil {
		return s.launch(ctx, in, item)
	}
	if session.Ended() {
		if in.halt.Halted {
			return item
		}
		return s.afterRun(ctx, in, item)
	}
	limit := time.Duration(in.layers.Service.RunTimeoutMin) * time.Minute
	if limit <= 0 || item.SessionSince.IsZero() || s.now().Sub(item.SessionSince) < limit {
		return item
	}
	if err := stopSession(session); err != nil {
		s.writeLog(err.Error())
		return item
	}
	_ = os.Remove(filepath.Join(item.Worktree, ".dispatch", "outcome.json"))
	item.Reason = "the session ran longer than the limit"
	return s.afterRun(ctx, in, item)
}

func (s *Service) holdChat(item registry.Slot) registry.Slot {
	if session := s.sessionOf(item); session != nil {
		if err := stopSession(session); err != nil {
			// It still writes in the worktree. The next tick stops it again.
			s.writeLog(err.Error())
			return item
		}
	}
	item = s.dropSession(item)
	item.Wait = retry.WaitChat
	return item
}

func (s *Service) sessionOf(item registry.Slot) *harness.Session {
	if session, ok := s.Sessions[item.Issue]; ok {
		return session
	}
	if item.SessionPID == 0 {
		return nil
	}
	session := harness.Attach(item.SessionPID, item.SessionStart, s.sessionDir(item))
	s.Sessions[item.Issue] = session
	return session
}

func (s *Service) dropSession(item registry.Slot) registry.Slot {
	delete(s.Sessions, item.Issue)
	item.SessionPID = 0
	item.SessionStart = time.Time{}
	item.SessionSince = time.Time{}
	return item
}

func taskOf(in stepInput, issue int) retry.Task {
	task, ok := in.retries.Tasks[registry.Key(issue)]
	if !ok {
		return retry.NewTask()
	}
	return task
}

func enterPhase(in stepInput, item registry.Slot, phase string) registry.Slot {
	saved := sdlc.SelectForPhase(sdlc.Snapshot{Task: registry.Key(item.Issue), Phase: item.Phase, Version: item.Policy}, sdlc.Version{ID: in.policy.Active.ID}, true)
	item.Phase = phase
	item.Policy = saved.Version
	item.Wait = retry.WaitRunning
	return item
}
