package loop

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/claims"
	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/diagnose"
	"github.com/hemantic/fedor-the-developer/internal/github"
	"github.com/hemantic/fedor-the-developer/internal/ingress"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
)

// ciView is the evidence about one head.
type ciView struct {
	diagnosis diagnose.Diagnosis
	run       diagnose.Run
	waiting   bool
}

func (s *Service) watchCI(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	if !in.layers.Process.CI.Enabled {
		return s.afterChecks(ctx, in, item)
	}
	view := s.observeCI(ctx, in, item, item.HeadSHA)
	if view.waiting {
		return item
	}
	item.CIRunID = view.run.RunID
	if item.Update && view.diagnosis != diagnose.DiagnosisUnknown && view.diagnosis != diagnose.DiagnosisGreen {
		return s.watchUpdate(ctx, in, item, view)
	}
	if view.run.Conclusion == "skipped" {
		item.Next = registry.NextCI
		return s.askPerson(ctx, in, item, in.layers.Process.Labels.NeedsInput, "CI skipped this revision",
			"The workflow `"+in.layers.Process.CI.Workflow+"` ended without running its job, which happens when it skips draft pull requests. Fedor makes a pull request ready only after its checks pass, so the workflow must run on drafts too. After the fix, comment `/retry`.")
	}
	switch view.diagnosis {
	case diagnose.DiagnosisUnknown:
	case diagnose.DiagnosisGreen:
		if in.halt.Halted {
			return item
		}
		return s.afterChecks(ctx, in, item)
	case diagnose.DiagnosisMissing:
		s.count("dispatch_ci_watchdog_total", 1)
		item.Reason = "the CI run of " + short(item.HeadSHA) + " is missing or does not end"
		return s.failKind(ctx, in, item, retry.KindCIMissing, "missing", registry.NextCI)
	case diagnose.DiagnosisInfra:
		s.count("dispatch_ci_class_total", 1, "infra")
		item.Reason = "CI lost its runner"
		return s.failKind(ctx, in, item, retry.KindCIInfra, "infra", registry.NextCI)
	case diagnose.DiagnosisBaseBroken:
		return s.inherited(ctx, in, item, view.run)
	case diagnose.DiagnosisCandidate:
		return s.ownFailure(ctx, in, item, view.run)
	case diagnose.DiagnosisUnresolved:
		item.Reason = fmt.Sprintf("CI run %d ended as %s (%s), and no run of the base commit %s explains it",
			view.run.RunID, view.run.Conclusion, strings.Join(view.run.FailedChecks, ", "), short(item.BaseSHA))
		return s.failKind(ctx, in, item, retry.KindCIUnresolved, "unresolved", registry.NextCI)
	}
	return item
}

// inherited waits for the base branch, unless this task is its repair.
func (s *Service) inherited(ctx context.Context, in stepInput, item registry.Slot, run diagnose.Run) registry.Slot {
	if strings.Contains(item.Stored.Body, brokenMark) {
		return s.ownFailure(ctx, in, item, run)
	}
	s.count("dispatch_ci_class_total", 1, "inherited")
	s.comment(ctx, in, item.Issue, "These checks also fail on `"+in.layers.Process.BaseBranch+"`: "+strings.Join(run.FailedChecks, ", ")+". The task continues by itself when they pass there.")
	item.Wait = retry.WaitBaseBroken
	item.Reason = "the base branch checks fail"
	return item
}

const brokenMark = "<!-- intake:" + ingress.BrokenBase + ":"

func (s *Service) ownFailure(ctx context.Context, in stepInput, item registry.Slot, run diagnose.Run) registry.Slot {
	s.count("dispatch_ci_class_total", 1, "own")
	item.Reason = "CI failed: " + strings.Join(run.FailedChecks, ", ")
	evidence := s.ciEvidence(ctx, in, run)
	_ = writeSlotFile(item.Worktree, "ci-failure.md", evidence)
	item = addInbox(item, fmt.Sprintf(
		"Fix CI. Run %d failed on %s. Failed checks: %s. Read `.dispatch/ci-failure.md` for the failed log excerpt.",
		run.RunID, short(run.SHA), strings.Join(run.FailedChecks, ", "),
	))
	return s.failKind(ctx, in, item, retry.KindCheckFailed, strings.Join(run.FailedChecks, ","), registry.NextAgent)
}

func short(sha string) string {
	if len(sha) > 10 {
		return sha[:10]
	}
	return sha
}

// observeCI reads the runs of one exact head and compares a failure with the
// run of its base commit.
func (s *Service) observeCI(ctx context.Context, in stepInput, item registry.Slot, head string) ciView {
	unknown := ciView{diagnosis: diagnose.DiagnosisUnknown}
	if !in.githubOK {
		return unknown
	}
	ci := in.layers.Process.CI
	candidate, err := in.client.Runs(ctx, head, ci.Workflow)
	if err != nil {
		return unknown
	}
	var view ciView
	if len(candidate) > 0 {
		candidate = candidate[:1]
		if candidate[0], err = readJobs(ctx, in.client, ci, candidate[0]); err != nil {
			return unknown
		}
		view.run = candidate[0]
	}
	if s.mayStillEnd(in.layers.Service, item, candidate) {
		view.waiting = true
		return view
	}
	var base []diagnose.Run
	if len(candidate) > 0 && candidate[0].Conclusion != "success" {
		// Publishing may have failed to read the base commit.
		if item.BaseSHA == "" {
			item.BaseSHA = mergeBase(ctx, s.Runner, s.readable(ctx, item), remoteBase(in.layers.Process.BaseBranch), head)
		}
		candidate[0].BaseSHA = item.BaseSHA
		if base, err = s.baseRuns(ctx, in, item.BaseSHA); err != nil || item.BaseSHA == "" {
			return unknown
		}
	}
	view.diagnosis = diagnose.Decide(diagnose.Input{
		GitHubOK: true, CandidateSHA: head, Workflow: ci.Workflow, Candidate: candidate, Base: base,
	})
	return view
}

