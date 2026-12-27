package loop

import (
	"context"
	"fmt"
	"os"
	"slices"

	"github.com/hemantic/fedor-the-developer/internal/claims"
	"github.com/hemantic/fedor-the-developer/internal/diagnose"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retain"
	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/internal/safety"
)

// finishClosed ends the task of a closed issue. Phase becomes empty only when
// the work is saved and the worktree is gone. Until then every tick tries
// again.
func (s *Service) finishClosed(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	item.Wait = retry.WaitPerson
	s.dropHandover(ctx, in, item.Issue)
	if session := s.sessionOf(item); session != nil {
		if err := stopSession(session); err != nil {
			s.writeLog(err.Error())
			return item
		}
		item = s.dropSession(item)
	}
	if _, err := os.Stat(item.Worktree); err == nil {
		if err := s.saveClosed(ctx, in, item); err != nil {
			if item.Reason != err.Error() {
				s.writeLog(fmt.Sprintf("issue %d: the worktree %s stays: %v", item.Issue, item.Worktree, err))
			}
			item.Reason = err.Error()
			return item
		}
	}
	if !in.githubOK {
		return item
	}
	item = s.setPhaseLabel(ctx, in, item, "")
	claimed := s.dropLabel(ctx, in, item.Issue, in.layers.Process.Labels.Claimed)
	land := s.dropLabel(ctx, in, item.Issue, in.layers.Process.Labels.Land)
	if land && !in.noLabels && item.Land && item.PR > 0 && !item.Taken {
		land = in.client.DropLabel(ctx, item.PR, in.layers.Process.Labels.Land) == nil
	}
	if len(item.PhaseLabels) > 0 || !claimed || !land {
		return item
	}
	item.Worktree = ""
	item.Phase = ""
	return item
}

func (s *Service) saveClosed(ctx context.Context, in stepInput, item registry.Slot) error {
	if !in.githubOK {
		return ferr.New(ferr.KindProcess, "GitHub is unreachable")
	}
	if err := s.begin(ctx, in.view, item.Issue, claims.OpCleanup); err != nil {
		return err
	}
	pulls, err := s.pullsOf(ctx, in, item)
	if err != nil {
		return err
	}
	request, err := s.closedRequest(ctx, in, item, pulls)
	if err != nil {
		return err
	}
	if current, ok := safety.CurrentPull(pulls, item.Attempt); ok && !item.Taken && !current.Draft && s.unpublished(ctx, item, current.Head) {
		if err := in.client.SetDraft(ctx, current.Number); err != nil {
			request.PushTo = s.savedName(ctx, item)
		}
	}
	result, err := retain.Finish(ctx, request)
	if err != nil {
		return err
	}
	if item.Taken || request.KeepRemote {
		_, _ = git(ctx, s.Runner, s.Checkout, "branch", "-D", localBranch(item))
	}
	if result.Pushed && request.PushTo != "" {
		s.comment(ctx, in, item.Issue, "The unsent work of this task is in the branch `"+request.PushTo+"`.")
	}
	return nil
}

// closedRequest says what of the work must still go to GitHub, and where.
func (s *Service) closedRequest(ctx context.Context, in stepInput, item registry.Slot, pulls []safety.Pull) (retain.Request, error) {
	request := retain.Request{
		Checkout: s.Checkout,
		Worktree: item.Worktree,
		Branch:   item.Branch,
		Base:     in.layers.Process.BaseBranch,
		Subject:  safety.CommitSubject(item.Issue, safety.UnfinishedSubject),
		Git:      s.Runner,
		GitHubOK: true,
	}
	if item.Taken {
		// The branch belongs to a person. What it does not have goes elsewhere.
		request = s.rescueRequest(ctx, in, item)
	}
	for _, pull := range pulls {
		if pull.Merged {
			request.MergedHeads = append(request.MergedHeads, pull.Head)
		}
	}
	if item.Candidate != "" {
		request.MergedHeads = append(request.MergedHeads, item.HeadSHA)
	}
	if item.Taken {
		return request, nil
	}
	err := s.compareSent(ctx, in, item, pulls, &request)
	return request, err
}

