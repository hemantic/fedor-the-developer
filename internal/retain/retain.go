package retain

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/proc"
	"github.com/hemantic/fedor-the-developer/internal/safety"
)

// Session is the harness run that owns a worktree.
type Session interface {
	Stop(ctx context.Context) error
	Ended() bool
}

// Request is one finish of a slot worktree.
type Request struct {
	Checkout     string
	Worktree     string
	Branch       string
	Base         string
	Remote       string
	Subject      string
	PushTo       string
	MergedHeads  []string
	Session      Session
	Git          proc.Runner
	GitHubOK     bool
	RemoveLabels func() error
	// KeepRemote leaves the branch on the remote, whatever it holds.
	KeepRemote bool
}

// Result is what finish kept or removed.
type Result struct {
	// Pushed means that the work went to PushTo or the branch.
	Pushed        bool
	Removed       bool
	BranchDeleted bool
	KeptWorktree  bool
	SavedSHA      string
	Message       string
}

// Finish stops the session, saves work, and removes the worktree. Every
// cleanup path uses this function.
func Finish(ctx context.Context, req Request) (Result, error) {
	if err := stopSession(ctx, req.Session); err != nil {
		return Result{KeptWorktree: true, Message: err.Error()}, err
	}
	sha, pushed, err := save(ctx, req)
	if err != nil {
		return Result{KeptWorktree: true, SavedSHA: sha, Message: err.Error()}, err
	}
	if err := removeWorktree(ctx, req); err != nil {
		return Result{KeptWorktree: true, SavedSHA: sha, Message: err.Error()}, err
	}
	if req.RemoveLabels != nil {
		_ = req.RemoveLabels()
	}
	deleted := false
	if !pushed && !req.KeepRemote {
		deleted = deleteBranch(ctx, req) == nil
	}
	return Result{Removed: true, BranchDeleted: deleted, SavedSHA: sha, Pushed: pushed}, nil
}

// Save commits and pushes the work of a worktree and keeps the worktree. It
// reports whether there was something to push. The session must have ended.
func Save(ctx context.Context, req Request) (bool, error) {
	_, pushed, err := save(ctx, req)
	return pushed, err
}

func save(ctx context.Context, req Request) (string, bool, error) {
	if isDirty(ctx, req) {
		if err := commitUnfinished(ctx, req); err != nil {
			return "", false, err
		}
	}
	sha, err := headSHA(ctx, req)
	if err != nil {
		return "", false, err
	}
	if reachableFromBase(ctx, req, sha) || mergedHead(sha, req.MergedHeads) {
		return sha, false, nil
	}
	if !req.GitHubOK {
		return sha, false, ferr.New(ferr.KindProcess, "GitHub is unreachable; worktree kept")
	}
	if err := pushBranch(ctx, req); err != nil {
		return sha, false, err
	}
	return sha, true, nil
}

func stopSession(ctx context.Context, session Session) error {
	if session == nil {
		return nil
	}
	if err := session.Stop(ctx); err != nil {
		return err
	}
	if !session.Ended() {
		return ferr.New(ferr.KindConflict, "session is still live")
	}
	return nil
}

func isDirty(ctx context.Context, req Request) bool {
	result, err := req.Git.Run(ctx, req.Worktree, "git", "status", "--porcelain")
	if err != nil {
		return true
	}
	return strings.TrimSpace(result.Stdout) != ""
}

func commitUnfinished(ctx context.Context, req Request) error {
	if _, err := req.Git.Run(ctx, req.Worktree, "git", "add", "-A"); err != nil {
		return err
	}
	status, err := req.Git.Run(ctx, req.Worktree, "git", "status", "--porcelain")
	if err != nil {
		return err
	}
	if strings.TrimSpace(status.Stdout) == "" {
		return nil
	}
	subject := req.Subject
	if subject == "" {
		subject = safety.UnfinishedSubject
	}
	_, err = req.Git.Run(ctx, req.Worktree, "git", "commit", "--no-verify", "-m", subject)
	return err
}

func headSHA(ctx context.Context, req Request) (string, error) {
	result, err := req.Git.Run(ctx, req.Worktree, "git", "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(result.Stdout), nil
}

func reachableFromBase(ctx context.Context, req Request, sha string) bool {
	for _, base := range []string{remoteName(req) + "/" + req.Base, req.Base} {
		if _, err := req.Git.Run(ctx, req.Worktree, "git", "merge-base", "--is-ancestor", sha, base); err == nil {
			return true
		}
	}
	return false
}

func pushBranch(ctx context.Context, req Request) error {
	target := req.PushTo
	if target == "" {
		target = req.Branch
	}
	_, err := req.Git.Run(ctx, req.Worktree, "git", "push", "--no-verify", remoteName(req), "HEAD:refs/heads/"+target)
	return err
}

func remoteName(req Request) string {
	if req.Remote == "" {
		return "origin"
	}
	return req.Remote
}

func removeWorktree(ctx context.Context, req Request) error {
	_, err := req.Git.Run(ctx, gitDir(req), "git", "worktree", "remove", req.Worktree)
	if err == nil {
		return nil
	}
	if err := os.RemoveAll(req.Worktree); err != nil {
		return err
	}
	_, _ = req.Git.Run(ctx, gitDir(req), "git", "worktree", "prune")
	return nil
}

func gitDir(req Request) string {
	if req.Checkout != "" {
		return req.Checkout
	}
	return filepath.Dir(req.Worktree)
}

func mergedHead(sha string, heads []string) bool {
	for _, head := range heads {
		if head == sha {
			return true
		}
	}
	return false
}

func deleteBranch(ctx context.Context, req Request) error {
	if _, err := req.Git.Run(ctx, gitDir(req), "git", "branch", "-D", req.Branch); err != nil {
		return err
	}
	_, err := req.Git.Run(ctx, gitDir(req), "git", "push", "--no-verify", remoteName(req), "--delete", req.Branch)
	return err
}

// MoveAside moves a damaged worktree instead of deleting it.
func MoveAside(worktree, asideRoot string) (string, error) {
	if err := os.MkdirAll(asideRoot, 0o755); err != nil {
		return "", ferr.Wrap(ferr.KindIO, "aside directory", err)
	}
	dest := filepath.Join(asideRoot, filepath.Base(worktree)+".damaged")
	for n := 2; ; n++ {
		if _, err := os.Stat(dest); err != nil {
			break
		}
		dest = filepath.Join(asideRoot, fmt.Sprintf("%s.damaged-%d", filepath.Base(worktree), n))
	}
	if err := os.Rename(worktree, dest); err != nil {
		return "", ferr.Wrap(ferr.KindIO, "move damaged worktree", err)
	}
	return dest, nil
}

// StatusUnknownIsDirty reports the retention rule for a failed git status.
func StatusUnknownIsDirty(statusErr error) bool {
	return statusErr != nil
}
