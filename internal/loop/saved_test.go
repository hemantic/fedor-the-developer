package loop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retain"
	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/internal/safety"
)

// personPushes adds a commit of a person to a branch on GitHub.
func (r *rig) personPushes(branch, file string) string {
	r.t.Helper()
	clone := filepath.Join(r.t.TempDir(), "person")
	r.git(filepath.Dir(clone), "clone", "-q", "-b", branch, r.origin, clone)
	r.git(clone, "config", "user.name", "writer")
	r.git(clone, "config", "user.email", "writer@example.com")
	put(r.t, filepath.Join(clone, file), file)
	r.git(clone, "add", "-A")
	r.git(clone, "commit", "-q", "-m", "by hand")
	r.git(clone, "push", "-q", "origin", "HEAD:"+branch)
	return r.git(clone, "rev-parse", "HEAD")
}

func (r *rig) branches() string {
	return r.git(r.origin, "for-each-ref", "--format=%(refname:short)", "refs/heads")
}

func TestClosedTaskKeepsTheCommitsOfAPerson(t *testing.T) {
	t.Parallel()
	for _, late := range []bool{false, true} {
		r := newRig(t, doneWork)
		r.issue("go")
		r.until("review", r.inReview)
		if late {
			put(t, filepath.Join(r.slot().Worktree, "late.txt"), "late")
		}
		head := r.personPushes(branch12, "person.txt")
		r.setIssue("state", "CLOSED")
		r.until("the task ends", r.gone)
		if r.git(r.origin, "rev-parse", branch12) != head {
			t.Fatal("the commits of the person are gone")
		}
		if text := r.git(r.checkout, "branch", "--list", branch12); text != "" {
			t.Fatal("the old local branch is left")
		}
		if saved := strings.Contains(r.branches(), branch12+"-saved"); saved != late {
			t.Fatalf("branches %s", r.branches())
		}
		if late {
			r.contains(r.git(r.origin, "ls-tree", "--name-only", branch12+"-saved"), "late.txt")
			r.contains(r.said(), "is in the branch `"+branch12+"-saved`")
		}
	}
}

func TestMergedPullWithTheCommitsOfAPerson(t *testing.T) {
	t.Parallel()
	for _, deleted := range []bool{false, true} {
		r := newRig(t, doneWork)
		r.issue("go")
		r.until("review", r.inReview)
		r.personPushes(branch12, "person.txt")
		head := r.merge()
		if deleted {
			r.git(r.origin, "update-ref", "refs/pull/"+registry.Key(int(r.gh().list("pulls")[0]["number"].(float64)))+"/head", head)
			r.git(r.origin, "update-ref", "-d", "refs/heads/"+branch12)
		}
		r.setIssue("state", "CLOSED")
		r.until("the task ends", r.gone)
		if text := r.branches(); text != "main" {
			t.Fatalf("branches %s", text)
		}
	}
}

func TestWhatGitHubHasOfTheWork(t *testing.T) {
	t.Parallel()
	for name, answers := range map[string][][2]string{
		"the branch cannot be looked up": {{"ls-remote", "!down"}},
		"the branch cannot be read":      {{"ls-remote", "theirs\tx"}, {"fetch", "!down"}},
	} {
		svc, in, item := bare(t, append(answers, [2]string{"pr list", "[]"})...)
		if svc.compareSent(bg, in, item, nil, &retain.Request{}) == nil {
			t.Fatal(name)
		}
		if svc.saveClosed(bg, in, item) == nil {
			t.Fatal(name + ", and the task ended")
		}
	}
	svc, in, item := bare(t, [2]string{"ls-remote", "same\tx"}, [2]string{"rev-parse", "same"})
	request := retain.Request{}
	noError(t, svc.compareSent(bg, in, item, []safety.Pull{{Merged: true, Head: "same"}}, &request))
	if request.PushTo != "" || request.KeepRemote {
		t.Fatalf("%+v", request)
	}
	svc.Runner = script{{"ls-remote", "theirs\tx"}, {"rev-parse", "head"}}
	noError(t, svc.compareSent(bg, in, item, nil, &request))
	if request.PushTo != "" || request.KeepRemote {
		t.Fatalf("new commits go to the branch: %+v", request)
	}
	svc.Runner = script{{"pr list", "[]"}, {"git status", " M a"}, {"git add", "!disk full"}}
	if svc.saveClosed(bg, in, item) == nil {
		t.Fatal("unsaved work was dropped")
	}
	for name, answers := range map[string][][2]string{
		branch12 + "-saved":            {{"ls-remote", ""}},
		branch12 + "-saved-1234567890": {{"ls-remote", "other\tx"}, {"merge-base", "!no"}, {"rev-parse", "1234567890"}},
	} {
		svc, _, item := bare(t, answers...)
		if got := svc.savedName(bg, item); got != name {
			t.Fatal(got)
		}
	}
}

