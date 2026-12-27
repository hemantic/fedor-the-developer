package loop

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/claims"
	"github.com/hemantic/fedor-the-developer/internal/diagnose"
	"github.com/hemantic/fedor-the-developer/internal/landing"
	"github.com/hemantic/fedor-the-developer/internal/proc"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retain"
	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/internal/rules"
)

const (
	// queueJob is the place of the merge queue on the job board. Issues start
	// at 1.
	queueJob = 0
	// queueReruns is how often the queue starts missing or lost CI again.
	queueReruns = 2
)

func (s *Service) queueTree() string { return filepath.Join(s.Dir.Worktrees(), landing.Branch) }

// stepQueue moves the merge queue once. Merging and pushing run outside the
// tick, because the hooks of the repository may be slow.
func (s *Service) stepQueue(ctx context.Context, in stepInput, queue *landing.Queue, slots *registry.File) error {
	batch := queue.Batch
	if batch != nil {
		in.layers.Process = processFor(in.policy, batch.Policy, in.layers.Process)
	}
	switch {
	case batch == nil:
		s.buildBatch(in, queue, slots)
	case batch.State == landing.Testing:
		if err := s.testBatch(ctx, in, queue, slots); err != nil {
			return err
		}
	default:
		result, done := s.jobs.take(queueJob)
		if !done && s.jobs.busy(queueJob) {
			return nil
		}
		s.endQueueJob(ctx, in, queue, slots, result, done)
	}
	return landing.Save(s.Dir.Queue(), *queue)
}

// endQueueJob reads a finished job. A job lost with an earlier process leaves
// its batch open: the tasks find out by themselves whether they landed.
func (s *Service) endQueueJob(ctx context.Context, in stepInput, queue *landing.Queue, slots *registry.File, result jobResult, done bool) {
	switch {
	case !done:
		queue.Batch = nil
	case queue.Batch.State == landing.Building:
		s.endBuild(ctx, in, queue, slots, result)
	default:
		s.endPush(ctx, in, queue, slots, result)
	}
	s.wakeUp()
}

// waiting lists the tasks of the queue in the order of their requests. They
// share the process version of the first one.
func waitingToLand(in stepInput, slots *registry.File) []registry.Slot {
	var out []registry.Slot
	for _, item := range slots.Slots {
		process := processFor(in.policy, item.Policy, in.layers.Process)
		if item.Wait == retry.WaitLanding && item.MergeSent.IsZero() && process.Landing.Method == "queue" {
			out = append(out, item)
		}
	}
	slices.SortFunc(out, byRequest)
	return slices.DeleteFunc(out, func(item registry.Slot) bool { return item.Policy != out[0].Policy })
}

func (s *Service) buildBatch(in stepInput, queue *landing.Queue, slots *registry.File) {
	waiting := waitingToLand(in, slots)
	if len(waiting) == 0 {
		queue.Progress()
		return
	}
	in.layers.Process = processFor(in.policy, waiting[0].Policy, in.layers.Process)
	base, err := git(s.jobCtx, s.Runner, s.Checkout, "rev-parse", remoteBase(in.layers.Process.BaseBranch))
	if err != nil {
		return
	}
	issues := make([]int, len(waiting))
	for i, item := range waiting {
		issues[i] = item.Issue
	}
	batch := &landing.Batch{State: landing.Building, Base: base, Policy: waiting[0].Policy}
	for _, issue := range queue.Pick(issues, base) {
		item := slots.Slots[registry.Key(issue)]
		batch.Members = append(batch.Members, landing.Member{Issue: issue, PR: item.PR, Head: item.HeadSHA, Branch: item.Branch, Generation: item.Generation})
	}
	members := batch.Members
	report, err := rules.Load(s.Dir.BranchRules())
	if err != nil {
		s.writeLog(err.Error())
		return
	}
	queue.Batch = batch
	s.jobs.start(queueJob, func() jobResult { return s.buildCandidate(s.jobCtx, in, base, members, report.On("linearHistory")) }, s.wakeUp)
}

