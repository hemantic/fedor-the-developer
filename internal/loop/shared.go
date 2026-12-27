package loop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/claims"
	"github.com/hemantic/fedor-the-developer/internal/github"
	"github.com/hemantic/fedor-the-developer/internal/landing"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/internal/slot"
)

var (
	errForeign  = errors.New("another instance owns the task")
	errHandover = errors.New("the task is on its way to another instance")
)

// sentKey names one kind of writes to one task.
type sentKey struct {
	issue int
	kind  string
}

func (s *Service) me() string { return s.Dir.Name }

// readShared reads the records of all instances and renews the own one.
// Without them nothing shared may change, so the tick goes on as if GitHub did
// not answer.
func (s *Service) readShared(ctx context.Context, in stepInput) stepInput {
	if !in.githubOK {
		return in
	}
	view, err := s.claims.Read(ctx)
	if err != nil {
		s.writeLog(err.Error())
		in.githubOK = false
		return in
	}
	in.view = view
	in.client.Guard = func(ctx context.Context, number int, write func() error) error {
		return s.guarded(ctx, view, number, write)
	}
	s.sharedErr = ""
	if err := s.beat(ctx, in); err != nil && !errors.Is(err, claims.ErrLost) {
		s.sharedErr = err.Error()
		s.writeLog(s.sharedErr)
	}
	return in
}

// beat tells the others every hour that this instance runs. The first instance
// of a repository takes every role.
func (s *Service) beat(ctx context.Context, in stepInput) error {
	mine, ok := in.view.Instances[s.me()]
	labels := in.layers.Service.TakeLabels
	due := !ok || s.now().Sub(mine.Active) >= claims.Beat || !slices.Equal(mine.Labels, labels)
	var free []string
	if len(in.view.Instances) == 0 || len(in.view.Instances) == 1 && ok {
		free = slices.DeleteFunc(slices.Clone(claims.Roles), func(role string) bool { return in.view.Roles[role] != "" })
	}
	if !due && len(free) == 0 {
		return nil
	}
	return s.claims.Announce(ctx, in.view, s.me(), claims.Instance{Labels: labels, Active: s.now().UTC().Truncate(time.Second)}, free)
}

// plain writes past the claims. It serves the notices about a claim itself,
// which are recorded on the claim first.
func (in stepInput) plain() stepInput {
	in.client.Guard = nil
	return in
}

func (in stepInput) holds(role, name string) bool {
	return in.view == nil || in.view.Roles[role] == name
}

// owns reports whether the claim names this instance in the generation that
// the slot knows.
func (s *Service) owns(in stepInput, item registry.Slot) bool {
	if in.view == nil {
		return true
	}
	claim, ok := in.view.Claims[item.Issue]
	return ok && claim.Owner == s.me() && !claim.Ended && claim.Generation == item.Generation
}

// mayWrite says why a new write to a shared task must not start. A write that
// is registered already may be repeated until it has an answer.
func (s *Service) mayWrite(view *claims.View, claim claims.Claim, kind string) error {
	switch {
	case claim.Ended, claim.Owner != s.me() && view.Roles[claims.RoleLanding] != s.me():
		return errForeign
	case claim.Handover != nil && !claim.Has(s.me(), kind):
		return errHandover
	default:
		return nil
	}
}

// begin registers a write on the claim before it is sent.
func (s *Service) begin(ctx context.Context, view *claims.View, issue int, kind string) error {
	if view == nil {
		return nil
	}
	if claim := view.Claims[issue]; claim.Has(s.me(), kind) {
		return s.mayWrite(view, claim, kind)
	}
	return s.claims.Update(ctx, view, []int{issue}, func(_ int, claim *claims.Claim) error {
		if err := s.mayWrite(view, *claim, kind); err != nil {
			return err
		}
		claim.Begin(claims.Op{By: s.me(), Kind: kind})
		return nil
	})
}

// guarded sends one write to an issue or a pull request of a claimed task.
func (s *Service) guarded(ctx context.Context, view *claims.View, number int, write func() error) error {
	issue := s.ticketOf(view, number)
	if _, ok := view.Claims[issue]; !ok {
		return write()
	}
	if err := s.begin(ctx, view, issue, claims.OpLabels); err != nil {
		return err
	}
	err := write()
	s.answered(issue, claims.OpLabels, err)
	return err
}

func (s *Service) ticketOf(view *claims.View, number int) int {
	if issue, ok := s.pulls[number]; ok {
		return issue
	}
	for issue, claim := range view.Claims {
		if claim.Task.PR == number && number > 0 && !claim.Ended {
			return issue
		}
	}
	return number
}

// answered keeps what became of a write until the end of the tick. One write
// without an answer makes its whole kind unknown.
func (s *Service) answered(issue int, kind string, err error) {
	key := sentKey{issue, kind}
	known := definite(err)
	if before, ok := s.sent[key]; ok {
		known = known && before
	}
	s.sent[key] = known
}

