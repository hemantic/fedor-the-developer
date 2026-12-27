package loop

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/claims"
	"github.com/hemantic/fedor-the-developer/internal/github"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/internal/safety"
)

// propose opens a pull request of somebody else with one file.
func (r *rig) propose(number int, author, branch, file, text string) string {
	r.t.Helper()
	head := r.authorPush(branch, file, text)
	r.editGH(func(st ghState) {
		st.add("pulls", map[string]any{"number": number, "title": "Add a page", "body": "The page is new.", "head": branch, "base": "main", "state": "OPEN", "author": author, "updated": time.Now()})
	})
	return head
}

// authorPush commits to a branch from a clone of its own.
func (r *rig) authorPush(branch, file, text string) string {
	r.t.Helper()
	clone := filepath.Join(filepath.Dir(r.tools), "author")
	if read(filepath.Join(clone, "README.md")) == "" {
		r.git(r.tools, "clone", "-q", r.origin, clone)
		r.git(clone, "config", "user.name", "author")
		r.git(clone, "config", "user.email", "a@example.com")
	}
	r.git(clone, "fetch", "-q", "origin")
	start := "origin/main"
	if r.git(clone, "ls-remote", "origin", "refs/heads/"+branch) != "" {
		start = "origin/" + branch
	}
	r.git(clone, "checkout", "-q", "-B", "work", start)
	put(r.t, filepath.Join(clone, file), text)
	r.git(clone, "add", "-A")
	r.git(clone, "commit", "-q", "-m", "By the author: "+file)
	r.git(clone, "push", "-q", "origin", "HEAD:refs/heads/"+branch)
	return r.git(clone, "rev-parse", "HEAD")
}

func (r *rig) contained(commit, branch string) bool {
	_, err := git(bg, r.svc.Runner, r.origin, "merge-base", "--is-ancestor", commit, branch)
	return err == nil
}

func TestTakeAPullRequest(t *testing.T) {
	t.Parallel()
	r := landRig(t, "cp \"$prompt\" \"$here/last\"\n"+ownFile, "")
	first := r.propose(30, "stranger", "feature/page", "page.txt", "one\n")
	// The author has the branch open in the checkout of this machine.
	r.git(r.checkout, "fetch", "-q", "origin")
	r.git(r.checkout, "checkout", "-q", "-b", "feature/page", "origin/feature/page")
	r.comment(30, "stranger", "/take")
	r.settle()
	if len(r.slots()) != 0 {
		t.Fatal("somebody without write access handed it over")
	}
	r.comment(30, "writer", "/take")
	r.until("it is taken", r.tasked(30))
	r.until("its checks", func() bool { return r.slotOf("30").Wait == retry.WaitCI })
	r.contains(r.said(), "works on this pull request")
	if r.tasks() != 0 {
		t.Fatal("an agent ran without work for it")
	}
	r.ci(first, "feature/page", "completed", "failure")
	r.clock = r.clock.Add(time.Hour)
	r.until("the repair is due", func() bool { r.clock = r.clock.Add(time.Minute); return r.tasks() == 1 })
	r.contains(read(filepath.Join(r.tools, "last")), "pull request #30", "Fix CI", "do not rewrite its history", "Add a page")
	r.until("the repair is published", func() bool { item := r.slotOf("30"); return item.Wait == retry.WaitCI && item.HeadSHA != first })
	second := r.authorPush("feature/page", "more.txt", "two\n")
	r.until("the new commit is seen", func() bool { return r.slotOf("30").HeadSHA == second })
	r.green("review", func() bool { return r.slotOf("30").Phase == phaseReview })
	r.comment(30, "writer", "Add one more word.")
	third := r.authorPush("feature/page", "third.txt", "three\n")
	r.until("the remark is worked on", func() bool { return r.tasks() == 2 })
	r.contains(read(filepath.Join(r.tools, "last")), "Add one more word.", "The page is new.")
	r.green("ready again", func() bool { return r.slotOf("30").Phase == phaseReview })
	for _, commit := range []string{first, second, third} {
		if !r.contained(commit, "feature/page") {
			t.Fatal("a commit of the author is gone")
		}
	}
	r.comment(30, "writer", "/take")
	r.until("it is told once", r.says("already belongs to the task #30"))
	r.comment(30, "writer", "/land")
	r.green("it lands", func() bool { return len(r.slots()) == 0 })
	if !r.contained(third, "main") || r.git(r.origin, "for-each-ref", "refs/heads/feature/page") == "" {
		t.Fatal("the branch of the author did not land or is gone")
	}
	if r.git(r.checkout, "rev-parse", "feature/page") != first || r.git(r.checkout, "branch", "--list", "take-*") != "" {
		t.Fatal("the local branches are wrong")
	}
}