// compareSent finds out what GitHub already has of the work. Somebody else may
// have added commits to the branch: they stay, and what only this worktree has
// goes to a branch of its own.
func (s *Service) compareSent(ctx context.Context, in stepInput, item registry.Slot, pulls []safety.Pull, request *retain.Request) error {
	theirs, err := s.remoteHead(ctx, item.Branch)
	if err != nil {
		return err
	}
	head := headSHA(ctx, s.Runner, item.Worktree)
	for _, pull := range pulls {
		if !pull.Merged || pull.Head == head {
			continue
		}
		// The branch of a merged pull request is often deleted.
		_, _ = git(ctx, s.Runner, s.Checkout, "fetch", "--quiet", "origin", fmt.Sprintf("refs/pull/%d/head", pull.Number))
		if contains(ctx, s.Runner, s.Checkout, pull.Head, head) {
			request.MergedHeads = append(request.MergedHeads, head)
		}
	}
	if theirs == "" || theirs == head {
		return nil
	}
	if err := fetchBranch(ctx, s.Runner, s.Checkout, item.Branch); err != nil {
		return err
	}
	if contains(ctx, s.Runner, s.Checkout, head, theirs) {
		return nil
	}
	request.PushTo = s.savedName(ctx, item)
	merged := slices.Contains(request.MergedHeads, theirs) || contains(ctx, s.Runner, s.Checkout, remoteBase(in.layers.Process.BaseBranch), theirs)
	request.KeepRemote = !merged
	if contains(ctx, s.Runner, s.Checkout, theirs, head) {
		request.MergedHeads = append(request.MergedHeads, head)
	}
	return nil
}

// savedName is a branch that takes the present work without a forced push.
func (s *Service) savedName(ctx context.Context, item registry.Slot) string {
	name := item.Branch + "-saved"
	earlier, err := s.remoteHead(ctx, name)
	if err == nil && (earlier == "" || contains(ctx, s.Runner, item.Worktree, "HEAD", earlier)) {
		return name
	}
	return name + "-" + short(headSHA(ctx, s.Runner, item.Worktree))
}

// unpublished reports whether the worktree holds work that its ready pull
// request does not have.
func (s *Service) unpublished(ctx context.Context, item registry.Slot, head string) bool {
	status, err := git(ctx, s.Runner, item.Worktree, "status", "--porcelain")
	return err != nil || status != "" || headSHA(ctx, s.Runner, item.Worktree) != head
}

// chatProblem tells the chat owner once about each head whose CI failed. The
// task stays with the chat.
func (s *Service) chatProblem(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	if !in.githubOK || !in.layers.Process.CI.Enabled || item.PR == 0 {
		return item
	}
	pulls, err := s.pullsOf(ctx, in, item)
	if err != nil {
		return item
	}
	pull, open := safety.CurrentPull(pulls, item.Attempt)
	if !open || pull.Head == item.ChatNotice {
		return item
	}
	view := s.observeCI(ctx, in, item, pull.Head)
	if view.run.RunID == 0 || view.waiting || view.diagnosis == diagnose.DiagnosisUnknown {
		return item
	}
	item.ChatNotice = pull.Head
	if view.diagnosis == diagnose.DiagnosisGreen {
		return item
	}
	text := s.ciEvidence(ctx, in, view.run)
	if err := writeSlotFile(item.Worktree, "inbox.md", text+"\n"); err != nil {
		s.writeLog(err.Error())
	}
	s.comment(ctx, in, item.Issue, fmt.Sprintf("CI run %d failed. The task stays with the chat that holds it. The details are in `.dispatch/inbox.md`.", view.run.RunID))
	return item
}