// definite reports that GitHub answered, so the write has either happened or
// never will.
func definite(err error) bool {
	if err == nil {
		return true
	}
	text := err.Error()
	return strings.Contains(text, "HTTP 4") || strings.Contains(text, "GraphQL:") || landing.ReadPush(text) != landing.Uncertain
}

// syncClaims writes the answers and the checkpoints of this tick to the
// claims, all in one change.
func (s *Service) syncClaims(ctx context.Context, in stepInput, slots registry.File) {
	if in.view == nil {
		return
	}
	var changed []int
	for _, issue := range slices.Sorted(maps.Keys(in.view.Claims)) {
		if claim := in.view.Claims[issue]; !same(claim, s.settled(in, slots, issue, claim)) {
			changed = append(changed, issue)
		}
	}
	if len(changed) == 0 {
		return
	}
	err := s.claims.Update(ctx, in.view, changed, func(issue int, claim *claims.Claim) error {
		next := s.settled(in, slots, issue, *claim)
		if same(*claim, next) {
			return claims.ErrSkip
		}
		*claim = next
		return nil
	})
	if err != nil {
		s.writeLog("the claims were not updated: " + err.Error())
		return
	}
	clear(s.sent)
}

func same(a, b claims.Claim) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// settled is the claim after this tick.
func (s *Service) settled(in stepInput, slots registry.File, issue int, claim claims.Claim) claims.Claim {
	if claim.Ended {
		return claim
	}
	var ops []claims.Op
	for _, op := range claim.Ops {
		known, sent := s.sent[sentKey{issue, op.Kind}]
		switch {
		case op.By != s.me() || op.Kind == claims.OpLand || s.jobs.busy(issue):
		case sent && known:
			continue
		default:
			op.Unknown = true
		}
		ops = append(ops, op)
	}
	claim.Ops = ops
	item, ok := slots.Slots[registry.Key(issue)]
	if !ok || claim.Owner != s.me() || claim.Generation != item.Generation {
		return claim
	}
	claim.Task = checkpoint(in, item)
	claim.Ready, claim.ReadyAt = "", time.Time{}
	if item.Wait == retry.WaitLanding && claim.Return == nil && claim.Handover == nil {
		claim.Ready, claim.ReadyAt = item.HeadSHA, item.LandSince.UTC().Truncate(time.Second)
	}
	return claim
}

// checkpoint is what another instance needs to go on with a task.
func checkpoint(in stepInput, item registry.Slot) claims.Task {
	task := claims.Task{
		Slug: item.Slug, Branch: item.Branch, Head: item.HeadSHA, PR: item.PR, Draft: item.Draft,
		Phase: item.Phase, Wait: item.Wait, Policy: item.Policy, Revision: in.policy.Snapshots[item.Policy].Revision,
		Title: item.Stored.Title, Body: item.Stored.Body, Plan: item.Plan, Approved: item.Approved,
		Land: item.Land, Reviewed: item.Reviewed, Chat: slot.ChatKeepsTask(item.Owner),
		Taken: item.Taken, Update: item.Update,
	}
	if item.SavedBranch != "" {
		// The head is only in the saved branch.
		task.Head, task.Saved = "", item.SavedBranch
	}
	for _, id := range item.SeenComments {
		if !slices.Contains(item.Unread, id) && !slices.Contains(item.Reading, id) {
			task.Seen = append(task.Seen, id)
		}
	}
	return task
}

// announce shows on the ticket who works on it. It is repeated until GitHub
// has taken every part.
func (s *Service) announce(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	if in.view == nil || item.Announced || in.halt.Halted || item.Closed || !in.githubOK {
		return item
	}
	labels := in.layers.Process.Labels
	if !in.noLabels {
		if err := in.client.AddLabel(ctx, item.Issue, labels.Claimed); err != nil {
			s.writeLog(fmt.Sprintf("issue %d: label %s was not set: %v", item.Issue, labels.Claimed, err))
			return item
		}
		if !s.dropLabel(ctx, in, item.Issue, labels.Go) {
			return item
		}
	}
	what := "works on this issue"
	if item.Update {
		what = "merges this update when its checks pass"
	} else if item.Taken {
		what = "works on this pull request"
	}
	if err := in.client.Comment(ctx, item.Issue, "The instance `"+s.me()+"` "+what+"."); err != nil {
		s.writeLog(fmt.Sprintf("issue %d: no comment written: %v", item.Issue, err))
		return item
	}
	item.Announced = true
	return item
}

