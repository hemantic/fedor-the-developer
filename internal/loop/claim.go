package loop

import (
	"cmp"
	"context"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/access"
	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/github"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/internal/safety"
	"github.com/hemantic/fedor-the-developer/internal/sdlc"
	"github.com/hemantic/fedor-the-developer/internal/slot"
)

// Occupying counts the places that the tasks of an instance take.
func Occupying(slots registry.File) int {
	n := 0
	for _, item := range slots.Slots {
		if slot.Occupies(item.Wait, item.Phase != "") {
			n++
		}
	}
	return n
}

// claimReady takes ready issues, the oldest first, while places remain.
func (s *Service) claimReady(ctx context.Context, in stepInput, slots *registry.File) error {
	if in.halt.Halted || !in.githubOK || in.policy.Active.ID == "" {
		return nil
	}
	claiming, err := registry.LoadClaiming(s.Dir.Claiming())
	if err != nil {
		return err
	}
	skipped := registry.Skipped{Reason: s.noRoom(in, claiming, *slots)}
	if skipped.Reason == belowReserve {
		// Started tasks need what is left of the budget.
		return registry.SaveSkipped(s.Dir.Skipped(), skipped)
	}
	if _, err := readOptional(instanceInstructions(in.layers, s.Dir)); err != nil {
		s.writeLog("no new work: the instance instructions cannot be read: " + err.Error())
		return nil
	}
	open, err := in.client.Open(ctx)
	if err != nil {
		s.writeLog("issues were not read: " + err.Error())
		return nil
	}
	sort.SliceStable(open, func(i, j int) bool { return open[i].Number < open[j].Number })
	s.readMarks(open)
	pass := s.firstPass(ctx, in, open, *slots)
	for _, entry := range open {
		switch {
		case entry.Pull:
			s.considerPull(ctx, in, entry, slots, &skipped, claiming.Paused)
		case s.free(in, entry, *slots):
			s.consider(ctx, in, entry, slots, &skipped, pass)
		default:
			continue
		}
		if skipped.Reason == "" {
			skipped.Reason = s.noRoom(in, claiming, *slots)
		}
	}
	if pass != nil {
		s.savePass(pass)
	}
	return registry.SaveSkipped(s.Dir.Skipped(), skipped)
}

// consider takes a ticket, or records why a ready one is not taken.
func (s *Service) consider(ctx context.Context, in stepInput, issue github.Issue, slots *registry.File, skipped *registry.Skipped, pass *registry.Inventory) {
	held := s.heldBack(ctx, in, issue)
	if held != "" {
		passHolds(pass, issue.Number, held)
	}
	reason := cmp.Or(held, skipped.Reason)
	if reason == "" {
		s.claimOne(ctx, in, issue, slots, pass)
		return
	}
	key := registry.Key(issue.Number)
	if s.signalled(ctx, in, issue, slots.StartSeen[key]) || pass != nil && pass.Waits(key) {
		skipped.Tickets = append(skipped.Tickets, registry.Skip{Issue: issue.Number, Reason: reason, Held: held != ""})
	}
}

// free reports that nobody works on the issue and that this instance takes its
// labels.
func (s *Service) free(in stepInput, issue github.Issue, slots registry.File) bool {
	if _, exists := slots.Slots[registry.Key(issue.Number)]; exists {
		return false
	}
	if in.view == nil {
		return true
	}
	claim, ok := in.view.Claims[issue.Number]
	return (!ok || claim.Ended) && in.view.Fits(s.me(), issue.Labels, s.now())
}

func (s *Service) claimOne(ctx context.Context, in stepInput, issue github.Issue, slots *registry.File, pass *registry.Inventory) {
	key := registry.Key(issue.Number)
	last := slots.Attempts[key]
	if in.view != nil {
		last = max(last, in.view.Claims[issue.Number].Attempt)
	}
	signal, ready := s.readyToClaim(ctx, in, issue, slots.StartSeen[key])
	if !ready && s.passAdmits(ctx, in, pass, issue) {
		signal, ready = pass.Cutoff, true
	}
	if !ready {
		return
	}
	item, err := s.newSlot(ctx, in, issue, last+1, signal)
	if err == nil {
		err = s.begins(ctx, in, item, slots)
	}
	if err != nil {
		s.writeLog(skipText(issue.Number, err))
		return
	}
	if pass != nil && pass.Waits(key) {
		pass.Set(key, registry.PassAdmitted, "")
	}
}

// begins claims a task and takes its first step.
func (s *Service) begins(ctx context.Context, in stepInput, item registry.Slot, slots *registry.File) error {
	if err := s.claim(ctx, in, item); err != nil {
		return err
	}
	key := registry.Key(item.Issue)
	delete(in.retries.Tasks, key)
	slots.Attempts[key] = item.Attempt
	if !item.Taken {
		slots.StartSeen[key] = lastID(item.SeenComments)
	}
	slots.Slots[key] = item
	if err := registry.SaveSlots(s.Dir.Slots(), *slots); err != nil {
		s.writeLog(err.Error())
	}
	if item = s.announce(ctx, in, item); item.Announced && item.Job != registry.JobNone {
		item = s.stepJob(ctx, in, item)
	}
	slots.Slots[key] = item
	return nil
}

