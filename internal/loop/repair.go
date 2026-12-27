package loop

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/hemantic/fedor-the-developer/internal/landing"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retain"
	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/internal/slot"
)

// repairWorktree moves a damaged worktree aside, and has a missing or damaged
// one made again from the branch.
func (s *Service) repairWorktree(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	if !item.Provisioned || item.Job != registry.JobNone || item.Closed || slot.ChatKeepsTask(item.Owner) {
		return item
	}
	if _, err := os.Stat(item.Worktree); err == nil {
		if !s.damaged(ctx, item.Worktree) {
			return item
		}
		if session := s.sessionOf(item); session != nil {
			if err := stopSession(session); err != nil {
				s.writeLog(err.Error())
				return item
			}
		}
		aside, err := retain.MoveAside(item.Worktree, filepath.Join(s.Dir.History(), "damaged"))
		if err != nil {
			s.writeLog(err.Error())
			return item
		}
		s.comment(ctx, in, item.Issue, "The worktree was damaged. Its files are kept on the machine in `"+aside+"`.")
	}
	item = s.dropSession(item)
	item.Provisioned = false
	if item.Wait == retry.WaitRunning {
		item.Job = registry.JobProvision
	}
	return item
}

// cleanupOrphans saves and removes worktrees that belong to no slot.
func (s *Service) cleanupOrphans(ctx context.Context, in stepInput, slots registry.File) {
	entries, err := os.ReadDir(s.Dir.Worktrees())
	if err != nil {
		return
	}
	owned := map[string]bool{repairBranch: true, landing.Branch: true}
	if state := LoadRecovery(s.Dir.Recovery()); state.Fix != nil {
		owned[state.Fix.Branch] = true
	}
	for _, item := range slots.Slots {
		owned[filepath.Base(item.Worktree)] = true
		owned[filepath.Base(s.sessionDir(item))] = true
	}
	for _, entry := range entries {
		if owned[entry.Name()] || !in.githubOK {
			continue
		}
		path := filepath.Join(s.Dir.Worktrees(), entry.Name())
		if strings.HasPrefix(entry.Name(), reviewPrefix) {
			s.dropTree(ctx, path)
			continue
		}
		if s.damaged(ctx, path) {
			_, _ = retain.MoveAside(path, filepath.Join(s.Dir.History(), "damaged"))
			continue
		}
		if _, err := retain.Finish(ctx, retain.Request{
			Checkout: s.Checkout,
			Worktree: path,
			Branch:   entry.Name(),
			Base:     in.layers.Process.BaseBranch,
			PushTo:   entry.Name() + "-saved",
			Git:      s.Runner,
			GitHubOK: true,
		}); err != nil {
			s.writeLog(fmt.Sprintf("the worktree %s stays: %v", path, err))
		}
	}
}
