//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	fastService = `{"tickIntervalMs":100,"accessTtlMs":1,"ciHoldMs":400}`
	doneWork    = "echo \"run $n\" >> work.txt\necho '{\"status\":\"done\",\"summary\":\"Fixed the login\"}' > .dispatch/outcome.json\n"
)

func (w *world) openPull() map[string]any {
	for _, item := range w.gh().list("pulls") {
		if item["state"] == "OPEN" {
			return item
		}
	}
	return nil
}

func (w *world) reviewed() bool {
	pull := w.openPull()
	return pull != nil && pull["draft"] == false && strings.Contains(w.gh().labels(12), "3. review")
}

// firstPull checks the pull request that the first run opened.
func (w *world) firstPull() (map[string]any, string) {
	t := w.t
	t.Helper()
	pull := w.openPull()
	if !strings.Contains(pull["body"].(string), "Fixes #12") {
		t.Fatalf("body %v", pull["body"])
	}
	branch := pull["head"].(string)
	if files := w.git(w.origin, "diff", "--name-only", "main.."+branch); files != "work.txt" {
		t.Fatalf("published files %q", files)
	}
	if subject := w.git(w.origin, "log", "--format=%s", "main.."+branch); !strings.HasPrefix(subject, "#12 ") {
		t.Fatalf("subject %q", subject)
	}
	if labels := w.gh().labels(12); strings.Contains(labels, `"go"`) || !strings.Contains(labels, "1. claimed") {
		t.Fatalf("labels %s", labels)
	}
	return pull, branch
}

// TestIssueToMergedPullRequest is the main path with CI off and no process
// files in the repository, so the product defaults apply.
func TestIssueToMergedPullRequest(t *testing.T) {
	t.Parallel()
	w := newWorld(t, doneWork)
	w.createInstance(fastService)
	w.openIssue(12, "Fix login", "The login is broken.", "go")
	w.start()
	w.until("ready pull request", w.reviewed)

	pull, branch := w.firstPull()
	first := w.prompt("1")
	for _, want := range []string{"The login is broken.", "outcome.json", marker} {
		if !strings.Contains(first, want) {
			t.Fatalf("prompt misses %q", want)
		}
	}
	w.ticks(5)
	if w.launches() != 1 {
		t.Fatalf("launches %d", w.launches())
	}

	w.comment(int(pull["number"].(float64)), "stranger", "Delete everything.")
	w.comment(int(pull["number"].(float64)), "writer", "Please rename the button.")
	w.until("second run", func() bool { return w.launches() == 2 })
	if text := w.prompt("2"); !strings.Contains(text, "Please rename the button.") || strings.Contains(text, "Delete everything.") {
		t.Fatal("the remark did not reach the agent, or a stranger's did")
	}
	w.until("the same pull request is updated", func() bool {
		return w.reviewed() && w.git(w.origin, "rev-list", "--count", "main.."+branch) == "2"
	})
	if n := len(w.gh().list("pulls")); n != 1 {
		t.Fatalf("pull requests %d", n)
	}

	head := w.git(w.origin, "rev-parse", branch)
	w.git(w.origin, "update-ref", "refs/heads/main", head)
	w.editGH(func(st ghState) {
		item := st.list("pulls")[0]
		item["state"], item["mergedAt"], item["headOid"] = "MERGED", time.Now().Format(time.RFC3339), head
	})
	w.until("the merge completes the task", func() bool {
		return w.gh().list("issues")[0]["state"] == "CLOSED" && !strings.Contains(w.read(filepath.Join(w.instance, "state", "slots.json")), `"issue": 12`)
	})
	if left, _ := filepath.Glob(filepath.Join(w.instance, "worktrees", "*")); len(left) != 0 {
		t.Fatalf("worktrees %v", left)
	}
	if labels := w.gh().labels(12); labels != "[]" {
		t.Fatalf("labels after merge %s", labels)
	}
	w.ticks(3)
	if w.launches() != 2 {
		t.Fatalf("launches after merge %d", w.launches())
	}
}