func lastID(ids []int) int {
	last := 0
	for _, id := range ids {
		last = max(last, id)
	}
	return last
}

// readyToClaim applies the start rule and returns when the signal was given. A
// label that a person without write access set does not count, and does not
// stand in the way of a comment.
func (s *Service) readyToClaim(ctx context.Context, in stepInput, issue github.Issue, startSeen int) (time.Time, bool) {
	labels := in.layers.Process.Labels
	if !in.noLabels && github.HasLabel(issue.Labels, labels.Go) {
		events, err := in.client.Events(ctx, issue.Number)
		if err != nil {
			return time.Time{}, false
		}
		set := access.LastLabeling(access.After(events, access.ReopenedAt(events)), labels.Go)
		if s.writer(ctx, in, set.Actor) == safety.VerdictApply {
			return set.At, true
		}
	}
	if !in.noLabels && github.HasLabel(issue.Labels, labels.Claimed) {
		return time.Time{}, false
	}
	return s.startedByComment(ctx, in, issue, startSeen)
}

// startedByComment looks for the start command of a writer.
func (s *Service) startedByComment(ctx context.Context, in stepInput, issue github.Issue, startSeen int) (time.Time, bool) {
	found := s.asked(ctx, in, issue, startSeen, in.layers.Process.StartCommand)
	return found.when, found.command != ""
}

func isCommand(comment github.Comment, command string) bool {
	return strings.TrimSpace(comment.Body) == strings.TrimSpace(command) && !strings.Contains(comment.Body, safety.AgentMarker)
}

// writer asks whether user may direct the dispatcher.
func (s *Service) writer(ctx context.Context, in stepInput, user string) safety.Verdict {
	if user == "" {
		return safety.VerdictWait
	}
	answer := access.Check(ctx, s.Runner, in.client.GH, s.Owner, s.Repo, user, s.Access, ttl(in.layers), s.now())
	return safety.Decide(answer)
}

func ttl(layers config.Layers) time.Duration {
	if layers.Service.AccessTTLMs <= 0 {
		return time.Minute
	}
	return time.Duration(layers.Service.AccessTTLMs) * time.Millisecond
}

// newSlot names the next attempt of one issue, with the text that was approved
// at the signal. It changes nothing on GitHub.
func (s *Service) newSlot(ctx context.Context, in stepInput, issue github.Issue, attempt int, signal time.Time) (registry.Slot, error) {
	issue, err := s.approvedText(ctx, in, issue, signal)
	if err != nil {
		return registry.Slot{}, err
	}
	comments, err := in.client.Comments(ctx, issue.Number)
	if err != nil {
		return registry.Slot{}, err
	}
	labels := in.layers.Process.Labels
	item := registry.Slot{
		Issue:   issue.Number,
		Attempt: attempt,
		Phase:   phaseImplement,
		Owner:   slot.OwnerHarness,
		Wait:    retry.WaitRunning,
		Job:     registry.JobProvision,
		Slug:    slugify(issue.Title),
	}
	if !in.noLabels && github.HasLabel(issue.Labels, labels.PlanRequired) {
		item.Phase = phasePlan
	}
	for _, comment := range comments {
		item.SeenComments = append(item.SeenComments, comment.ID)
	}
	item, err = s.nameAttempt(ctx, in, item)
	if err != nil {
		return registry.Slot{}, err
	}
	saved := sdlc.SelectForPhase(sdlc.Snapshot{Task: registry.Key(issue.Number), Phase: item.Phase}, sdlc.Version{ID: in.policy.Active.ID}, true)
	item.Policy = saved.Version
	item.Stored = safety.StoreAtStart(issue.Title, issue.Body, item.Attempt)
	item.Worktree = s.treeOf(item)
	return item, nil
}

// nameAttempt picks the branch. A branch pushed for the issue before the
// first claim is used, unless its pull request already ended.
func (s *Service) nameAttempt(ctx context.Context, in stepInput, item registry.Slot) (registry.Slot, error) {
	item.Branch = safety.BranchName(item.Issue, item.Slug, item.Attempt)
	if item.Attempt > 1 {
		return item, nil
	}
	if branch := s.preparedBranch(ctx, item.Issue); branch != "" {
		item.Branch = branch
		item.Slug = strings.TrimPrefix(branch, strconv.Itoa(item.Issue)+"-")
	}
	pulls, err := in.client.Pulls(ctx, []string{item.Branch})
	if err != nil {
		return item, err
	}
	_, open := safety.CurrentPull(pulls, 1)
	if len(pulls) > 0 && !open {
		item.Attempt = 2
		item.Branch = safety.BranchName(item.Issue, item.Slug, item.Attempt)
	}
	return item, nil
}

// preparedBranch returns the only branch on GitHub that starts with the issue
// number.
func (s *Service) preparedBranch(ctx context.Context, issue int) string {
	prefix := strconv.Itoa(issue) + "-"
	text, err := git(ctx, s.Runner, s.Checkout, "ls-remote", "--heads", "origin", "refs/heads/"+prefix+"*")
	if err != nil {
		return ""
	}
	lines := strings.Fields(text)
	if len(lines) != 2 {
		return ""
	}
	return strings.TrimPrefix(lines[1], "refs/heads/")
}

func readOptional(path string) (string, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "", nil
	}
	return string(data), err
}