func TestTakeSaysNo(t *testing.T) {
	t.Parallel()
	for field, want := range map[string]string{"fork": "comes from a fork", "base": "goes to `next`"} {
		r := newRig(t, doneWork)
		r.propose(30, "stranger", "page", "page.txt", "one\n")
		if field == "fork" {
			r.setPull("fork", true)
		} else {
			r.setPull("base", "next")
		}
		r.comment(30, "writer", "/take")
		r.until("the answer", r.says(want))
		r.settle()
		if strings.Count(r.said(), "does not take") != 1 || len(r.slots()) != 0 || r.tasks() != 0 {
			t.Fatal(r.said())
		}
	}

	// GitHub closes it between two requests, and does not answer another time.
	r := newRig(t, doneWork)
	r.propose(30, "stranger", "page", "page.txt", "one\n")
	r.comment(30, "writer", "/take")
	r.runner.fail["pr view 30"] = true
	r.tick()
	r.runner.fail["pr view 30"] = false
	r.runner.before = func(call string) {
		if strings.Contains(call, "pr view 30") {
			r.setPull("state", "CLOSED")
		}
	}
	r.until("the answer", r.says("it is closed"))
}

func TestTakenWorkWaitsForAPlaceAndEndsWithThePullRequest(t *testing.T) {
	t.Parallel()
	r := newRig(t, "cp \"$prompt\" \"$here/last\"\n"+waitingWork)
	put(t, r.svc.Dir.Claiming(), `{"paused":true}`)
	r.propose(30, "stranger", "page", "page.txt", "one\n")
	r.setPull("merge", github.MergeDirty)
	// The base branch changed the same file.
	r.repoFile("page.txt", "other\n")
	r.comment(30, "writer", "/take")
	r.until("it waits", func() bool { return r.skips() == "30 claiming is paused false" })
	put(t, r.svc.Dir.Claiming(), `{}`)
	r.until("the conflict goes to the agent", func() bool { r.clock = r.clock.Add(time.Minute); return r.tasks() == 1 })
	r.until("its prompt is there", func() bool {
		return strings.Contains(read(filepath.Join(r.tools, "last")), "stopped with a conflict")
	})
	r.until("the agent writes", func() bool { return read(filepath.Join(r.slotOf("30").Worktree, "work.txt")) != "" })
	r.setPull("state", "CLOSED")
	r.until("the task ends", func() bool { return len(r.slots()) == 0 })
	if refs := r.git(r.origin, "for-each-ref", "--format=%(refname)", "refs/heads"); !strings.Contains(refs, "refs/heads/page\n") || !strings.Contains(refs, "page-example-app-abc123-0") {
		t.Fatalf("the unsent work or the branch is gone: %s", refs)
	}
	r.setPull("state", "OPEN")
	r.setPull("merge", "")
	r.event("x", "", "")
	r.comment(30, "writer", "/take")
	r.until("a second time", r.tasked(30))
	if r.slotOf("30").Attempt != 2 {
		t.Fatalf("%+v", r.slotOf("30"))
	}
}

func TestMergeAuthorLeavesAConflictToTheAgent(t *testing.T) {
	t.Parallel()
	r := newRig(t, doneWork)
	r.propose(30, "stranger", "page", "page.txt", "one\n")
	r.comment(30, "writer", "/take")
	r.until("it is ready", func() bool { return r.slotOf("30").Phase == phaseReview })
	item := r.slotOf("30")
	put(t, filepath.Join(item.Worktree, "page.txt"), "mine\n")
	r.git(item.Worktree, "commit", "-qam", "mine")
	r.authorPush("page", "page.txt", "theirs\n")
	if after := r.svc.mergeAuthor(bg, item); !strings.Contains(after.Inbox, "Finish that merge first") {
		t.Fatal(after.Inbox)
	}
}