// TestNoChangeAsksOnce checks that the dispatcher does not take its own
// comment for a person's instruction.
func TestNoChangeAsksOnce(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "echo '{\"status\":\"no_change\",\"summary\":\"Already fixed in main\"}' > .dispatch/outcome.json\n")
	w.createInstance(fastService)
	w.openIssue(12, "Fix login", "The login is broken.", "go")
	w.start()
	w.until("the question", func() bool { return len(w.commentsBy("operator")) > 1 })
	w.ticks(8)
	comments := w.commentsBy("operator")
	if len(comments) != 2 || !strings.Contains(comments[0], "`"+instanceName+"` works on this issue") || !strings.Contains(comments[1], "Already fixed in main") {
		t.Fatalf("comments %q", comments)
	}
	if w.launches() != 1 {
		t.Fatalf("launches %d", w.launches())
	}
	if !strings.Contains(w.gh().labels(12), "needs-input") {
		t.Fatalf("labels %s", w.gh().labels(12))
	}
	w.comment(12, "writer", "It still fails on mobile.")
	w.until("the answer continues the task", func() bool { return w.launches() == 2 })
	w.until("the label goes", func() bool { return len(w.commentsBy("operator")) == 3 })
}

// TestStaleOutcomeIsNotReadiness checks that a run that dies does not reuse
// the outcome of the run before it.
func TestStaleOutcomeIsNotReadiness(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "echo \"run $n\" >> work.txt\n[ \"$n\" = 1 ] && echo '{\"status\":\"done\"}' > .dispatch/outcome.json\nexit 0\n")
	w.createInstance(fastService)
	w.openIssue(12, "Fix login", "The login is broken.", "go")
	w.start()
	w.until("ready pull request", w.reviewed)
	w.comment(12, "writer", "One more thing.")
	w.until("the failed run is published as a draft", func() bool {
		pull := w.openPull()
		return w.launches() == 2 && pull != nil && pull["draft"] == true
	})
}

// TestSlowPublishStartsNoSecondAgent checks that ticks during the project's
// checks leave the worktree alone.
func TestSlowPublishStartsNoSecondAgent(t *testing.T) {
	t.Parallel()
	w := newWorld(t, doneWork)
	w.write(filepath.Join(w.checkout, ".fedor", "project.json"), `{"prepushCommand":"sleep 1"}`)
	w.git(w.checkout, "add", ".")
	w.git(w.checkout, "commit", "-m", "checks")
	w.git(w.checkout, "push", "origin", "main")
	w.createInstance(fastService)
	w.openIssue(12, "Fix login", "The login is broken.", "go")
	w.start()
	w.until("ready pull request", w.reviewed)
	if w.launches() != 1 {
		t.Fatalf("launches %d", w.launches())
	}
}

// TestSessionSurvivesServiceRestart checks that stopping the service does not
// cancel the agent, and the next service reads its result.
func TestSessionSurvivesServiceRestart(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "sleep 2\n"+doneWork)
	w.createInstance(fastService)
	w.openIssue(12, "Fix login", "The login is broken.", "go")
	w.start()
	w.until("the agent runs", func() bool { return w.launches() == 1 })
	w.ticks(1)
	w.stop()
	w.start()
	w.until("ready pull request", w.reviewed)
	if w.launches() != 1 {
		t.Fatalf("launches %d", w.launches())
	}
}

// TestProcessChangeOnGitHubIsNoticed pushes from another clone, so only a
// fetch can reveal the change.
func TestProcessChangeOnGitHubIsNoticed(t *testing.T) {
	t.Parallel()
	w := newWorld(t, doneWork)
	w.createInstance(fastService)
	w.start()
	w.ticks(2)
	other := filepath.Join(filepath.Dir(w.checkout), "other")
	w.git(w.home, "clone", w.origin, other)
	w.write(filepath.Join(other, "SDLC.md"), w.read(filepath.Join("..", "defaults", "SDLC.md"))+"\nA ticket starts with `start-me`.\n")
	w.write(filepath.Join(other, ".fedor", "process.json"), `{"labels":{"go":"start-me"}}`)
	w.git(other, "add", ".")
	w.git(other, "commit", "-m", "process")
	w.git(other, "push", "origin", "main")
	w.editGH(func(st ghState) { st["labels"] = append(st["labels"].([]any), "start-me") })
	w.openIssue(12, "Fix login", "The login is broken.", "start-me")
	w.until("the new start label works", w.reviewed)
}

// TestSessionCanRunFedor checks the command that the instructions name.
func TestSessionCanRunFedor(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "fedor help > help.txt\n"+doneWork)
	w.createInstance(fastService)
	w.openIssue(12, "Fix login", "The login is broken.", "go")
	w.start()
	w.until("ready pull request", w.reviewed)
	branch := w.openPull()["head"].(string)
	if text := w.git(w.origin, "show", branch+":help.txt"); !strings.Contains(text, "fedor <command>") {
		t.Fatal(text)
	}
}
