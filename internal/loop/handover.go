package loop

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/hemantic/fedor-the-developer/internal/claims"
	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/github"
	"github.com/hemantic/fedor-the-developer/internal/landing"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retain"
	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/internal/safety"
	"github.com/hemantic/fedor-the-developer/internal/sdlc"
	"github.com/hemantic/fedor-the-developer/internal/slot"
)

const transferCommand = "/transfer"

func isTransfer(body string) bool {
	fields := strings.Fields(body)
	return len(fields) > 0 && fields[0] == transferCommand
}

// readTransfers applies the transfer commands of writers. It leaves every
// other comment for the owner of the task.
func (s *Service) readTransfers(ctx context.Context, in stepInput, issue, after int) {
	comments, err := in.client.Comments(ctx, issue)
	if err != nil {
		return
	}
	for _, comment := range comments {
		if comment.ID <= max(after, in.view.Claims[issue].Command) || !isTransfer(comment.Body) || strings.Contains(comment.Body, safety.AgentMarker) {
			continue
		}
		switch s.writer(ctx, in, comment.Author) {
		case safety.VerdictWait:
			return
		case safety.VerdictIgnore:
		case safety.VerdictApply:
			if !s.transfer(ctx, in, issue, comment) {
				return
			}
		}
	}
}

// transfer registers one command on the claim, and answers it once. It
// reports false when the command was not recorded.
func (s *Service) transfer(ctx context.Context, in stepInput, issue int, comment github.Comment) bool {
	if in.view == nil {
		return false
	}
	to := ""
	if fields := strings.Fields(comment.Body); len(fields) > 1 {
		to = strings.Trim(fields[1], "`")
	}
	answer := ""
	err := s.claims.Update(ctx, in.view, []int{issue}, func(_ int, claim *claims.Claim) error {
		answer = ""
		if claim.Ended || comment.ID <= claim.Command {
			return claims.ErrSkip
		}
		claim.Command = comment.ID
		claim.Handover, answer = s.decideTransfer(in.view, *claim, to)
		return nil
	})
	if err != nil {
		s.writeLog(fmt.Sprintf("issue %d: the transfer was not recorded: %v", issue, err))
		return false
	}
	if answer != "" {
		s.comment(ctx, in.plain(), issue, answer)
		s.wakeUp()
	}
	return true
}

func (s *Service) decideTransfer(view *claims.View, claim claims.Claim, to string) (*claims.Handover, string) {
	now := claim.Handover
	_, known := view.Instances[to]
	switch {
	case !known:
		return now, fmt.Sprintf("There is no instance `%s`, so the task stays with `%s`. The instances are: %s.", to, claim.Owner, instanceNames(view))
	case to == claim.Owner && now == nil:
		return nil, "The instance `" + to + "` already owns this task."
	case to == claim.Owner:
		return nil, "The transfer to `" + now.To + "` is cancelled. The task stays with `" + to + "`."
	case now != nil && now.To != to:
		return now, fmt.Sprintf("The task is already on its way to `%s`. To cancel that, comment `%s %s`.", now.To, transferCommand, claim.Owner)
	case now != nil:
		return &claims.Handover{To: to, Force: true}, "The transfer to `" + to + "` no longer waits for the answers to earlier changes."
	}
	next := &claims.Handover{To: to}
	switch {
	case view.Silent(to, s.now()):
		return next, "The task goes to `" + to + "` as soon as that instance runs again. Until then nobody works on it."
	case !view.Silent(claim.Owner, s.now()):
		return next, fmt.Sprintf("The task goes to `%s`. `%s` stops its work first.", to, claim.Owner)
	case !claim.Settled():
		return next, unansweredText(claim, to)
	default:
		return next, "The task goes to `" + to + "`, which continues from the last published work."
	}
}

func unansweredText(claim claims.Claim, to string) string {
	return fmt.Sprintf("The transfer to `%s` waits. `%s` sent a change (%s) and got no answer, so the change may still take effect. When `%s` is gone for good, comment `%s %s` once more.",
		to, claim.Owner, claim.Ops[0].Kind, claim.Owner, transferCommand, to)
}

// tell writes one reason to the claim and to the ticket, once.
func (s *Service) tell(ctx context.Context, in stepInput, issue int, problem string) {
	if in.view.Claims[issue].Problem == problem {
		return
	}
	err := s.claims.Update(ctx, in.view, []int{issue}, func(_ int, claim *claims.Claim) error {
		claim.Problem = problem
		return nil
	})
	if err == nil {
		s.comment(ctx, in.plain(), issue, problem)
	}
}

