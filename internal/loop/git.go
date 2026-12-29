package loop

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/proc"
)

func git(ctx context.Context, runner proc.Runner, dir string, args ...string) (string, error) {
	result, err := runner.Run(ctx, dir, "git", args...)
	return strings.TrimRight(result.Stdout, " \r\n"), err
}

func remoteBase(base string) string { return "origin/" + base }

func writeLive(dir, name, text string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ferr.Wrap(ferr.KindIO, "live process", err)
	}
	return os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644)
}

func slugify(title string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(title) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	out := b.String()
	if len(out) > 40 {
		out = out[:40]
	}
	out = strings.Trim(out, "-")
	if out == "" {
		return "task"
	}
	return out
}

// addWorktree opens a worktree of branch. A branch that already exists, here
// or on GitHub, keeps its commits.
func addWorktree(ctx context.Context, runner proc.Runner, checkout, worktree, branch, base string) error {
	if err := os.MkdirAll(filepath.Dir(worktree), 0o755); err != nil {
		return ferr.Wrap(ferr.KindIO, "worktrees", err)
	}
	_, _ = git(ctx, runner, checkout, "worktree", "prune")
	if _, err := git(ctx, runner, checkout, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
		_, err := git(ctx, runner, checkout, "worktree", "add", worktree, branch)
		return err
	}
	head, err := branchHead(ctx, runner, checkout, branch)
	if err != nil {
		return err
	}
	start := base
	if head != "" {
		if err := fetchBranch(ctx, runner, checkout, branch); err != nil {
			return err
		}
		start = remoteBase(branch)
	}
	_, err = git(ctx, runner, checkout, "worktree", "add", "--no-track", "-b", branch, worktree, start)
	return err
}

// branchHead returns the commit of a branch on GitHub. It is empty when there is
// no such branch, and an error means that nobody knows.
func branchHead(ctx context.Context, runner proc.Runner, checkout, branch string) (string, error) {
	text, err := git(ctx, runner, checkout, "ls-remote", "--heads", "origin", "refs/heads/"+branch)
	sha, _, _ := strings.Cut(text, "\t")
	return sha, err
}

// contains reports whether a commit is part of another one.
func contains(ctx context.Context, runner proc.Runner, dir, whole, part string) bool {
	_, err := git(ctx, runner, dir, "merge-base", "--is-ancestor", part, whole)
	return err == nil
}

func hasDiff(ctx context.Context, runner proc.Runner, worktree, base string) bool {
	names, err := git(ctx, runner, worktree, "diff", "--name-only", base+"...HEAD")
	return err != nil || names != ""
}

func headSHA(ctx context.Context, runner proc.Runner, worktree string) string {
	text, _ := git(ctx, runner, worktree, "rev-parse", "HEAD")
	return text
}

func mergeBaseSHA(ctx context.Context, runner proc.Runner, worktree, base string) string {
	return mergeBase(ctx, runner, worktree, base, "HEAD")
}

func mergeBase(ctx context.Context, runner proc.Runner, dir, base, head string) string {
	text, _ := git(ctx, runner, dir, "merge-base", base, head)
	return text
}

// pushTo saves the current head under another name, past the project's hooks.
func pushTo(ctx context.Context, runner proc.Runner, worktree, branch string) error {
	_, err := git(ctx, runner, worktree, "push", "--no-verify", "origin", "+HEAD:refs/heads/"+branch)
	return err
}

// pushBranch pushes the head and returns it. When somebody else pushed to the
// branch, their commits are merged first.
func pushBranch(ctx context.Context, runner proc.Runner, worktree, branch string, skipHooks bool) (string, error) {
	head, err := pushHead(ctx, runner, worktree, branch, skipHooks)
	if err == nil {
		return head, nil
	}
	if _, fetchErr := git(ctx, runner, worktree, "fetch", "origin", branch); fetchErr != nil {
		return "", err
	}
	if _, mergeErr := git(ctx, runner, worktree, "merge", "--no-edit", "FETCH_HEAD"); mergeErr != nil {
		_, _ = git(ctx, runner, worktree, "merge", "--abort")
		return "", err
	}
	return pushHead(ctx, runner, worktree, branch, skipHooks)
}

// pushHead asks for the head before the push. A task whose commit is on GitHub
// under an unknown name would wait for its CI forever.
func pushHead(ctx context.Context, runner proc.Runner, worktree, branch string, skipHooks bool) (string, error) {
	head, err := git(ctx, runner, worktree, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	args := []string{"push", "origin", "HEAD:refs/heads/" + branch}
	if skipHooks {
		args = []string{"push", "--no-verify", "origin", "HEAD:refs/heads/" + branch}
	}
	if _, err := git(ctx, runner, worktree, args...); err != nil {
		return "", err
	}
	return head, nil
}

func fetchBranch(ctx context.Context, runner proc.Runner, checkout, branch string) error {
	_, err := git(ctx, runner, checkout, "fetch", "--quiet", "origin", "+refs/heads/"+branch+":refs/remotes/origin/"+branch)
	return err
}

// damagedAfter is how many times in a row git must fail in a worktree that
// still has its link to the repository.
const damagedAfter = 3

// damaged reports that a directory is no longer a worktree. One failed git
// command is not a proof, because the work in the directory is at stake.
func (s *Service) damaged(ctx context.Context, worktree string) bool {
	top, err := git(ctx, s.Runner, worktree, "rev-parse", "--show-toplevel")
	if err != nil {
		if _, err := git(ctx, s.Runner, s.Checkout, "rev-parse", "--git-dir"); err != nil {
			// Git works nowhere on this machine, so this says nothing about the
			// worktree.
			return false
		}
	}
	// Jobs look at worktrees too.
	s.gitMu.Lock()
	defer s.gitMu.Unlock()
	if err == nil {
		delete(s.gitFailures, worktree)
		return resolvePath(top) != resolvePath(worktree)
	}
	if _, err := os.Stat(filepath.Join(worktree, ".git")); os.IsNotExist(err) {
		return true
	}
	s.gitFailures[worktree]++
	return s.gitFailures[worktree] >= damagedAfter
}

// commitAll commits every change, if there is one. Unknown status counts as
// changed. Unfinished work skips the project's hooks, so it is never lost.
func commitAll(ctx context.Context, runner proc.Runner, worktree, subject string, hooks bool) error {
	status, err := git(ctx, runner, worktree, "status", "--porcelain")
	if err == nil && status == "" {
		return nil
	}
	if _, err := git(ctx, runner, worktree, "add", "-A"); err != nil {
		return err
	}
	args := []string{"commit", "-m", subject}
	if !hooks {
		args = append(args, "--no-verify")
	}
	result, err := runner.Run(ctx, worktree, "git", args...)
	if err != nil {
		return ferr.Wrap(ferr.KindProcess, tail(proc.Combined(result)), err)
	}
	return nil
}
