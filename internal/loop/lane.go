package loop

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/hemantic/fedor-the-developer/internal/claims"
	"github.com/hemantic/fedor-the-developer/internal/landing"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/internal/safety"
)

var errChanged = errors.New("a task of the batch changed its claim")

// openLane adds the ready tasks of other instances to the slots while the
// landing step runs. They are never saved and take no place.
func (s *Service) openLane(ctx context.Context, in stepInput, queue *landing.Queue, slots *registry.File) {
	if in.view == nil {
		return
	}
	s.forgetLostLandings(ctx, in, queue)
	for issue, claim := range in.view.Claims {
		if claim.Ended || claim.Owner == s.me() || claim.Ready == "" || claim.Handover != nil || claim.Return != nil {
			continue
		}
		task := claim.Task
		item := registry.Slot{
			Issue: issue, Attempt: claim.Attempt, Generation: claim.Generation, Holder: claim.Owner,
			Phase: phaseLanding, Wait: retry.WaitLanding, Policy: in.policy.Active.ID,
			Stored: safety.StoreAtStart(task.Title, task.Body, claim.Attempt),
			Slug:   task.Slug, Branch: task.Branch, PR: task.PR, HeadSHA: claim.Ready,
			Land: task.Land, LandSince: claim.ReadyAt, Reviewed: task.Reviewed, Taken: task.Taken, Update: task.Update,
		}
		if op, ok := landOp(claim, s.me()); ok {
			switch {
			case !op.Unknown:
				item.MergeSent = s.now()
			case s.landed(ctx, in, op.ID):
				// The owner finds the result and finishes the task.
				continue
			}
		}
		slots.Slots[registry.Key(issue)] = item
	}
}

func landOp(claim claims.Claim, by string) (claims.Op, bool) {
	i := slices.IndexFunc(claim.Ops, func(op claims.Op) bool { return op.Kind == claims.OpLand && (by == "" || op.By == by) })
	if i < 0 {
		return claims.Op{}, false
	}
	return claim.Ops[i], true
}

func (s *Service) landed(ctx context.Context, in stepInput, commit string) bool {
	_, err := git(ctx, s.Runner, s.Checkout, "merge-base", "--is-ancestor", commit, remoteBase(in.layers.Process.BaseBranch))
	return err == nil
}

// forgetLostLandings marks the landings whose process has ended before it
// wrote the answer.
func (s *Service) forgetLostLandings(ctx context.Context, in stepInput, queue *landing.Queue) {
	if s.jobs.busy(queueJob) || queue.Batch != nil && queue.Batch.State == landing.Pushing {
		return
	}
	var lost []int
	for issue, claim := range in.view.Claims {
		if op, ok := landOp(claim, s.me()); ok && !op.Unknown && !claim.Ended {
			lost = append(lost, issue)
		}
	}
	if len(lost) > 0 {
		s.settleLand(ctx, in, lost, s.me(), landing.Uncertain)
	}
}

// closeLane takes the tasks of other instances out again, and gives the
// results to their owners.
func (s *Service) closeLane(ctx context.Context, in stepInput, slots *registry.File) {
	for _, key := range slices.Sorted(maps.Keys(slots.Slots)) {
		item := slots.Slots[key]
		if item.Holder == "" {
			continue
		}
		delete(slots.Slots, key)
		if item.Return == nil {
			continue
		}
		err := s.claims.Update(ctx, in.view, []int{item.Issue}, func(_ int, claim *claims.Claim) error {
			if claim.Ended || claim.Generation != item.Generation || claim.Ready == "" {
				return claims.ErrSkip
			}
			claim.Return, claim.Ready = item.Return, ""
			return nil
		})
		if err != nil {
			s.writeLog(fmt.Sprintf("issue %d: `%s` did not get the result of the merge: %v", item.Issue, item.Holder, err))
		}
	}
}

// giveBack records what the owner of a task has to do about it.
func giveBack(item registry.Slot, kind, title, detail string) registry.Slot {
	item.Return = &claims.Return{Kind: kind, Title: title, Detail: detail}
	item.Wait = retry.WaitPerson
	return item
}