func TestBrokenGitDamagesNothing(t *testing.T) {
	t.Parallel()
	svc, _, item := bare(t, [2]string{"git ", "!git asks for a licence"})
	for range damagedAfter + 1 {
		if svc.damaged(bg, item.Worktree) {
			t.Fatal("a worktree is damaged because git does not run")
		}
	}
	svc.Runner = script{{"--show-toplevel", "!not a repository"}}
	if !svc.damaged(bg, item.Worktree) {
		t.Fatal("the link to the repository is gone")
	}
}

func TestRescueWithoutAWorktree(t *testing.T) {
	t.Parallel()
	r := newRig(t, doneWork)
	r.issue("go")
	r.until("review", r.inReview)
	layers, err := r.svc.settings(bg, "main")
	noError(t, err)
	in, item := stepInput{layers: layers}, r.slot()
	local := func() string { return r.git(r.checkout, "branch", "--list", branch12) }

	// Everything is on GitHub.
	noError(t, os.RemoveAll(item.Worktree))
	saved, err := r.svc.rescue(bg, in, item)
	if noError(t, err); saved != "" || local() != "" {
		t.Fatalf("%q %q", saved, local())
	}
	if saved, err = r.svc.rescue(bg, in, item); err != nil || saved != "" {
		t.Fatal(saved, err)
	}

	// The branch has a commit that nobody sent.
	r.git(r.checkout, "branch", branch12, "origin/"+branch12)
	tree := filepath.Join(t.TempDir(), "tree")
	r.git(r.checkout, "worktree", "add", "-q", tree, branch12)
	put(t, filepath.Join(tree, "late.txt"), "late")
	r.git(tree, "add", "-A")
	r.git(tree, "commit", "-q", "-m", "late")
	noError(t, os.RemoveAll(tree))
	r.runner.fail["git push"] = true
	if _, err := r.svc.rescue(bg, in, item); err == nil || local() == "" {
		t.Fatal("unsent work was dropped")
	}
	r.runner.fail["git push"] = false
	saved, err = r.svc.rescue(bg, in, item)
	if noError(t, err); saved == "" || local() != "" {
		t.Fatalf("%q %q", saved, local())
	}
	r.contains(r.git(r.origin, "ls-tree", "--name-only", saved), "late.txt")
}

func TestQuestionsReachThePerson(t *testing.T) {
	t.Parallel()
	r := newRig(t, "echo '{\"status\":\"needs_input\",\"summary\":\"Which color?\"}' > .dispatch/outcome.json\n")
	r.issue("go")
	r.runner.fail["Which color?"] = true
	r.until("a person", r.waits(retry.WaitPerson))
	r.settle()
	if strings.Contains(r.said(), "Which color?") || r.slot().Unsent == "" {
		t.Fatal("the question was sent")
	}
	r.runner.fail["Which color?"] = false
	r.until("the question is there", func() bool { return strings.Contains(r.said(), "Which color?") })
	r.settle()
	if strings.Count(r.said(), "Which color?") != 1 || r.slot().Unsent != "" {
		t.Fatal("the question was asked again")
	}

	svc, in, item := bare(t, [2]string{"issue comment", "!down"})
	item.Wait, item.Unsent = retry.WaitRunning, "old"
	if after := svc.sendUnsent(bg, in, item); after.Unsent != "" {
		t.Fatal("the question is over")
	}
}
