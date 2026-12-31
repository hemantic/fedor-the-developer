package loop

import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/harness"
	"github.com/hemantic/fedor-the-developer/internal/proc"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/internal/safety"
)

const outputLimit = 4000

// publish saves the work of one run and opens or updates the pull request. It
// runs outside the tick. Failed project checks do not lose work: the diff is
// published as a draft.
func (s *Service) publish(ctx context.Context, in stepInput, item registry.Slot) jobResult {
	result := jobResult{outcome: harness.ReadOutcome(item.Worktree)}
	finished := safety.MarksFinished(result.outcome)
	if finished {
		result.command, result.output = s.projectChecks(ctx, in, item)
		finished = result.command == ""
	}
	if !finished {
		if err := commitAll(ctx, s.Runner, item.Worktree, safety.CommitSubject(item.Issue, safety.UnfinishedSubject), false); err != nil {
			result.err = err
			return result
		}
	}
	base := remoteBase(in.layers.Process.BaseBranch)
	result.hasDiff = hasDiff(ctx, s.Runner, item.Worktree, base)
	result.head = headSHA(ctx, s.Runner, item.Worktree)
	result.base = mergeBaseSHA(ctx, s.Runner, item.Worktree, base)
	result.err = s.publishPull(ctx, in, item, finished, &result)
	return result
}

// projectChecks runs the repository's format and publication commands and the
// commit with its hooks. It returns the command that failed and its output.
func (s *Service) projectChecks(ctx context.Context, in stepInput, item registry.Slot) (string, string) {
	project := in.layers.Project
	service := in.layers.Service
	limit := time.Duration(service.RunTimeoutMin) * time.Minute
	steps := []struct {
		command string
		limit   time.Duration
	}{
		{project.FormatCommand, time.Duration(service.FormatTimeoutMs) * time.Millisecond},
		{project.PrepushCommand, limit},
	}
	for _, step := range steps {
		if output, err := s.shell(ctx, item.Worktree, step.command, step.limit); err != nil {
			return step.command, output
		}
	}
	if err := commitAll(ctx, s.Runner, item.Worktree, safety.CommitSubject(item.Issue, item.Stored.Title), true); err != nil {
		return "git commit", err.Error()
	}
	return "", ""
}

// shell runs one command that the repository named. An empty command is no
// step.
func (s *Service) shell(ctx context.Context, dir, command string, limit time.Duration) (string, error) {
	if strings.TrimSpace(command) == "" {
		return "", nil
	}
	if limit > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, limit)
		defer cancel()
	}
	result, err := s.Runner.Run(ctx, dir, "sh", "-c", command)
	if err == nil {
		return "", nil
	}
	if ctx.Err() != nil {
		return "the command ran longer than the limit\n" + tail(proc.Combined(result)), err
	}
	return tail(proc.Combined(result)), err
}

func tail(text string) string {
	text = strings.TrimSpace(text)
	if len(text) > outputLimit {
		return text[len(text)-outputLimit:]
	}
	return text
}

func (s *Service) publishPull(ctx context.Context, in stepInput, item registry.Slot, finished bool, result *jobResult) error {
	pulls, err := s.pullsOf(ctx, in, item)
	if err != nil {
		return err
	}
	current, exists := safety.CurrentPull(pulls, item.Attempt)
	result.pull = current
	var existing *safety.Pull
	if exists {
		existing = &current
	}
	var outcome *safety.Outcome
	if finished {
		outcome = &safety.Outcome{Status: "done", Valid: true}
	}
	kind := safety.PlanPublish(safety.PublishInput{
		HasDiff: result.hasDiff, Outcome: outcome, Existing: existing, DraftOK: true, GitHubOK: true, PushOK: true,
	})
	switch kind {
	case safety.PublishDraft, safety.PublishReady:
		return s.pushAndPR(ctx, in, item, kind == safety.PublishDraft, result)
	case safety.PublishNone, safety.PublishKeepWorktree, safety.PublishSaveBranch:
	}
	return nil
}

func attemptBranches(item registry.Slot) []string {
	var branches []string
	for n := 1; n < item.Attempt; n++ {
		branches = append(branches, safety.BranchName(item.Issue, item.Slug, n))
	}
	return append(branches, item.Branch)
}

func (s *Service) pushAndPR(ctx context.Context, in stepInput, item registry.Slot, draft bool, result *jobResult) error {
	existing := result.pull
	if existing.Open && !existing.Draft && draft {
		if err := in.client.SetDraft(ctx, existing.Number); err != nil {
			result.savedBranch = item.Branch + "-saved"
			return pushTo(ctx, s.Runner, item.Worktree, result.savedBranch)
		}
		result.pull.Draft, result.drafted = true, true
	}
	head, err := pushBranch(ctx, s.Runner, item.Worktree, item.Branch, draft)
	if err != nil {
		return err
	}
	result.head = head
	if existing.Open {
		return nil
	}
	// A finished change stays a draft until its checks and its review pass.
	process := in.layers.Process
	draft = draft || process.CI.Enabled || process.Review.Enabled
	body := "Fixes #" + registry.Key(item.Issue)
	if result.outcome != nil && result.outcome.Summary != "" {
		body += "\n\n" + result.outcome.Summary
	}
	number, err := in.client.CreatePR(ctx, item.Stored.Title, body, item.Branch, in.layers.Process.BaseBranch, draft)
	result.pull = safety.Pull{Number: number, Attempt: item.Attempt, Head: head, Draft: draft, Open: err == nil}
	return err
}