// reserve registers one landing on the claims of every task in it, or on
// none. A claim that changed since the task joined refuses all of them.
func (s *Service) reserve(ctx context.Context, in stepInput, slots *registry.File, issues []int, id string) error {
	if in.view == nil {
		return nil
	}
	return s.claims.Update(ctx, in.view, issues, func(issue int, claim *claims.Claim) error {
		item := slots.Slots[registry.Key(issue)]
		owner := item.Holder
		if owner == "" {
			owner = s.me()
		}
		if claim.Ended || claim.Handover != nil || claim.Owner != owner || claim.Generation != item.Generation ||
			item.Holder != "" && claim.Ready != item.HeadSHA {
			return errChanged
		}
		claim.Begin(claims.Op{By: s.me(), Kind: claims.OpLand, ID: id})
		return nil
	})
}

// settleLand removes the landing of one instance from some claims, or marks
// that it got no answer. The owner of a task that landed learns the commit,
// and nobody lands the task again meanwhile.
func (s *Service) settleLand(ctx context.Context, in stepInput, issues []int, by string, answer landing.Answer) {
	if in.view == nil {
		return
	}
	err := s.claims.Update(ctx, in.view, issues, func(_ int, claim *claims.Claim) error {
		op, ok := landOp(*claim, by)
		if !ok || claim.Ended {
			return claims.ErrSkip
		}
		if answer == landing.Uncertain {
			op.Unknown = true
			claim.Begin(op)
			return nil
		}
		claim.Settle(by, claims.OpLand)
		if answer == landing.Done && claim.Owner != by {
			claim.Return, claim.Ready = &claims.Return{Kind: claims.ReturnLanded, Detail: op.ID}, ""
		}
		return nil
	})
	if err != nil {
		s.writeLog("the result of a landing was not recorded: " + err.Error())
	}
}

// followLanding shows the owner that the landing instance sent the merge.
func (s *Service) followLanding(in stepInput, item registry.Slot) registry.Slot {
	if in.view == nil || item.Wait != retry.WaitLanding || !item.MergeSent.IsZero() {
		return item
	}
	op, ok := landOp(in.view.Claims[item.Issue], "")
	if !ok || op.By == s.me() || op.Unknown {
		return item
	}
	return s.sentAs(item, op.ID)
}

func (s *Service) sentAs(item registry.Slot, commit string) registry.Slot {
	item.MergeSent = s.now()
	if commit != item.HeadSHA {
		item.Candidate = commit
	}
	return item
}

// beingLanded reports that another instance still sends the merge.
func (s *Service) beingLanded(in stepInput, item registry.Slot) bool {
	if in.view == nil {
		return false
	}
	op, ok := landOp(in.view.Claims[item.Issue], "")
	return ok && op.By != s.me() && !op.Unknown
}

// takeReturn applies the answer of the landing instance to the own task.
func (s *Service) takeReturn(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	if in.view == nil || in.view.Claims[item.Issue].Return == nil || !in.baseRead {
		return item
	}
	answer := *in.view.Claims[item.Issue].Return
	if answer.Kind == claims.ReturnLanded {
		// The answer stays until the task is finished.
		if item.MergeSent.IsZero() {
			item = s.sentAs(item, answer.Detail)
		}
		return item
	}
	err := s.claims.Update(ctx, in.view, []int{item.Issue}, func(_ int, claim *claims.Claim) error {
		claim.Return, claim.Ready = nil, ""
		return nil
	})
	if err != nil || item.Wait != retry.WaitLanding {
		return item
	}
	switch answer.Kind {
	case claims.ReturnWaits:
		return s.landWaits(ctx, in, item, answer.Detail)
	case claims.ReturnStopped:
		return s.landStopped(ctx, in, item, answer.Title, answer.Detail)
	case claims.ReturnConflict:
		return s.refreshHead(ctx, in, item)
	case claims.ReturnFailed:
		return s.queueFailed(ctx, in, item, answer.Title, answer.Detail)
	case claims.ReturnMoved:
		return s.mergeMoved(ctx, in, item, answer.Detail)
	default:
		return backToReview(item, "the merge is checked again")
	}
}

// landerGone says why nobody merges at the moment.
func (s *Service) landerGone(in stepInput) string {
	if in.view == nil {
		return ""
	}
	holder := in.view.Roles[claims.RoleLanding]
	switch {
	case holder == s.me():
		return ""
	case holder == "":
		return "No instance has the role `landing`, so nobody merges."
	case in.view.Silent(holder, s.now()):
		return fmt.Sprintf("The instance `%s` merges for this repository and has been silent since %s.", holder, in.view.Instances[holder].Active.UTC().Format("2006-01-02 15:04 MST"))
	default:
		return ""
	}
}