// buildCandidate joins the exact heads on the base commit and pushes the
// result for CI. A task that conflicts is left out.
func (s *Service) buildCandidate(ctx context.Context, in stepInput, base string, members []landing.Member, linear bool) jobResult {
	tree := s.queueTree()
	if err := s.detachedTree(ctx, tree, base); err != nil {
		return jobResult{err: err}
	}
	var out jobResult
	for _, member := range members {
		_ = fetchBranch(ctx, s.Runner, s.Checkout, member.Branch)
		if s.joinMember(ctx, tree, member, linear) == nil {
			out.members = append(out.members, member)
			continue
		}
		if _, err := git(ctx, s.Runner, tree, "reset", "--hard"); err != nil {
			return jobResult{err: err}
		}
		if _, err := git(ctx, s.Runner, tree, "merge-tree", "--write-tree", base, member.Head); err != nil {
			out.conflicts = append(out.conflicts, member.Issue)
		}
	}
	if len(out.members) == 0 {
		return out
	}
	out.head = headSHA(ctx, s.Runner, tree)
	out.output, out.err = s.pushQueue(ctx, in, "--force", "HEAD:refs/heads/"+landing.Branch)
	return out
}

func (s *Service) joinMember(ctx context.Context, tree string, member landing.Member, linear bool) error {
	subject := fmt.Sprintf("#%d Merge pull request %d", member.Issue, member.PR)
	if !linear {
		_, err := git(ctx, s.Runner, tree, "merge", "--no-ff", "--no-verify", "-m", subject, member.Head)
		return err
	}
	if _, err := git(ctx, s.Runner, tree, "merge", "--squash", member.Head); err != nil {
		return err
	}
	_, err := git(ctx, s.Runner, tree, "commit", "--no-verify", "--allow-empty", "-m", subject)
	return err
}

// pushQueue pushes from the queue's worktree with the variables that the
// repository names, and nothing else.
func (s *Service) pushQueue(ctx context.Context, in stepInput, args ...string) (string, error) {
	command := append(pushEnvironment(in.layers.Process), "git", "push")
	command = append(command, args[:len(args)-1]...)
	command = append(command, "origin", args[len(args)-1])
	result, err := s.Runner.Run(ctx, s.queueTree(), "env", command...)
	return tail(proc.Combined(result)), err
}

// detachedTree makes a clean worktree at one commit, on no branch.
func (s *Service) detachedTree(ctx context.Context, path, commit string) error {
	if proc.DirExists(path) {
		if s.damaged(ctx, path) {
			if _, err := retain.MoveAside(path, filepath.Join(s.Dir.History(), "damaged")); err != nil {
				return err
			}
		} else {
			if _, err := git(ctx, s.Runner, path, "checkout", "--force", "--detach", commit); err != nil {
				return err
			}
			_, err := git(ctx, s.Runner, path, "clean", "-fdq")
			return err
		}
	}
	_, _ = git(ctx, s.Runner, s.Checkout, "worktree", "prune")
	_, err := git(ctx, s.Runner, s.Checkout, "worktree", "add", "--detach", path, commit)
	return err
}

func (s *Service) endBuild(ctx context.Context, in stepInput, queue *landing.Queue, slots *registry.File, result jobResult) {
	for _, issue := range result.conflicts {
		key := registry.Key(issue)
		if item, ok := slots.Slots[key]; ok && item.Wait == retry.WaitLanding {
			slots.Slots[key] = s.refreshHead(ctx, in, item)
		}
	}
	batch := queue.Batch
	switch {
	case result.err != nil:
		s.endBrokenBuild(ctx, in, queue, slots, result)
	case len(result.members) == 0:
		queue.Batch = nil
	default:
		queue.Broken = 0
		batch.Members, batch.Candidate = result.members, result.head
		batch.State, batch.Since = landing.Testing, s.now()
		s.writeLog(fmt.Sprintf("merge queue: %s joins issues %v on %s", short(batch.Candidate), batch.Issues(), short(batch.Base)))
	}
}