func (s *Service) applyPublish(ctx context.Context, in stepInput, item registry.Slot, result jobResult) registry.Slot {
	s.count("dispatch_publish_total", 1, publishResult(in.layers, result))
	if result.err != nil {
		item.Reason = "publishing failed: " + result.err.Error()
		return s.failKind(ctx, in, item, retry.KindPrepush, "publish", registry.NextPublish)
	}
	item = s.recordPublish(item, result)
	if result.command != "" {
		item.Reason = "`" + result.command + "` failed"
		_ = writeSlotFile(item.Worktree, "prepush-failure.md", "Local prepush failed. Command: "+result.command+"\n"+result.output)
		item = addInbox(item, "Local prepush failed. Read `.dispatch/prepush-failure.md` for the command output.")
		return s.failKind(ctx, in, item, retry.KindPrepush, result.command, registry.NextAgent)
	}
	if result.outcome == nil || !result.outcome.Valid {
		if item.Reason == "" {
			item.Reason = "the session ended without a result"
		}
		item = addInbox(item, "The previous session stopped: "+item.Reason+". Its changes are in this worktree. Continue from them.")
		return s.failKind(ctx, in, item, retry.KindAgentRun, item.Reason, registry.NextAgent)
	}
	item.Side = ""
	if result.outcome.Status != "done" {
		return s.askAgentQuestion(ctx, in, item, result.outcome)
	}
	if !result.hasDiff {
		return s.askPerson(ctx, in, item, in.layers.Process.Labels.NeedsInput, "The agent finished without a change", result.outcome.Summary)
	}
	return s.afterPublished(ctx, in, item)
}

func (s *Service) recordPublish(item registry.Slot, result jobResult) registry.Slot {
	item.HeadSHA, item.BaseSHA = result.head, result.base
	item.SavedBranch = result.savedBranch
	if result.pull.Open {
		item.PR = result.pull.Number
		// A draft that its author made stays one until the author decides.
		item.Draft = result.pull.Draft && (!item.Taken || item.Draft || result.drafted)
		s.pulls[item.PR] = item.Issue
	}
	return item
}

func (s *Service) afterPublished(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	if item.Inbox != "" {
		return s.launch(ctx, in, item)
	}
	if in.halt.Halted {
		// The finished work is on GitHub. The next phase starts when the
		// configured labels are back.
		item.Wait, item.Problem, item.Next = retry.WaitRetry, "", registry.NextPublish
		item.Reason = "a configured label is missing"
		return item
	}
	if in.layers.Process.CI.Enabled {
		item.Wait = retry.WaitCI
		item.CISince = s.now()
		return item
	}
	return s.afterChecks(ctx, in, item)
}

// readyForReview makes the pull request ready and leaves it to people. When
// GitHub does not answer, the next tick tries again.
func (s *Service) readyForReview(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	if item.Draft {
		view, err := in.client.PullState(ctx, item.PR)
		if err != nil {
			return s.readyLater(item)
		}
		if view.Head != item.HeadSHA {
			return s.adoptHead(in, item, view.Head)
		}
		if view.Draft && in.client.MarkReady(ctx, item.PR) != nil {
			return s.readyLater(item)
		}
		item.Draft = false
	}
	in.retries.Tasks[registry.Key(item.Issue)] = retry.ChecksGreen(taskOf(in, item.Issue))
	item.Phase = phaseReview
	item.Wait = retry.WaitPerson
	item.Reason = "the pull request is ready for review"
	return s.setPhaseLabel(ctx, in, item, in.layers.Process.Labels.Review)
}

// readyLater keeps a checked head in a state that comes back here.
func (s *Service) readyLater(item registry.Slot) registry.Slot {
	if item.Wait != retry.WaitCI {
		item.Phase = phaseImplement
		item.Wait = retry.WaitCI
		item.CISince = s.now()
	}
	return item
}

func addInbox(item registry.Slot, text string) registry.Slot {
	if item.Inbox != "" {
		text = item.Inbox + "\n\n" + text
	}
	item.Inbox = text
	return item
}

// provision makes the worktree and runs the repository's preparation command.
func (s *Service) provision(ctx context.Context, in stepInput, item registry.Slot) jobResult {
	base := remoteBase(in.layers.Process.BaseBranch)
	if _, err := os.Stat(item.Worktree); err != nil {
		start := base
		if item.Taken {
			_ = fetchBranch(ctx, s.Runner, s.Checkout, item.Branch)
			start = remoteBase(item.Branch)
		}
		if err := addWorktree(ctx, s.Runner, s.Checkout, item.Worktree, localBranch(item), start); err != nil {
			return jobResult{command: "git worktree add", output: err.Error(), err: err}
		}
	}
	if err := harness.Prepare(item.Worktree); err != nil {
		return jobResult{command: "worktree", output: err.Error(), err: err}
	}
	command := in.layers.Project.ProvisionCommand
	limit := time.Duration(in.layers.Service.RunTimeoutMin) * time.Minute
	if output, err := s.shell(ctx, item.Worktree, command, limit); err != nil {
		return jobResult{command: command, output: output, err: err}
	}
	return jobResult{base: mergeBaseSHA(ctx, s.Runner, item.Worktree, base)}
}

func (s *Service) applyProvision(ctx context.Context, in stepInput, item registry.Slot, result jobResult) registry.Slot {
	if result.err != nil {
		item.Reason = "`" + result.command + "` failed\n\n```\n" + result.output + "\n```"
		return s.failKind(ctx, in, item, retry.KindProvision, result.command, registry.NextProvision)
	}
	item.Provisioned, item.Stale = true, false
	item.BaseSHA = result.base
	writeOwner(item)
	if item.Wait != retry.WaitRunning {
		// The task came from another instance and still waits.
		return item
	}
	item.Reason = ""
	if item.Taken && item.Inbox == "" && len(item.Sessions) == 0 {
		return s.checkTaken(ctx, in, item)
	}
	return s.launch(ctx, in, item)
}