// claim takes a ticket, or fails when another instance was first.
func (s *Service) claim(ctx context.Context, in stepInput, item registry.Slot) error {
	if in.view == nil {
		return nil
	}
	return s.claims.Update(ctx, in.view, []int{item.Issue}, func(_ int, claim *claims.Claim) error {
		if claim.Owner != "" && !claim.Ended || claim.Attempt >= item.Attempt {
			return claims.ErrLost
		}
		// The notice stays, so one silence gets one comment.
		*claim = claims.Claim{Owner: s.me(), Attempt: item.Attempt, Notice: claim.Notice, Command: claim.Command, Task: checkpoint(in, item)}
		// The label and the comment come next.
		claim.Begin(claims.Op{By: s.me(), Kind: claims.OpLabels})
		return nil
	})
}

// endClaim marks the claim of a finished task. It reports false while GitHub
// does not take it.
func (s *Service) endClaim(ctx context.Context, in stepInput, item registry.Slot) bool {
	if in.view == nil {
		return in.githubOK
	}
	err := s.claims.Update(ctx, in.view, []int{item.Issue}, func(_ int, claim *claims.Claim) error {
		if !s.owns(in, item) {
			return claims.ErrSkip
		}
		*claim = claims.Claim{Owner: s.me(), Attempt: item.Attempt, Generation: claim.Generation, Ended: true, Notice: claim.Notice, Command: claim.Command}
		return nil
	})
	if err != nil {
		s.writeLog(fmt.Sprintf("issue %d: the claim was not ended: %v", item.Issue, err))
	}
	return err == nil
}

// dropHandover keeps a finished task where it is.
func (s *Service) dropHandover(ctx context.Context, in stepInput, issue int) {
	if in.view == nil || in.view.Claims[issue].Handover == nil {
		return
	}
	_ = s.claims.Update(ctx, in.view, []int{issue}, func(_ int, claim *claims.Claim) error {
		if claim.Handover == nil || claim.Owner != s.me() {
			return claims.ErrSkip
		}
		claim.Handover = nil
		return nil
	})
}

// watchSilent marks the tasks of an instance that has been silent for a day,
// once for each silence, and reads transfer commands in its place.
func (s *Service) watchSilent(ctx context.Context, in stepInput) {
	if in.view == nil || in.halt.Halted || !in.view.Watches(s.me(), s.now()) {
		return
	}
	for _, number := range slices.Sorted(maps.Keys(in.view.Claims)) {
		claim := in.view.Claims[number]
		if claim.Ended || claim.Owner == s.me() || !in.view.Silent(claim.Owner, s.now()) {
			continue
		}
		issue, err := in.client.Issue(ctx, number)
		if err != nil || issue.State == "closed" {
			continue
		}
		s.noticeSilence(ctx, in, issue, claim)
		s.readTransfers(ctx, in, number, 0)
	}
}

func (s *Service) noticeSilence(ctx context.Context, in stepInput, issue github.Issue, claim claims.Claim) {
	silence := in.view.Silence(claim.Owner)
	if claim.Notice == silence {
		return
	}
	label := in.layers.Process.Labels.NeedsInput
	mark := !in.noLabels && !github.HasLabel(issue.Labels, label)
	won := false
	err := s.claims.Update(ctx, in.view, []int{issue.Number}, func(_ int, now *claims.Claim) error {
		won = false
		if now.Ended || now.Owner != claim.Owner || now.Notice == silence {
			return claims.ErrSkip
		}
		now.Notice, now.Marked, won = silence, now.Marked || mark, true
		return nil
	})
	if err != nil || !won {
		return
	}
	in = in.plain()
	if mark {
		if err := in.client.AddLabel(ctx, issue.Number, label); err != nil {
			s.writeLog(fmt.Sprintf("issue %d: label %s was not set: %v", issue.Number, label, err))
		}
	}
	s.comment(ctx, in, issue.Number, fmt.Sprintf("The instance `%s` works on this issue and has been silent since %s. The task waits for it. To give the task to another instance, comment `/transfer <instance>`. The instances are: %s.",
		claim.Owner, in.view.Instances[claim.Owner].Active.UTC().Format("2006-01-02 15:04 MST"), instanceNames(in.view)))
}

func instanceNames(view *claims.View) string {
	names := slices.Sorted(maps.Keys(view.Instances))
	return "`" + strings.Join(names, "`, `") + "`"
}

// clearMark removes the mark of a silence that is over.
func (s *Service) clearMark(ctx context.Context, in stepInput, item registry.Slot) {
	if in.view == nil || !in.view.Claims[item.Issue].Marked || in.halt.Halted {
		return
	}
	label := in.layers.Process.Labels.NeedsInput
	if item.WantLabel != label && !s.dropLabel(ctx, in, item.Issue, label) {
		return
	}
	_ = s.claims.Update(ctx, in.view, []int{item.Issue}, func(_ int, claim *claims.Claim) error {
		claim.Marked = false
		return nil
	})
}