func (s *Service) endBrokenBuild(ctx context.Context, in stepInput, queue *landing.Queue, slots *registry.File, result jobResult) {
	queue.Broken++
	s.writeLog("merge queue: no candidate was made: " + result.err.Error())
	if queue.Broken < landTries && landing.ReadPush(result.output) != landing.Refused {
		queue.Batch = nil
		return
	}
	s.dissolve(ctx, in, queue, slots, "Fedor could not push the candidate to `"+landing.Branch+"`.", codeBlock(result.output+"\n"+result.err.Error()))
}

func codeBlock(text string) string { return "```\n" + strings.TrimSpace(text) + "\n```" }

// membersStand reports whether every task of the batch still waits with the
// tested head.
func membersStand(batch *landing.Batch, slots *registry.File) bool {
	return !slices.ContainsFunc(batch.Members, func(member landing.Member) bool {
		item, ok := slots.Slots[registry.Key(member.Issue)]
		return !ok || item.Wait != retry.WaitLanding || item.HeadSHA != member.Head || item.Generation != member.Generation
	})
}

// testBatch reads the checks of the candidate.
func (s *Service) testBatch(ctx context.Context, in stepInput, queue *landing.Queue, slots *registry.File) error {
	batch := queue.Batch
	base, err := git(ctx, s.Runner, s.Checkout, "rev-parse", remoteBase(in.layers.Process.BaseBranch))
	if err != nil {
		return nil
	}
	if base != batch.Base || !membersStand(batch, slots) {
		s.writeLog("merge queue: the base branch or a task changed, so the batch is built again")
		queue.Batch = nil
		s.wakeUp()
		return nil
	}
	probe := registry.Slot{HeadSHA: batch.Candidate, BaseSHA: batch.Base, CISince: batch.Since, Worktree: s.queueTree()}
	view := s.observeCI(ctx, in, probe, batch.Candidate)
	if view.waiting {
		return nil
	}
	batch.RunID = max(batch.RunID, view.run.RunID)
	switch view.diagnosis {
	case diagnose.DiagnosisUnknown:
	case diagnose.DiagnosisGreen:
		return s.batchPassed(ctx, in, queue, slots)
	case diagnose.DiagnosisCandidate:
		s.batchFailed(ctx, in, queue, slots, view.run)
	case diagnose.DiagnosisBaseBroken:
		s.releaseBatch(ctx, in, queue, slots, "The checks of `"+in.layers.Process.BaseBranch+"` fail: "+strings.Join(view.run.FailedChecks, ", ")+". The merge goes on when they pass there.")
	case diagnose.DiagnosisUnresolved:
		if len(batch.Members) > 1 {
			s.batchFailed(ctx, in, queue, slots, view.run)
			return nil
		}
		s.retryBatch(ctx, in, queue, slots, fmt.Sprintf("CI run %d of `%s` failed, and `%s` has no run of the same commit to compare it with.", view.run.RunID, landing.Branch, in.layers.Process.BaseBranch))
	case diagnose.DiagnosisInfra:
		s.retryBatch(ctx, in, queue, slots, fmt.Sprintf("CI lost its runner while it checked `%s` in run %d.", landing.Branch, view.run.RunID))
	case diagnose.DiagnosisMissing:
		s.retryBatch(ctx, in, queue, slots, "CI did not finish on the branch `"+landing.Branch+"`. Check that the workflow `"+in.layers.Process.CI.Workflow+"` runs on pushes to this branch.")
	}
	return nil
}

// retryBatch starts CI again a few times. After that a person looks at it, and
// the queue goes on with other tasks.
func (s *Service) retryBatch(ctx context.Context, in stepInput, queue *landing.Queue, slots *registry.File, problem string) {
	batch := queue.Batch
	if batch.Tries >= queueReruns {
		s.dissolve(ctx, in, queue, slots, "The merge queue stopped.", problem)
		return
	}
	batch.Tries++
	batch.Since = s.now()
	if batch.RunID > 0 && in.client.Rerun(ctx, batch.RunID) == nil {
		return
	}
	if err := in.client.Dispatch(ctx, in.layers.Process.CI.Workflow, landing.Branch); err != nil {
		s.writeLog("merge queue: CI was not started again: " + err.Error())
	}
}