// yield stops the work on a task that goes to another instance, and commits
// the transfer when nothing of this instance can still change the task.
func (s *Service) yield(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	issue, err := in.client.Issue(ctx, item.Issue)
	if err != nil {
		return item
	}
	if issue.State == "closed" || item.Closed {
		s.dropHandover(ctx, in, item.Issue)
		item.Closed = true
		s.wakeUp()
		return item
	}
	s.readTransfers(ctx, in, item.Issue, 0)
	claim := in.view.Claims[item.Issue]
	if claim.Handover == nil || slot.ChatKeepsTask(item.Owner) || s.jobs.runs(item.Issue) {
		return item
	}
	if result, ok := s.jobs.take(item.Issue); ok {
		item = s.recordJob(in, item, result)
	} else if item.Job == registry.JobPublish {
		// A restart cut the job off. Its session has ended, so the agent of the
		// next owner looks at the work again.
		item.Job = registry.JobNone
	}
	if session := s.sessionOf(item); session != nil {
		if err := stopSession(session); err != nil {
			s.writeLog(err.Error())
			return item
		}
		item = s.dropSession(item)
	}
	if in.view.Silent(claim.Handover.To, s.now()) {
		return item
	}
	s.reconcileOps(ctx, in, item)
	task := checkpoint(in, item)
	if after := in.view.Claims[item.Issue]; after.Settled() || after.Handover != nil && after.Handover.Force {
		task.Unsent = s.saveUnsent(ctx, in, item)
	}
	s.commitHandover(ctx, in, item.Issue, task)
	return item
}

// saveUnsent sends what the branch on GitHub does not have to a branch of its
// own, so that the next owner can read it from the start.
func (s *Service) saveUnsent(ctx context.Context, in stepInput, item registry.Slot) string {
	if _, err := os.Stat(item.Worktree); err != nil {
		return ""
	}
	request := s.rescueRequest(ctx, in, item)
	pushed, err := retain.Save(ctx, request)
	if err != nil {
		// It is tried again when the worktree is removed.
		s.writeLog(fmt.Sprintf("issue %d: the unsent work was not sent yet: %v", item.Issue, err))
	}
	if !pushed {
		return ""
	}
	return request.PushTo
}

// recordJob keeps the result of a job without starting the next step.
func (s *Service) recordJob(in stepInput, item registry.Slot, result jobResult) registry.Slot {
	job := item.Job
	item.Job = registry.JobNone
	if job != registry.JobPublish {
		return item
	}
	s.answered(item.Issue, claims.OpPublish, result.err)
	if result.err != nil {
		return item
	}
	item = s.recordPublish(item, result)
	if result.command == "" && result.hasDiff && safety.MarksFinished(result.outcome) && in.layers.Process.CI.Enabled {
		item.Wait, item.CISince = retry.WaitCI, s.now()
	}
	return item
}

// reconcileOps looks for the result of every write without an answer. The
// owner runs, so it can repeat the harmless ones.
func (s *Service) reconcileOps(ctx context.Context, in stepInput, item registry.Slot) {
	for _, op := range in.view.Claims[item.Issue].Ops {
		if _, sent := s.sent[sentKey{item.Issue, op.Kind}]; sent && op.By == s.me() && op.Kind != claims.OpLand {
			continue
		}
		switch op.Kind {
		case claims.OpLabels:
			if !in.noLabels {
				_ = in.client.AddLabel(ctx, item.Issue, in.layers.Process.Labels.Claimed)
			}
		case claims.OpPublish, claims.OpCleanup:
			if head, err := s.remoteHead(ctx, item.Branch); err == nil && head != "" && head == headSHA(ctx, s.Runner, item.Worktree) {
				s.answered(item.Issue, op.Kind, nil)
			}
		case claims.OpLand:
			if s.cannotLand(ctx, in, item, op) {
				s.settleLand(ctx, in, []int{item.Issue}, op.By, landing.Moved)
			}
		}
	}
	s.syncClaims(ctx, in, registry.File{Slots: map[string]registry.Slot{registry.Key(item.Issue): item}})
}

// cannotLand proves that a landing without an answer has happened, or cannot
// happen any more. A merge of a pull request names its head, and a push names
// the commit that the base branch had.
func (s *Service) cannotLand(ctx context.Context, in stepInput, item registry.Slot, op claims.Op) bool {
	if op.ID == item.HeadSHA {
		view, err := in.client.PullState(ctx, item.PR)
		return err == nil && (view.State != "OPEN" || view.Head != op.ID)
	}
	base := remoteBase(in.layers.Process.BaseBranch)
	_, landed := git(ctx, s.Runner, s.Checkout, "merge-base", "--is-ancestor", op.ID, base)
	_, fits := git(ctx, s.Runner, s.Checkout, "merge-base", "--is-ancestor", base, op.ID)
	return in.baseRead && (landed == nil || fits != nil)
}

