package loop

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/access"
	"github.com/hemantic/fedor-the-developer/internal/github"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/safety"
	"github.com/hemantic/fedor-the-developer/internal/sdlc"
)

// look is what the comments of an open issue or pull request said when it
// changed last.
type look struct {
	at      time.Time
	command string
	comment int
	// when is the time of the command.
	when time.Time
}

// heldBack says why a ticket is not free: it is assigned to somebody else, or
// an open issue blocks it. It writes nothing to GitHub.
func (s *Service) heldBack(ctx context.Context, in stepInput, issue github.Issue) string {
	if me := s.github.Account().Name; len(issue.Assignees) > 0 && (me == "" || !slices.Contains(issue.Assignees, me)) {
		return "assigned to @" + strings.Join(issue.Assignees, ", @")
	}
	if issue.Blockers == 0 {
		return ""
	}
	names, err := in.client.BlockedBy(ctx, issue.Number)
	if err != nil || len(names) < issue.Blockers {
		names = append(names, "an issue that this account cannot read")
	}
	return "blocked by " + strings.Join(names, ", ")
}

// signalled reports that a ready signal stands on a ticket that is not taken
// now. The access of its author is checked when the ticket is taken.
func (s *Service) signalled(ctx context.Context, in stepInput, issue github.Issue, startSeen int) bool {
	if !in.noLabels && github.HasLabel(issue.Labels, in.layers.Process.Labels.Go) {
		return true
	}
	_, started := s.startedByComment(ctx, in, issue, startSeen)
	return started
}

// asked looks for the first of some commands that a writer gave after the
// comment seen. An entry that did not change since the last look is not read
// again.
func (s *Service) asked(ctx context.Context, in stepInput, entry github.Issue, seen int, commands ...string) look {
	if last, ok := s.scanned[entry.Number]; ok && last.at.Equal(entry.UpdatedAt) {
		if last.comment <= seen {
			return look{}
		}
		return last
	}
	comments, err := in.client.Comments(ctx, entry.Number)
	if err != nil {
		return look{}
	}
	found := look{at: entry.UpdatedAt}
	for _, comment := range comments {
		i := slices.IndexFunc(commands, func(command string) bool { return isCommand(comment, command) })
		if comment.ID <= seen || i < 0 {
			continue
		}
		verdict := s.writer(ctx, in, comment.Author)
		if verdict == safety.VerdictWait {
			return look{}
		}
		if verdict == safety.VerdictIgnore {
			continue
		}
		fresh, known := s.afterReopening(ctx, in, entry.Number, comment.CreatedAt)
		if !known {
			return look{}
		}
		if fresh {
			found.command, found.comment, found.when = commands[i], comment.ID, comment.CreatedAt
			break
		}
	}
	s.scanned[entry.Number] = found
	return found
}

func (s *Service) afterReopening(ctx context.Context, in stepInput, issue int, at time.Time) (fresh, known bool) {
	events, err := in.client.Events(ctx, issue)
	return err == nil && !at.Before(access.ReopenedAt(events)), err == nil
}

// recordedPass returns the identity of this repository when a person chose
// the minimal setup on this machine and its first pass has not begun.
func (s *Service) recordedPass(ctx context.Context, in stepInput) string {
	runs := registry.LoadFirstRuns(s.Home)
	if !slices.Contains(slices.Collect(maps.Values(runs)), sdlc.AuthRecorded) {
		return ""
	}
	id, err := in.client.RepositoryID(ctx)
	if err != nil || runs[id] != sdlc.AuthRecorded {
		return ""
	}
	return id
}

// firstPass opens the one inventory of the issues that stood open at a minimal
// setup, and drops what must not start from it any more. It returns nil when
// there is no pass.
func (s *Service) firstPass(ctx context.Context, in stepInput, open []github.Issue, slots registry.File) *registry.Inventory {
	pass, err := registry.LoadInventory(s.Dir.Inventory())
	if err != nil {
		s.writeLog("the first pass stands still: " + err.Error())
		return nil
	}
	if pass.Repository == "" {
		id := s.recordedPass(ctx, in)
		if id == "" {
			return nil
		}
		pass = registry.Inventory{Repository: id, Cutoff: s.now(), Issues: map[string]registry.Disposition{}}
		for _, issue := range open {
			if !issue.Pull && issue.CreatedAt.Before(pass.Cutoff) {
				pass.Issues[registry.Key(issue.Number)] = registry.Disposition{Status: registry.PassPending}
			}
		}
		if !s.savePass(&pass) {
			return nil
		}
	}
	if !pass.Consumed {
		if err := registry.ConsumeFirstRun(s.Home, pass.Repository); err != nil {
			s.writeLog(err.Error())
			return nil
		}
		pass.Consumed = true
	}
	s.settlePass(in, &pass, open, slots)
	s.savePass(&pass)
	return &pass
}

func (s *Service) savePass(pass *registry.Inventory) bool {
	err := registry.SaveInventory(s.Dir.Inventory(), *pass)
	s.logFailure(err)
	return err == nil
}

// settlePass records what became of the issues since the last look. A task
// that was claimed right before a crash is found here.
func (s *Service) settlePass(in stepInput, pass *registry.Inventory, open []github.Issue, slots registry.File) {
	minimal := isDefaultPair(in.policy.Active.SDLC, in.policy.Text)
	taken := map[string]bool{}
	if in.view != nil {
		for number, claim := range in.view.Claims {
			taken[registry.Key(number)] = !claim.Ended
		}
	}
	for key := range pass.Issues {
		if !pass.Waits(key) {
			continue
		}
		switch {
		case slots.Attempts[key] > 0:
			pass.Set(key, registry.PassAdmitted, "")
		case taken[key]:
			pass.Set(key, registry.PassSkipped, "claimed")
		case !minimal:
			pass.Set(key, registry.PassSkipped, "the process changed")
		case !slices.ContainsFunc(open, func(issue github.Issue) bool { return registry.Key(issue.Number) == key }):
			pass.Set(key, registry.PassSkipped, "closed")
		}
	}
}

// passAdmits reports whether the first pass starts this issue. An issue whose
// links are not known does not start.
func (s *Service) passAdmits(ctx context.Context, in stepInput, pass *registry.Inventory, issue github.Issue) bool {
	key := registry.Key(issue.Number)
	if pass == nil || !pass.Waits(key) {
		return false
	}
	linked, err := in.client.Linked(ctx, issue.Number)
	switch {
	case err != nil:
		pass.Set(key, registry.PassUnchecked, err.Error())
	case linked:
		pass.Set(key, registry.PassSkipped, "a branch or a pull request is linked to it")
	default:
		return true
	}
	return false
}

// passHolds records why the first pass leaves an issue out for good.
func passHolds(pass *registry.Inventory, issue int, reason string) {
	if key := registry.Key(issue); pass != nil && pass.Waits(key) {
		pass.Set(key, registry.PassSkipped, reason)
	}
}

func skipText(issue int, err error) string {
	return fmt.Sprintf("issue %d was not claimed: %v", issue, err)
}