// batchFailed returns a task only when it failed alone. A larger batch is
// taken apart on the same base.
func (s *Service) batchFailed(ctx context.Context, in stepInput, queue *landing.Queue, slots *registry.File, run diagnose.Run) {
	batch := queue.Batch
	queue.Batch = nil
	s.wakeUp()
	if issues := batch.Issues(); len(issues) > 1 {
		s.writeLog(fmt.Sprintf("merge queue: run %d failed for issues %v, so its parts are checked", run.RunID, issues))
		if !queue.Split(issues, batch.Base) {
			queue.Batch = batch
			s.dissolve(ctx, in, queue, slots, "The merge queue stopped.", fmt.Sprintf("Batches failed %d times in a row, and the parts gave no stable answer. The last failed run is %d.", landing.Rounds, run.RunID))
		}
		return
	}
	queue.Progress()
	key := registry.Key(batch.Members[0].Issue)
	slots.Slots[key] = s.queueFailed(ctx, in, slots.Slots[key], strings.Join(run.FailedChecks, ", "), s.ciEvidence(ctx, in, run))
}

// queueFailed gives a change back to its agent, and after a few times to a
// person.
func (s *Service) queueFailed(ctx context.Context, in stepInput, item registry.Slot, checks, evidence string) registry.Slot {
	if item.Holder != "" {
		return giveBack(item, claims.ReturnFailed, checks, evidence)
	}
	if item.Update {
		return s.updateStopped(ctx, in, item, "The update failed in the merge queue: "+checks, evidence)
	}
	item.QueueFails++
	if item.QueueFails >= landTries {
		item.QueueFails = 0
		return s.landStopped(ctx, in, item, fmt.Sprintf("The change failed in the merge queue %d times", landTries), evidence)
	}
	item = enterPhase(in, item, phaseImplement)
	item.Reason = "the merge queue failed: " + checks
	item = addInbox(item, "The change passes alone and fails together with the current `"+in.layers.Process.BaseBranch+"`. Merge the base branch first.\n"+evidence)
	return s.failKind(ctx, in, item, retry.KindCheckFailed, checks, registry.NextAgent)
}

// batchPassed pushes the exact candidate, unless the queue still looks for the
// cause of an earlier failure.
func (s *Service) batchPassed(ctx context.Context, in stepInput, queue *landing.Queue, slots *registry.File) error {
	batch := queue.Batch
	missing, err := s.missingChecks(ctx, in, batch.Candidate)
	if err != nil {
		return nil
	}
	if len(missing) > 0 {
		if s.now().Sub(batch.Since) >= time.Duration(in.layers.Service.CIWatchdogMs)*time.Millisecond {
			s.dissolve(ctx, in, queue, slots, "The merge queue stopped.", "These required checks did not pass on the branch `"+landing.Branch+"`: "+strings.Join(missing, ", ")+". Check that they run on pushes to it.")
		}
		return nil
	}
	push, interaction := queue.Passed(batch.Issues())
	if !push {
		queue.Batch = nil
		s.wakeUp()
		s.reportInteraction(ctx, in, queue, slots, interaction)
		return nil
	}
	return s.pushCandidate(ctx, in, queue, slots)
}

func (s *Service) reportInteraction(ctx context.Context, in stepInput, queue *landing.Queue, slots *registry.File, issues []int) {
	if len(issues) == 0 {
		return
	}
	text := fmt.Sprintf("The changes of the issues %s pass the checks in parts and fail together. Fedor merges %s first and checks the rest on the new `%s`.", numbers(issues), numbers(queue.First), in.layers.Process.BaseBranch)
	s.writeLog("merge queue: " + text)
	for _, issue := range issues {
		if _, ok := slots.Slots[registry.Key(issue)]; ok {
			s.comment(ctx, in, issue, text)
		}
	}
}

func numbers(issues []int) string {
	var out []string
	for _, issue := range issues {
		out = append(out, "#"+registry.Key(issue))
	}
	return strings.Join(out, ", ")
}