func (s *Service) remoteHead(ctx context.Context, branch string) (string, error) {
	return branchHead(ctx, s.Runner, s.Checkout, branch)
}

// commitHandover names the new owner, its generation, and the checkpoint in
// one change. Before it nobody but the old owner has the task, and after it
// nobody but the new one.
func (s *Service) commitHandover(ctx context.Context, in stepInput, issue int, task claims.Task) {
	seen := in.view.Claims[issue]
	err := s.claims.Update(ctx, in.view, []int{issue}, func(_ int, claim *claims.Claim) error {
		if claim.Ended || claim.Handover == nil || claim.Generation != seen.Generation || !claim.Settled() && !claim.Handover.Force {
			return claims.ErrSkip
		}
		claim.Owner, claim.Generation, claim.Task = claim.Handover.To, claim.Generation+1, task
		claim.Handover, claim.Ops, claim.Return = nil, nil, nil
		claim.Ready, claim.Problem = "", ""
		return nil
	})
	if err != nil {
		s.writeLog(fmt.Sprintf("issue %d: the transfer was not finished: %v", issue, err))
		return
	}
	after := in.view.Claims[issue]
	if after.Handover != nil && !after.Settled() {
		s.tell(ctx, in, issue, unansweredText(after, after.Handover.To))
		return
	}
	if after.Generation != seen.Generation {
		s.writeLog(fmt.Sprintf("issue %d: `%s` owns the task now", issue, after.Owner))
		s.wakeUp()
	}
}

// receive finishes the transfers to this instance whose old owner is silent.
func (s *Service) receive(ctx context.Context, in stepInput) {
	if in.view == nil {
		return
	}
	for _, issue := range slices.Sorted(maps.Keys(in.view.Claims)) {
		claim := in.view.Claims[issue]
		if !claim.Ended && claim.Handover != nil && claim.Handover.To == s.me() && in.view.Silent(claim.Owner, s.now()) {
			s.commitHandover(ctx, in, issue, claim.Task)
		}
	}
}

// reconcile compares the tasks of this instance with the claims. A task from
// before the claims gets one. A task that belongs to somebody else is left.
func (s *Service) reconcile(ctx context.Context, in stepInput, slots *registry.File) error {
	if in.view == nil {
		return nil
	}
	for _, key := range slices.Sorted(maps.Keys(slots.Slots)) {
		item := slots.Slots[key]
		s.pulls[item.PR] = item.Issue
		claim, ok := in.view.Claims[item.Issue]
		switch {
		case s.owns(in, item):
			s.clearMark(ctx, in, item)
			continue
		case !ok || claim.Ended && claim.Attempt < item.Attempt:
			item.Generation = 0
			slots.Slots[key] = item
			if err := s.claim(ctx, in, item); err != nil {
				s.writeLog(fmt.Sprintf("issue %d: the task got no claim: %v", item.Issue, err))
			}
			continue
		}
		after, left := s.leave(ctx, in, item)
		slots.Slots[key] = after
		if left {
			delete(slots.Slots, key)
			delete(in.retries.Tasks, key)
		}
		if err := s.saveState(*slots, *in.retries); err != nil {
			return err
		}
	}
	return nil
}

// leave ends the work on a task that another instance owns. What this one did
// not send goes to a branch of its own.
func (s *Service) leave(ctx context.Context, in stepInput, item registry.Slot) (registry.Slot, bool) {
	if s.jobs.runs(item.Issue) {
		return item, false
	}
	_, _ = s.jobs.take(item.Issue)
	item.Job = registry.JobNone
	if session := s.sessionOf(item); session != nil {
		if err := stopSession(session); err != nil {
			s.writeLog(err.Error())
			return item, false
		}
		item = s.dropSession(item)
	}
	saved, err := s.rescue(ctx, in, item)
	if err != nil {
		s.writeLog(fmt.Sprintf("issue %d: the worktree %s stays: %v", item.Issue, item.Worktree, err))
		return item, false
	}
	if saved != "" {
		s.comment(ctx, in.plain(), item.Issue, "The instance `"+s.me()+"` no longer works on this issue. Its unsent work is in the branch `"+saved+"`.")
	}
	return item, true
}

