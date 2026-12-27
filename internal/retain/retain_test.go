package retain

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/proc"
)

type liveSession struct {
	stopErr error
	ended   bool
}

func (s *liveSession) Stop(context.Context) error {
	if s.stopErr != nil {
		return s.stopErr
	}
	s.ended = true
	return nil
}

func (s *liveSession) Ended() bool { return s.ended }

type stuckSession struct{}

func (stuckSession) Stop(context.Context) error { return nil }
func (stuckSession) Ended() bool                { return false }

func TestFinishSavesAndRemoves(t *testing.T) {
	repo, worktree, branch := setupRepo(t)
	writeFile(t, filepath.Join(worktree, "change.txt"), "work")
	session := &liveSession{}
	result, err := Finish(context.Background(), Request{
		Checkout: repo,
		Worktree: worktree,
		Branch:   branch,
		Base:     "main",
		Remote:   "origin",
		Session:  session,
		Git:      proc.OS{},
		GitHubOK: true,
		RemoveLabels: func() error {
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Removed || result.KeptWorktree || result.SavedSHA == "" {
		t.Fatalf("result %#v", result)
	}
	if _, err := os.Stat(worktree); !os.IsNotExist(err) {
		t.Fatal("worktree still present")
	}
	_ = repo
}

func TestFinishKeepsWorktreeWhenGitHubDown(t *testing.T) {
	repo, worktree, branch := setupRepo(t)
	writeFile(t, filepath.Join(worktree, "change.txt"), "work")
	result, err := Finish(context.Background(), Request{
		Checkout: repo,
		Worktree: worktree,
		Branch:   branch,
		Base:     "main",
		Remote:   "origin",
		Git:      proc.OS{},
		GitHubOK: false,
	})
	if err == nil || !result.KeptWorktree {
		t.Fatalf("result %#v %v", result, err)
	}
	if _, statErr := os.Stat(worktree); statErr != nil {
		t.Fatal("worktree removed")
	}
}

func TestFinishUnknownStatusIsDirty(t *testing.T) {
	if !StatusUnknownIsDirty(ferr.New(ferr.KindProcess, "status")) {
		t.Fatal("unknown")
	}
	if StatusUnknownIsDirty(nil) {
		t.Fatal("known")
	}
}

func TestFinishStopsLiveSession(t *testing.T) {
	repo, worktree, branch := setupRepo(t)
	_, err := Finish(context.Background(), Request{
		Checkout: repo,
		Worktree: worktree,
		Branch:   branch,
		Base:     "main",
		Git:      proc.OS{},
		GitHubOK: true,
		Session:  stuckSession{},
	})
	if err == nil {
		t.Fatal("expected live session")
	}
	session := &liveSession{stopErr: ferr.New(ferr.KindProcess, "stop")}
	_, err = Finish(context.Background(), Request{
		Checkout: repo,
		Worktree: worktree,
		Branch:   branch,
		Base:     "main",
		Git:      proc.OS{},
		GitHubOK: true,
		Session:  session,
	})
	if err == nil {
		t.Fatal("expected stop error")
	}
}

func TestFinishDeletesMergedBranch(t *testing.T) {
	repo, worktree, branch := setupRepo(t)
	sha := gitOut(t, worktree, "rev-parse", "HEAD")
	runGit(t, repo, "merge", "--ff-only", branch)
	result, err := Finish(context.Background(), Request{
		Checkout:    repo,
		Worktree:    worktree,
		Branch:      branch,
		Base:        "main",
		Remote:      "origin",
		Git:         proc.OS{},
		GitHubOK:    true,
		MergedHeads: []string{sha},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Removed {
		t.Fatalf("result %#v", result)
	}
}

func TestFinishKeepsCommitAfterMerge(t *testing.T) {
	repo, worktree, branch := setupRepo(t)
	merged := gitOut(t, worktree, "rev-parse", "HEAD")
	writeFile(t, filepath.Join(worktree, "after.txt"), "later")
	result, err := Finish(context.Background(), Request{
		Checkout:    repo,
		Worktree:    worktree,
		Branch:      branch,
		Base:        "main",
		Remote:      "origin",
		Git:         proc.OS{},
		GitHubOK:    true,
		MergedHeads: []string{merged},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.BranchDeleted {
		t.Fatal("deleted branch with a commit after the merge")
	}
}

func TestMoveAside(t *testing.T) {
	root := t.TempDir()
	worktree := filepath.Join(root, "12-fix")
	if err := os.Mkdir(worktree, 0o755); err != nil {
		t.Fatal(err)
	}
	aside, err := MoveAside(worktree, filepath.Join(root, "aside"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(aside); err != nil {
		t.Fatal(err)
	}
	if _, err := MoveAside(filepath.Join(root, "missing"), filepath.Join(root, "aside")); err == nil {
		t.Fatal("missing worktree")
	}
	file := filepath.Join(root, "not-dir")
	writeFile(t, file, "x")
	if _, err := MoveAside(worktree, file); err == nil {
		t.Fatal("aside root is a file")
	}
}

func TestFinishPushFailureAndCleanTree(t *testing.T) {
	repo, worktree, branch := setupRepo(t)
	result, err := Finish(context.Background(), Request{
		Checkout: repo,
		Worktree: worktree,
		Branch:   branch,
		Base:     "no-such-base",
		Remote:   "missing-remote",
		Git:      proc.OS{},
		GitHubOK: true,
	})
	if err == nil || !result.KeptWorktree {
		t.Fatalf("push %#v %v", result, err)
	}
}

func TestFinishHeadError(t *testing.T) {
	dir := t.TempDir()
	_, err := Finish(context.Background(), Request{
		Worktree: dir,
		Branch:   "x",
		Base:     "main",
		Git:      proc.OS{},
		GitHubOK: true,
	})
	if err == nil {
		t.Fatal("expected head error")
	}
}

func setupRepo(t *testing.T) (string, string, string) {
	t.Helper()
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	remote := filepath.Join(root, "remote.git")
	if err := os.Mkdir(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "init", "--bare", remote)
	runGit(t, repo, "init")
	runGit(t, repo, "config", "user.email", "dev@example.test")
	runGit(t, repo, "config", "user.name", "Example")
	writeFile(t, filepath.Join(repo, "README.md"), "app")
	runGit(t, repo, "add", "README.md")
	runGit(t, repo, "commit", "-m", "init")
	runGit(t, repo, "branch", "-M", "main")
	runGit(t, repo, "remote", "add", "origin", remote)
	runGit(t, repo, "push", "-u", "origin", "main")
	branch := "12-fix"
	worktree := filepath.Join(root, branch)
	runGit(t, repo, "worktree", "add", "-b", branch, worktree)
	runGit(t, worktree, "config", "user.email", "dev@example.test")
	runGit(t, worktree, "config", "user.name", "Example")
	return repo, worktree, branch
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(bytesTrim(out))
}

func bytesTrim(out []byte) []byte {
	for len(out) > 0 && (out[len(out)-1] == '\n' || out[len(out)-1] == '\r') {
		out = out[:len(out)-1]
	}
	return out
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

type stubGit struct {
	fail map[string]bool
	out  map[string]string
}

func (s stubGit) LookPath(string) (string, error) { return "git", nil }

func (s stubGit) Run(_ context.Context, _, _ string, args ...string) (proc.Result, error) {
	key := strings.Join(args, " ")
	if s.fail[key] {
		return proc.Result{ExitCode: 1, Stderr: "fail"}, ferr.New(ferr.KindProcess, key)
	}
	return proc.Result{Stdout: s.out[key]}, nil
}

func TestFinishStubCleanAndCommitErrors(t *testing.T) {
	t.Parallel()

	ok := stubGit{out: map[string]string{
		"status --porcelain": "",
		"rev-parse HEAD":     "abc",
	}}
	if _, err := Finish(context.Background(), Request{Worktree: t.TempDir(), Branch: "12-fix", Base: "main", Git: ok, GitHubOK: true}); err != nil {
		t.Fatal(err)
	}
	addFail := stubGit{fail: map[string]bool{"status --porcelain": true, "add -A": true}}
	if _, err := Finish(context.Background(), Request{Worktree: t.TempDir(), Git: addFail, GitHubOK: true}); err == nil {
		t.Fatal("add")
	}
	statusFail := stubGit{fail: map[string]bool{"status --porcelain": true}, out: map[string]string{"add -A": ""}}
	if _, err := Finish(context.Background(), Request{Worktree: t.TempDir(), Git: statusFail, GitHubOK: true}); err == nil {
		t.Fatal("status after add")
	}
	headFail := stubGit{out: map[string]string{"status --porcelain": ""}, fail: map[string]bool{"rev-parse HEAD": true}}
	if _, err := Finish(context.Background(), Request{Worktree: t.TempDir(), Git: headFail, GitHubOK: true}); err == nil {
		t.Fatal("head")
	}
	commitFail := stubGit{
		fail: map[string]bool{"commit --no-verify -m unfinished work": true},
		out:  map[string]string{"status --porcelain": " M file", "add -A": ""},
	}
	if _, err := Finish(context.Background(), Request{Worktree: t.TempDir(), Git: commitFail, GitHubOK: true}); err == nil {
		t.Fatal("commit")
	}
}

func TestRetainHelpers(t *testing.T) {
	t.Parallel()

	if gitDir(Request{Worktree: "/tmp/slot"}) != "/tmp" {
		t.Fatal(gitDir(Request{Worktree: "/tmp/slot"}))
	}
	if mergedHead("abc", []string{"zzz"}) {
		t.Fatal("merged")
	}
	if !mergedHead("abc", []string{"abc"}) {
		t.Fatal("squash head")
	}
	if err := pushBranch(context.Background(), Request{Git: stubGit{}, Worktree: t.TempDir(), Branch: "b"}); err != nil {
		t.Fatal(err)
	}
	if err := deleteBranch(context.Background(), Request{Git: stubGit{fail: map[string]bool{"branch -D b": true}}, Branch: "b"}); err == nil {
		t.Fatal("delete")
	}
	if err := deleteBranch(context.Background(), Request{Git: stubGit{fail: map[string]bool{"push --no-verify origin --delete b": true}}, Branch: "b", Remote: "origin"}); err == nil {
		t.Fatal("remote delete")
	}
}

func TestCommitUnfinishedCleanAndRemoveFallback(t *testing.T) {
	dir := t.TempDir()
	git := stubGit{out: map[string]string{"status --porcelain": "", "add -A": ""}}
	if err := commitUnfinished(context.Background(), Request{Worktree: dir, Git: git}); err != nil {
		t.Fatal(err)
	}
	worktree := filepath.Join(dir, "slot")
	if err := os.Mkdir(worktree, 0o755); err != nil {
		t.Fatal(err)
	}
	req := Request{Worktree: worktree, Git: stubGit{fail: map[string]bool{"worktree remove " + worktree: true}}}
	if err := removeWorktree(context.Background(), req); err != nil {
		t.Fatal(err)
	}
}

func TestFinishRemoveWorktreeError(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "parent")
	worktree := filepath.Join(parent, "slot")
	if err := os.MkdirAll(worktree, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(parent, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(parent, 0o755) })
	git := stubGit{
		fail: map[string]bool{"worktree remove " + worktree: true},
		out:  map[string]string{"status --porcelain": "", "rev-parse HEAD": "abc", "merge-base --is-ancestor abc main": ""},
	}
	if _, err := Finish(context.Background(), Request{Worktree: worktree, Branch: "12-fix", Base: "main", Git: git, GitHubOK: true}); err == nil {
		t.Fatal("remove")
	}
}

func TestFinishDeletesSquashHead(t *testing.T) {
	repo, worktree, branch := setupRepo(t)
	sha := gitOut(t, worktree, "rev-parse", "HEAD")
	result, err := Finish(context.Background(), Request{
		Checkout:    repo,
		Worktree:    worktree,
		Branch:      branch,
		Base:        "main",
		Remote:      "origin",
		Git:         proc.OS{},
		GitHubOK:    true,
		MergedHeads: []string{sha},
	})
	if err != nil || !result.Removed {
		t.Fatalf("%#v %v", result, err)
	}
}

func TestFinishDirtyUnknownStatusCommits(t *testing.T) {
	repo, worktree, branch := setupRepo(t)
	git := proc.OS{}
	if _, err := git.Run(context.Background(), worktree, "git", "status", "--porcelain"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(worktree, "dirty.txt"), "x")
	result, err := Finish(context.Background(), Request{
		Checkout: repo,
		Worktree: worktree,
		Branch:   branch,
		Base:     "main",
		Remote:   "origin",
		Git:      git,
		GitHubOK: true,
	})
	if err != nil || !result.Removed {
		t.Fatalf("%#v %v", result, err)
	}
}

func TestMoveAsideKeepsEarlierDamage(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	seen := map[string]bool{}
	for range 3 {
		worktree := filepath.Join(root, "12-fix")
		if err := os.Mkdir(worktree, 0o755); err != nil {
			t.Fatal(err)
		}
		dest, err := MoveAside(worktree, filepath.Join(root, "damaged"))
		if err != nil || seen[dest] {
			t.Fatal(dest, err)
		}
		seen[dest] = true
	}
}

func TestSaveKeepsTheWorktree(t *testing.T) {
	t.Parallel()
	repo, worktree, branch := setupRepo(t)
	request := Request{Checkout: repo, Worktree: worktree, Branch: branch, Base: "main", PushTo: branch + "-saved", Git: proc.OS{}}
	writeFile(t, filepath.Join(worktree, "more.txt"), "x")
	if pushed, err := Save(context.Background(), request); err == nil || pushed {
		t.Fatal("GitHub was unreachable", pushed, err)
	}
	request.GitHubOK = true
	for range 2 {
		if pushed, err := Save(context.Background(), request); err != nil || !pushed {
			t.Fatal(pushed, err)
		}
	}
	if _, err := os.Stat(filepath.Join(worktree, "more.txt")); err != nil {
		t.Fatal(err)
	}
	text, err := proc.OS{}.Run(context.Background(), repo, "git", "ls-remote", "origin", "refs/heads/"+branch+"-saved")
	if err != nil || text.Stdout == "" {
		t.Fatal(text, err)
	}
}
