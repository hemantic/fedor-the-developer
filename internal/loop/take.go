package loop

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/hemantic/fedor-the-developer/internal/diagnose"
	"github.com/hemantic/fedor-the-developer/internal/github"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/internal/safety"
	"github.com/hemantic/fedor-the-developer/internal/sdlc"
	"github.com/hemantic/fedor-the-developer/internal/slot"
)

const (
	takeCommand = "/take"
	landCommand = "/land"
	// takePrefix starts the name of the local branch and of the worktree of a
	// pull request that a person handed over. Its own branch may be checked out
	// elsewhere on this machine.
	takePrefix = "take-"
)

// localBranch is the branch in the worktree of a task.
func localBranch(item registry.Slot) string {
	if item.Taken {
		return takePrefix + registry.Key(item.Issue)
	}
	return item.Branch
}

func (s *Service) treeOf(item registry.Slot) string {
	return filepath.Join(s.Dir.Worktrees(), localBranch(item))
}

// readable is a directory in which git knows the head of a task. A dependency
// update has no worktree.
func (s *Service) readable(ctx context.Context, item registry.Slot) string {
	if item.Worktree != "" && !item.Update {
		return item.Worktree
	}
	_ = fetchBranch(ctx, s.Runner, s.Checkout, item.Branch)
	return s.Checkout
}

// pullsOf lists the pull requests of a task. A pull request that was handed
// over is only itself, whatever else had its branch.
func (s *Service) pullsOf(ctx context.Context, in stepInput, item registry.Slot) ([]safety.Pull, error) {
	if !item.Taken {
		return in.client.Pulls(ctx, attemptBranches(item))
	}
	pulls, err := in.client.Pulls(ctx, []string{item.Branch})
	var out []safety.Pull
	for _, pull := range pulls {
		if pull.Number == item.Issue {
			pull.Attempt = item.Attempt
			out = append(out, pull)
		}
	}
	return out, err
}

// considerPull looks whether a person hands a pull request over, or whether a
// dependency update may go to the merge queue.
func (s *Service) considerPull(ctx context.Context, in stepInput, entry github.Issue, slots *registry.File, skipped *registry.Skipped, paused bool) {
	key := registry.Key(entry.Number)
	if _, owned := FindTask(*slots, entry.Number); owned || !s.unowned(in, entry) {
		return
	}
	process := in.layers.Process
	update := entry.Author == github.Dependabot && process.CI.Enabled
	commands := []string{takeCommand}
	if update {
		commands = append(commands, landCommand)
	}
	found := s.asked(ctx, in, entry, slots.StartSeen[key], commands...)
	switch asked := found.command == landCommand; {
	case found.command == takeCommand && skipped.Reason != "":
		skipped.Tickets = append(skipped.Tickets, registry.Skip{Issue: entry.Number, Reason: skipped.Reason})
	case found.command == takeCommand:
		s.take(ctx, in, entry, slots, found)
	case update && !paused:
		asked = asked || s.landLabel(ctx, in, entry)
		if asked || process.Landing.Mode == "auto" {
			s.takeUpdate(ctx, in, entry, slots, asked)
		}
	}
}

// landLabel reports that a writer set the label that asks for the merge.
func (s *Service) landLabel(ctx context.Context, in stepInput, entry github.Issue) bool {
	label := in.layers.Process.Labels.Land
	return !in.noLabels && github.HasLabel(entry.Labels, label) && s.labelVerdict(ctx, in, entry.Number, label) == safety.VerdictApply
}

// unowned reports that no instance works on a pull request and that this one
// takes its labels.
func (s *Service) unowned(in stepInput, entry github.Issue) bool {
	if in.view == nil {
		return true
	}
	claim, ok := in.view.Claims[s.ticketOf(in.view, entry.Number)]
	return (!ok || claim.Ended) && in.view.Fits(s.me(), entry.Labels, s.now())
}

// take starts the work on a pull request of a person, or says why not. No code
// of a refused one is fetched or run.
func (s *Service) take(ctx context.Context, in stepInput, entry github.Issue, slots *registry.File, found look) {
	view, err := in.client.PullState(ctx, entry.Number)
	if err != nil {
		return
	}
	refusal := ""
	switch base := in.layers.Process.BaseBranch; {
	case view.Fork:
		refusal = "it comes from a fork, and Fedor runs no code from forks"
	case view.State != "OPEN":
		refusal = "it is closed"
	case view.Base != base:
		refusal = "it goes to `" + view.Base + "`, and Fedor works only with `" + base + "`"
	}
	if refusal != "" {
		slots.StartSeen[registry.Key(entry.Number)] = found.comment
		s.comment(ctx, in, entry.Number, "Fedor does not take this pull request: "+refusal+".")
		return
	}
	entry, err = s.approvedText(ctx, in, entry, found.when)
	if err != nil {
		s.writeLog(skipText(entry.Number, err))
		return
	}
	item, err := s.newPullSlot(ctx, in, entry, view, slots)
	if err == nil {
		item.Phase, item.Wait, item.Job = phaseImplement, retry.WaitRunning, registry.JobProvision
		err = s.begins(ctx, in, item, slots)
	}
	if err != nil {
		s.writeLog(skipText(entry.Number, err))
	}
}

// takeUpdate brings a dependency update to the merge queue. No agent works on
// it, so it takes no place.
func (s *Service) takeUpdate(ctx context.Context, in stepInput, entry github.Issue, slots *registry.File, asked bool) {
	view, err := in.client.PullState(ctx, entry.Number)
	if err != nil || view.State != "OPEN" || view.Fork || view.Base != in.layers.Process.BaseBranch {
		return
	}
	item, err := s.newPullSlot(ctx, in, entry, view, slots)
	if err == nil {
		item = backToReview(item, "the update waits for its checks")
		item.Update, item.Land = true, asked
		err = s.begins(ctx, in, item, slots)
	}
	if err != nil {
		s.writeLog(skipText(entry.Number, err))
	}
}