// rescue removes the worktree. It returns the branch with the work that the
// branch of the task does not have.
func (s *Service) rescue(ctx context.Context, in stepInput, item registry.Slot) (string, error) {
	if _, err := os.Stat(item.Worktree); err != nil {
		return s.rescueBranch(ctx, in, item)
	}
	request := s.rescueRequest(ctx, in, item)
	branch := request.PushTo
	result, err := retain.Finish(ctx, request)
	if err != nil || !result.Pushed {
		branch = ""
	}
	// A later transfer back starts from GitHub, not from the old local branch.
	_, _ = git(ctx, s.Runner, s.Checkout, "branch", "-D", localBranch(item))
	return branch, err
}

// rescueBranch does the same when the worktree is gone and only its branch is
// left on this machine.
func (s *Service) rescueBranch(ctx context.Context, in stepInput, item registry.Slot) (string, error) {
	local := localBranch(item)
	head, err := git(ctx, s.Runner, s.Checkout, "for-each-ref", "--format=%(objectname)", "refs/heads/"+local)
	if err != nil || head == "" {
		return "", err
	}
	_ = fetchBranch(ctx, s.Runner, s.Checkout, item.Branch)
	saved := ""
	if !contains(ctx, s.Runner, s.Checkout, remoteBase(item.Branch), head) && !contains(ctx, s.Runner, s.Checkout, remoteBase(in.layers.Process.BaseBranch), head) {
		saved = s.rescueName(item)
		if _, err := git(ctx, s.Runner, s.Checkout, "push", "--no-verify", "origin", head+":refs/heads/"+saved); err != nil {
			return "", err
		}
	}
	// Git still counts the branch as open in the missing worktree.
	_, _ = git(ctx, s.Runner, s.Checkout, "worktree", "prune")
	_, _ = git(ctx, s.Runner, s.Checkout, "branch", "-D", local)
	return saved, nil
}

func (s *Service) rescueName(item registry.Slot) string {
	return fmt.Sprintf("%s-%s-%d", item.Branch, s.me(), item.Generation)
}

func (s *Service) rescueRequest(ctx context.Context, in stepInput, item registry.Slot) retain.Request {
	_ = fetchBranch(ctx, s.Runner, s.Checkout, item.Branch)
	request := retain.Request{
		Checkout: s.Checkout,
		Worktree: item.Worktree,
		Branch:   localBranch(item),
		Base:     in.layers.Process.BaseBranch,
		Subject:  safety.CommitSubject(item.Issue, safety.UnfinishedSubject),
		PushTo:   s.rescueName(item),
		Git:      s.Runner,
		GitHubOK: true,
		// The branch on GitHub belongs to the new owner.
		KeepRemote: true,
	}
	head := headSHA(ctx, s.Runner, item.Worktree)
	if contains(ctx, s.Runner, s.Checkout, remoteBase(item.Branch), head) {
		request.MergedHeads = []string{head}
	}
	return request
}

// adoptOwned continues the tasks whose claim names this instance and which it
// does not know: after a transfer, or after its files were lost.
func (s *Service) adoptOwned(ctx context.Context, in stepInput, slots *registry.File) error {
	if in.view == nil || in.halt.Halted || in.policy.Active.ID == "" {
		return nil
	}
	for _, issue := range slices.Sorted(maps.Keys(in.view.Claims)) {
		claim := in.view.Claims[issue]
		key := registry.Key(issue)
		if _, known := slots.Slots[key]; known || claim.Ended || claim.Owner != s.me() || claim.Handover != nil {
			continue
		}
		if Occupying(*slots) >= in.layers.Service.MaxSlots {
			return nil
		}
		item, err := s.adopt(ctx, in, issue, claim)
		var cannot *cannotResume
		if errors.As(err, &cannot) {
			s.tell(ctx, in, issue, "The instance `"+s.me()+"` cannot continue this task: "+cannot.reason)
		}
		if err != nil {
			s.writeLog(fmt.Sprintf("issue %d was not continued: %v", issue, err))
			continue
		}
		delete(in.retries.Tasks, key)
		slots.Attempts[key] = item.Attempt
		slots.Slots[key] = item
		if err := s.saveState(*slots, *in.retries); err != nil {
			return err
		}
		s.wakeUp()
	}
	return nil
}

// cannotResume is a lasting reason why a checkpoint does not work here.
type cannotResume struct{ reason string }

func (c *cannotResume) Error() string { return c.reason }