func dependabot(t *testing.T, mode string) *rig {
	r := landRig(t, doneWork, `"landing":{"mode":"`+mode+`"},"ship":{"dependabotLockfileOnly":true,"forbiddenPathPrefixes":["config/"],"testPathPrefixes":["tests/"],"dependencyFiles":["go.sum","go.mod"]}`)
	r.propose(31, github.Dependabot, "dependabot/go/x", "go.sum", "x v2\n")
	return r
}

func TestDependabotLandsOnCommand(t *testing.T) {
	t.Parallel()
	r := dependabot(t, "command")
	r.settle()
	if len(r.slots()) != 0 {
		t.Fatal("nobody asked")
	}
	r.comment(31, "stranger", "/land")
	r.settle()
	if len(r.slots()) != 0 {
		t.Fatal("somebody without write access asked")
	}
	r.comment(31, "writer", "/land")
	r.green("it lands", func() bool { return len(r.slots()) == 0 && r.git(r.origin, "ls-tree", "main", "go.sum") != "" })
	r.contains(r.said(), "merges this update")
	for _, call := range r.gh()["calls"].([]any) {
		if strings.HasPrefix(call.(string), "pr merge") {
			t.Fatal("it went past the queue")
		}
	}
	if r.tasks() != 0 {
		t.Fatal("an agent worked on it")
	}

	// The label asks too.
	r = dependabot(t, "command")
	r.editGH(func(st ghState) {
		st.add("events", map[string]any{"issue": 31, "event": "labeled", "actor": "writer", "label": "land", "at": time.Now()})
	})
	r.setPull("labels", []string{"land"})
	r.green("it lands", func() bool { return len(r.slots()) == 0 && r.git(r.origin, "ls-tree", "main", "go.sum") != "" })
}

func TestDependabotLandsByItselfWithinTheGate(t *testing.T) {
	t.Parallel()
	r := dependabot(t, "auto")
	r.green("it lands", func() bool { return r.git(r.origin, "ls-tree", "main", "go.sum") != "" })

	r = dependabot(t, "auto")
	r.authorPush("dependabot/go/x", "go.mod", "x v2\n")
	r.authorPush("dependabot/go/x", "main.go", "package main\n")
	r.until("a person decides", r.says("`main.go` is not a dependency file"))
	r.contains(r.said(), "`go.mod` is not a lock file", "Comment `/land`")
}

func TestDependabotThatFails(t *testing.T) {
	t.Parallel()
	r := dependabot(t, "command")
	r.comment(31, "writer", "/land")
	r.until("its checks", func() bool { return r.slotOf("31").Wait == retry.WaitCI })
	r.setPull("editor", "dependabot[bot]")
	r.setPull("title", "Bump x again")
	r.comment(31, "writer", "@dependabot recreate")
	r.ci(r.slotOf("31").HeadSHA, "dependabot/go/x", "completed", "failure")
	r.until("it leaves the queue", r.says("The checks of the update did not pass"))
	r.contains(r.said(), "Comment `/take`")
	r.settle()
	if r.tasks() != 0 || !r.slotOf("31").LandStop {
		t.Fatal("an agent worked on it")
	}
	// The bot makes it again, and the request still stands.
	next := r.authorPush("dependabot/go/x", "go.sum", "x v3\n")
	r.until("the new head is checked", func() bool { return r.slotOf("31").HeadSHA == next && r.slotOf("31").Wait == retry.WaitCI })
	r.setPull("merge", github.MergeDirty)
	r.green("it conflicts", r.says("does not fit the base branch"))
	r.setPull("merge", "")
	r.comment(31, "writer", "/take")
	r.until("an agent may work now", func() bool {
		item := r.slotOf("31")
		return !item.Update && item.Provisioned && item.Wait == retry.WaitCI
	})
	r.comment(31, "writer", "Try another version.")
	r.until("it does", func() bool { return r.tasks() == 1 })
}

// A pull request that is older than the workflow has no run at all.
func TestDependabotWithoutARun(t *testing.T) {
	t.Parallel()
	r := dependabot(t, "command")
	r.comment(31, "writer", "/land")
	r.until("its checks", func() bool { return r.slotOf("31").Wait == retry.WaitCI })
	r.until("the way on is named", func() bool {
		r.clock = r.clock.Add(time.Minute)
		return strings.Contains(r.said(), "The checks of the update did not run")
	})
	r.contains(r.said(), "older than the workflow", "`Update branch`")
	if strings.Contains(r.said(), "Run 0") {
		t.Fatal(r.said())
	}
}