func (s *Service) mayStillEnd(service config.Service, item registry.Slot, runs []diagnose.Run) bool {
	waited := s.now().Sub(item.CISince)
	if len(runs) == 0 {
		return waited < time.Duration(service.CIHoldMs)*time.Millisecond
	}
	return diagnose.Unfinished(runs[0]) && waited < time.Duration(service.CIWatchdogMs)*time.Millisecond
}

func (s *Service) baseRuns(ctx context.Context, in stepInput, sha string) ([]diagnose.Run, error) {
	ci := in.layers.Process.CI
	runs, err := in.client.Runs(ctx, sha, ci.Workflow)
	if err != nil {
		return nil, err
	}
	var ended []diagnose.Run
	for _, run := range runs {
		if diagnose.Unfinished(run) {
			continue
		}
		if run, err = readJobs(ctx, in.client, ci, run); err != nil {
			return nil, err
		}
		ended = append(ended, run)
	}
	return ended, nil
}

// readJobs replaces the result of the run with the result of the configured
// job, and records the failed checks and evidence of a lost runner.
func readJobs(ctx context.Context, client github.Client, ci config.CI, run diagnose.Run) (diagnose.Run, error) {
	if run.Conclusion == "startup_failure" {
		run.InfraEvidence = true
		return run, nil
	}
	jobs, err := client.Jobs(ctx, run.RunID)
	if err != nil {
		return run, err
	}
	lost := 0
	for _, job := range jobs {
		if job.Name == ci.Job && job.Conclusion != "" {
			run.Conclusion = job.Conclusion
		}
		if job.Conclusion == "failure" {
			run.FailedChecks = append(run.FailedChecks, job.Name)
		}
		if job.LostRunner {
			lost++
		}
	}
	run.InfraEvidence = lost > 0 && lost == len(run.FailedChecks)
	return run, nil
}

func (s *Service) ciEvidence(ctx context.Context, in stepInput, run diagnose.Run) string {
	text := fmt.Sprintf("Fix CI. Run %d failed on %s. Failed checks: %s.", run.RunID, short(run.SHA), strings.Join(run.FailedChecks, ", "))
	logs, err := in.client.FailedLogs(ctx, run.RunID)
	if err != nil || logs == "" {
		return text + "\nThe logs were not available. Read them with `gh run view " + registry.Key(run.RunID) + " --log-failed`."
	}
	return text + "\nEnd of the failed logs:\n" + tail(logs)
}

// retriggerCI starts the known run again, or the workflow when there is no
// run. When GitHub accepts neither, the next look still counts as a try.
func (s *Service) retriggerCI(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	item.Wait = retry.WaitCI
	item.CISince = s.now()
	workflow := in.layers.Process.CI.Workflow
	if item.CIRunID > 0 && in.client.Rerun(ctx, item.CIRunID) == nil {
		item.Reason = ""
		return item
	}
	if err := in.client.Dispatch(ctx, workflow, item.Branch); err != nil {
		s.writeLog(fmt.Sprintf("issue %d: CI was not started again: %v", item.Issue, err))
	}
	item.Reason = ""
	return item
}

// watchBase continues the task when the checks pass on the base branch.
func (s *Service) watchBase(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	if !in.githubOK || !in.layers.Process.CI.Enabled {
		return item
	}
	if number := s.marked[ingress.BrokenBase]; number != 0 && number != item.BaseIssue {
		s.comment(ctx, in, item.Issue, fmt.Sprintf("The broken base branch is described in #%d.", number))
		item.BaseIssue = number
	}
	run, ok := s.lastBaseRun(ctx, in)
	if !ok || run.Conclusion != "success" {
		return item
	}
	next, _ := s.updateFromBase(ctx, in, item)
	return next
}

// updateFromBase reports false when nothing changed, because GitHub did not
// take the push.
func (s *Service) updateFromBase(ctx context.Context, in stepInput, item registry.Slot) (registry.Slot, bool) {
	base := in.layers.Process.BaseBranch
	if err := s.begin(ctx, in.view, item.Issue, claims.OpPublish); err != nil {
		s.writeLog(fmt.Sprintf("issue %d: the branch is not updated: %v", item.Issue, err))
		return item, false
	}
	if _, err := git(ctx, s.Runner, item.Worktree, "merge", "--no-edit", "-m", fmt.Sprintf("#%d Merge %s", item.Issue, base), remoteBase(base)); err != nil {
		s.answered(item.Issue, claims.OpPublish, nil)
		item.Reason = "the update from the base branch conflicted"
		item = addInbox(item, "The update from "+base+" stopped with a conflict in this worktree. Resolve it, keep both changes, and finish the merge.")
		return s.failKind(ctx, in, item, retry.KindConflict, "conflict", registry.NextAgent), true
	}
	item.Stale = in.layers.Project.ProvisionCommand != ""
	head, err := pushBranch(ctx, s.Runner, item.Worktree, item.Branch, false)
	s.answered(item.Issue, claims.OpPublish, err)
	if err != nil {
		s.writeLog(fmt.Sprintf("issue %d: the updated branch was not pushed: %v", item.Issue, err))
		return item, false
	}
	item.HeadSHA = head
	item.BaseSHA = mergeBaseSHA(ctx, s.Runner, item.Worktree, remoteBase(base))
	item.Wait = retry.WaitCI
	item.CISince = s.now()
	item.Reason = ""
	return item, true
}