func (s *Service) newPullSlot(ctx context.Context, in stepInput, entry github.Issue, view github.PullState, slots *registry.File) (registry.Slot, error) {
	key := registry.Key(entry.Number)
	last := slots.Attempts[key]
	if in.view != nil {
		last = max(last, in.view.Claims[entry.Number].Attempt)
	}
	item := registry.Slot{
		Issue: entry.Number, PR: entry.Number, Attempt: last + 1, Taken: true, Owner: slot.OwnerHarness,
		Slug: slugify(entry.Title), Branch: view.Branch, HeadSHA: view.Head,
		Stored: safety.StoreAtStart(entry.Title, entry.Body, last+1),
	}
	item.Worktree = s.treeOf(item)
	comments, err := in.client.Comments(ctx, entry.Number)
	for _, comment := range append(comments, s.newComments(ctx, in, item)...) {
		item.SeenComments = append(item.SeenComments, comment.ID)
	}
	item.Policy = sdlc.SelectForPhase(sdlc.Snapshot{Task: key, Phase: phaseImplement}, sdlc.Version{ID: in.policy.Active.ID}, true).Version
	slots.StartSeen[key] = 0
	for _, comment := range comments {
		slots.StartSeen[key] = max(slots.StartSeen[key], comment.ID)
	}
	return item, err
}

// checkTaken looks at a pull request that was just handed over. Its agent
// starts only when the checks, a conflict, or a person gives it work.
func (s *Service) checkTaken(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	view, err := in.client.PullState(ctx, item.PR)
	if err == nil && view.Merge == github.MergeDirty {
		if next, changed := s.updateFromBase(ctx, in, item); changed {
			return next
		}
	}
	return s.awaitChecks(in, item)
}

// followAuthor takes the commits that the author of a pull request pushed
// while no session runs. They pass every check again.
func (s *Service) followAuthor(ctx context.Context, in stepInput, item registry.Slot, open safety.Pull) registry.Slot {
	idle := item.Wait == retry.WaitCI || item.Wait == retry.WaitBaseBroken || item.Phase == phaseReview && item.Wait == retry.WaitPerson
	if !item.Taken || !open.Open || !idle || open.Head == item.HeadSHA || slot.ChatKeepsTask(item.Owner) {
		return item
	}
	if item.Update {
		// Its bot made the update again, so an earlier failure says nothing.
		item.LandStop, item.LandNotices = false, nil
		return s.adoptHead(in, item, open.Head)
	}
	_ = fetchBranch(ctx, s.Runner, s.Checkout, item.Branch)
	if _, err := git(ctx, s.Runner, s.Checkout, "merge-base", "--is-ancestor", open.Head, item.HeadSHA); err == nil {
		// GitHub does not show the last push of this instance yet.
		return item
	}
	return s.adoptHead(in, item, open.Head)
}

// mergeAuthor brings the commits of the author into the worktree before a run.
// Nothing is ever pushed over them.
func (s *Service) mergeAuthor(ctx context.Context, item registry.Slot) registry.Slot {
	if !item.Taken {
		return item
	}
	_ = fetchBranch(ctx, s.Runner, s.Checkout, item.Branch)
	theirs := remoteBase(item.Branch)
	if _, err := git(ctx, s.Runner, item.Worktree, "merge-base", "--is-ancestor", theirs, "HEAD"); err == nil {
		return item
	}
	if _, err := git(ctx, s.Runner, item.Worktree, "merge", "--no-edit", theirs); err != nil {
		return addInbox(item, "The author of the pull request pushed new commits, and merging `"+theirs+"` into this worktree did not finish. Finish that merge first and keep both changes.")
	}
	return item
}

// updateStopped takes a dependency update out of the queue.
func (s *Service) updateStopped(ctx context.Context, in stepInput, item registry.Slot, title, detail string) registry.Slot {
	return s.landStopped(ctx, in, item, title, detail+"\n\nNo agent works on this pull request. Comment `"+takeCommand+"` to hand it over, or let Dependabot make it again.")
}

// watchUpdate reads the checks of a dependency update.
func (s *Service) watchUpdate(ctx context.Context, in stepInput, item registry.Slot, view ciView) registry.Slot {
	if view.diagnosis == diagnose.DiagnosisMissing {
		detail := fmt.Sprintf("The workflow `%s` has no finished run for %s.", in.layers.Process.CI.Workflow, short(item.HeadSHA))
		return s.updateStopped(ctx, in, item, "The checks of the update did not run",
			detail+" That happens when the pull request is older than the workflow. A new commit starts the checks: press `Update branch` on GitHub.")
	}
	return s.updateStopped(ctx, in, item, "The checks of the update did not pass",
		fmt.Sprintf("CI answered `%s` for %s.\n\n%s", view.diagnosis, short(item.HeadSHA), s.ciEvidence(ctx, in, view.run)))
}

// handOver gives a dependency update to an agent.
func (s *Service) handOver(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	if !item.Update {
		s.comment(ctx, in, item.Issue, fmt.Sprintf("This pull request already belongs to the task #%d.", item.Issue))
		return item
	}
	item.Update, item.LandStop, item.LandNotices = false, false, nil
	item = enterPhase(in, item, phaseImplement)
	item.Job = registry.JobProvision
	return item
}