func TestDependabotFailsInTheQueue(t *testing.T) {
	t.Parallel()
	r := dependabot(t, "command")
	r.comment(31, "writer", "/land")
	r.until("its checks", func() bool { return r.slotOf("31").Wait == retry.WaitCI })
	r.ci(r.slotOf("31").HeadSHA, "dependabot/go/x", "completed", "success")
	r.until("the batch", r.testing(31))
	r.until("it is tested", func() bool {
		if batch := r.batch(); batch.Candidate != "" {
			r.ci(batch.Candidate, "fedor-merge-queue", "completed", "failure")
		}
		return r.says("failed in the merge queue")()
	})
	if r.slotOf("31").Phase != phaseReview || r.tasks() != 0 {
		t.Fatalf("%+v", r.slotOf("31"))
	}
}

func TestPullsOfOtherInstances(t *testing.T) {
	t.Parallel()
	a := newRig(t, waitingWork)
	b := a.beside("second", `{"takeLabels":["ui"]}`)
	together("they know each other", func() bool { return len(a.shared().Instances) == 2 }, a, b)
	a.propose(30, "stranger", "page", "page.txt", "one\n")
	a.setPull("labels", []string{"ui"})
	a.comment(30, "writer", "/take")
	together("the specialist takes it", func() bool { return b.slotOf("30").Announced }, a, b)
	a.tick()
	a.comment(30, "writer", "/transfer "+a.name)
	together("the task moves", func() bool { return a.slotOf("30").Provisioned }, a, b)
	if item := a.slotOf("30"); !item.Taken || filepath.Base(item.Worktree) != "take-30" || len(b.slots()) != 0 {
		t.Fatalf("%+v", item)
	}
	update := registry.Slot{Issue: 31, Taken: true, Update: true}
	if !checkpoint(stepInput{}, update).Update {
		t.Fatal("the next owner does not know that it is an update")
	}
	a.finish()
}

func TestPullRequestsThatCannotBeTakenNow(t *testing.T) {
	t.Parallel()
	entry := github.Issue{Number: 31, Pull: true}
	view := `{"number":31,"state":"OPEN","baseRefName":"main","headRefName":"page","headRefOid":"abc"}`
	for name, answers := range map[string]script{
		"unread": {{"pr view", "!down"}}, "comments": {{"pr view", view}, {"/events", "[]"}, {"graphql", "{}"}, {"comments", "!down"}},
		"closed": {{"pr view", strings.Replace(view, "OPEN", "CLOSED", 1)}},
	} {
		svc, in, _ := bare(t, answers...)
		in.layers.Process.BaseBranch = "main"
		slots := &registry.File{Slots: map[string]registry.Slot{}, Attempts: map[string]int{}, StartSeen: map[string]int{}}
		svc.takeUpdate(bg, in, entry, slots, true)
		if name != "closed" {
			svc.take(bg, in, entry, slots, look{})
		}
		if len(slots.Slots) != 0 {
			t.Fatal(name)
		}
		if name == "comments" {
			svc.logged(t, "issue 31 was not claimed")
		}
	}
}

func TestGitHubMayLagBehindTheLastPush(t *testing.T) {
	t.Parallel()
	r := newRig(t, doneWork)
	old := r.propose(30, "stranger", "page", "page.txt", "one\n")
	head := r.authorPush("page", "page.txt", "two\n")
	r.git(r.checkout, "fetch", "-q", "origin")
	item := registry.Slot{Issue: 30, PR: 30, Taken: true, Branch: "page", HeadSHA: head, Wait: retry.WaitCI}
	if got := r.svc.followAuthor(bg, stepInput{}, item, safety.Pull{Number: 30, Open: true, Head: old}); got.HeadSHA != head {
		t.Fatal("an older head replaced the last push")
	}
}

func TestAnUpdateMovesWithoutAWorktree(t *testing.T) {
	t.Parallel()
	svc, _, _ := bare(t)
	item := svc.carried(31, claims.Claim{Task: claims.Task{Branch: "dependabot/x", Taken: true, Update: true, Phase: phaseReview}})
	if item.Job != registry.JobNone || !item.Update {
		t.Fatalf("%+v", item)
	}
}