func (s *Service) adopt(ctx context.Context, in stepInput, issue int, claim claims.Claim) (registry.Slot, error) {
	task := claim.Task
	if err := s.recoverPolicy(ctx, in, task); err != nil {
		return registry.Slot{}, err
	}
	if err := s.confirmHead(ctx, task); err != nil {
		return registry.Slot{}, err
	}
	now, err := in.client.Issue(ctx, issue)
	if err != nil {
		return registry.Slot{}, err
	}
	item := s.carried(issue, claim)
	if task.Wait == retry.WaitLanding {
		// The new owner checks everything itself before it asks for the merge.
		item.Phase, item.Wait = phaseReview, retry.WaitPerson
	}
	if task.Chat {
		item.Owner, item.Wait = slot.OwnerChat, retry.WaitChat
	}
	if branch := cmp.Or(task.Unsent, task.Saved); branch != "" {
		item = addInbox(item, "The branch `"+branch+"` on GitHub has unfinished work of this task. Read it before you go on.")
	}
	labels := in.layers.Process.Labels
	for _, label := range []string{labels.Plan, labels.Review, labels.NeedsInput, labels.Blocked} {
		if !in.noLabels && github.HasLabel(now.Labels, label) && (label != labels.NeedsInput || !claim.Marked) {
			item.PhaseLabels = append(item.PhaseLabels, label)
		}
	}
	if len(item.PhaseLabels) > 0 && item.Wait != retry.WaitRunning {
		item.WantLabel = item.PhaseLabels[0]
	}
	// What people wrote meanwhile belongs in the first run.
	return s.applyComments(ctx, in, item), nil
}

// carried is the slot that a published checkpoint describes.
func (s *Service) carried(issue int, claim claims.Claim) registry.Slot {
	task := claim.Task
	item := registry.Slot{
		Issue: issue, Attempt: claim.Attempt, Generation: claim.Generation, Owner: slot.OwnerHarness,
		Phase: task.Phase, Wait: task.Wait, Job: registry.JobProvision, Policy: task.Policy,
		Stored: safety.StoreAtStart(task.Title, task.Body, claim.Attempt),
		Slug:   task.Slug, Branch: task.Branch, SavedBranch: task.Saved,
		Taken: task.Taken, Update: task.Update,
		PR: task.PR, Draft: task.Draft, HeadSHA: task.Head, Plan: task.Plan, Approved: task.Approved,
		SeenComments: task.Seen, Land: task.Land, Reviewed: task.Reviewed, CISince: s.now(),
		Reason: "continues from the last published work",
	}
	item.Worktree = s.treeOf(item)
	if item.Update {
		item.Job = registry.JobNone
	}
	if task.Wait == retry.WaitRetry {
		item.Wait = retry.WaitRunning
	}
	return item
}

// recoverPolicy makes sure that the process of the running phase is known.
func (s *Service) recoverPolicy(ctx context.Context, in stepInput, task claims.Task) error {
	if _, ok := in.policy.Processes[task.Policy]; ok {
		return nil
	}
	cannot := &cannotResume{"the version `" + task.Policy + "` of `SDLC.md` and `.fedor/process.json`, under which its phase began, was not found on the base branch."}
	sdlcText, processText, ok := config.ReadPairAt(ctx, s.Runner, s.Checkout, task.Revision)
	if !ok {
		return cannot
	}
	digest := sdlc.DigestPair(sdlcText, processText)
	process, err := config.ParseProcess(processText)
	if err != nil || !strings.HasPrefix(digest, task.Policy) || task.Policy == "" {
		return cannot
	}
	process.BaseBranch = cmp.Or(in.layers.Process.BaseBranch, process.BaseBranch)
	in.policy.Snapshots[task.Policy] = sdlc.Version{ID: task.Policy, SDLC: sdlcText, Digest: digest, Revision: task.Revision}
	in.policy.Processes[task.Policy] = process
	return nil
}

// confirmHead makes sure that the branch still has the work of the checkpoint.
func (s *Service) confirmHead(ctx context.Context, task claims.Task) error {
	if task.Head == "" {
		return nil
	}
	head, err := s.remoteHead(ctx, task.Branch)
	if err != nil {
		return err
	}
	cannot := &cannotResume{"the branch `" + task.Branch + "` on GitHub no longer has the commit " + short(task.Head) + ". Put the commit back, or close the issue and open it again for a new attempt."}
	if head == "" {
		return cannot
	}
	if err := fetchBranch(ctx, s.Runner, s.Checkout, task.Branch); err != nil {
		return err
	}
	if _, err := git(ctx, s.Runner, s.Checkout, "merge-base", "--is-ancestor", task.Head, head); err != nil {
		return cannot
	}
	return nil
}