// pushCandidate checks every task once more, and then moves the base branch to
// the tested commit. The push is refused when the base moved meanwhile.
func (s *Service) pushCandidate(ctx context.Context, in stepInput, queue *landing.Queue, slots *registry.File) error {
	batch := queue.Batch
	for _, issue := range batch.Issues() {
		key := registry.Key(issue)
		item, ok := s.admit(ctx, in, slots.Slots[key])
		slots.Slots[key] = item
		if ok {
			continue
		}
		if item.Wait != retry.WaitLanding {
			queue.Batch = nil
			s.wakeUp()
		}
		return nil
	}
	if err := s.reserve(ctx, in, slots, batch.Issues(), batch.Candidate); err != nil {
		s.writeLog("merge queue: nothing is pushed: " + err.Error())
		queue.Batch = nil
		s.wakeUp()
		return nil
	}
	for _, issue := range batch.Issues() {
		key := registry.Key(issue)
		item := slots.Slots[key]
		item.MergeSent, item.Candidate = s.now(), batch.Candidate
		item.Reason = "is being merged as " + short(batch.Candidate)
		slots.Slots[key] = item
	}
	if err := s.saveState(*slots, *in.retries); err != nil {
		return err
	}
	batch.State = landing.Pushing
	refs := batch.Candidate + ":refs/heads/" + in.layers.Process.BaseBranch
	s.jobs.start(queueJob, func() jobResult {
		output, err := s.pushQueue(s.jobCtx, in, refs)
		return jobResult{output: output, err: err}
	}, s.wakeUp)
	return nil
}

func (s *Service) endPush(ctx context.Context, in stepInput, queue *landing.Queue, slots *registry.File, result jobResult) {
	batch := queue.Batch
	answer := landing.Done
	if result.err != nil {
		answer = landing.ReadPush(result.output)
		s.writeLog("merge queue: the push of " + short(batch.Candidate) + " failed: " + result.output)
	}
	s.settleLand(ctx, in, batch.Issues(), s.me(), answer)
	switch answer {
	case landing.Done:
		queue.Batch = nil
		queue.Progress()
		s.writeLog(fmt.Sprintf("merge queue: %s is in %s with issues %v", short(batch.Candidate), in.layers.Process.BaseBranch, batch.Issues()))
	case landing.Moved:
		s.forgetPush(batch, slots)
		queue.Batch = nil
	case landing.Refused:
		s.forgetPush(batch, slots)
		s.dissolve(ctx, in, queue, slots, "The push to `"+in.layers.Process.BaseBranch+"` was refused.", codeBlock(result.output)+"\n\nThe text above names the rule or the hook. Run `fedor tune check`. When GitHub accepts no direct push, set `landing.method` to `pull-request`. When a hook of the repository needs a variable, name it in `SDLC.md` and `baseBranchRules.pushEnvironment`.")
	case landing.Uncertain:
		// The tasks read GitHub and the base branch before anything else.
		queue.Batch = nil
	}
}

func (s *Service) forgetPush(batch *landing.Batch, slots *registry.File) {
	s.eachMember(batch, slots, func(item registry.Slot) registry.Slot {
		item.MergeSent, item.Candidate = time.Time{}, ""
		return item
	})
}

func (s *Service) eachMember(batch *landing.Batch, slots *registry.File, change func(registry.Slot) registry.Slot) {
	for _, issue := range batch.Issues() {
		key := registry.Key(issue)
		if item, ok := slots.Slots[key]; ok && item.Wait == retry.WaitLanding {
			slots.Slots[key] = change(item)
		}
	}
}

// releaseBatch sends the tasks back to wait for a condition that ends by
// itself.
func (s *Service) releaseBatch(ctx context.Context, in stepInput, queue *landing.Queue, slots *registry.File, reason string) {
	s.eachMember(queue.Batch, slots, func(item registry.Slot) registry.Slot { return s.landWaits(ctx, in, item, reason) })
	queue.Batch = nil
	queue.Progress()
}

// dissolve ends a batch that the queue cannot repair, and asks a person.
func (s *Service) dissolve(ctx context.Context, in stepInput, queue *landing.Queue, slots *registry.File, title, detail string) {
	s.eachMember(queue.Batch, slots, func(item registry.Slot) registry.Slot {
		return s.landStopped(ctx, in, item, strings.TrimSuffix(title, "."), detail)
	})
	queue.Batch = nil
	queue.Progress()
}
