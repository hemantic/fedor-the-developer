//go:build e2e

package e2e

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// check is the CI of the repository: every new head gets a green run.
func (w *world) check(branches ...string) {
	for _, branch := range branches {
		sha, err := exec.Command("git", "-C", w.origin, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch).Output()
		if err != nil {
			continue
		}
		head := strings.TrimSpace(string(sha))
		w.editGH(func(st ghState) {
			for _, run := range st.list("runs") {
				if run["sha"] == head {
					return
				}
			}
			id := st["nextId"].(float64) + 1
			st["nextId"] = id
			st.add("runs", map[string]any{"id": id, "sha": head, "branch": branch, "workflow": "Tests", "status": "completed", "conclusion": "success", "job": "check"})
		})
	}
}

// TestLandCommandMergesThroughTheQueue is the main path with CI on: the draft
// becomes ready after its checks, and fedor land merges the tested commit.
func TestLandCommandMergesThroughTheQueue(t *testing.T) {
	t.Parallel()
	w := newWorld(t, doneWork)
	w.write(filepath.Join(w.checkout, "SDLC.md"), w.read(filepath.Join("..", "defaults", "SDLC.md"))+"\nThe workflow `Tests` with the job `check` must pass.\n")
	w.write(filepath.Join(w.checkout, ".fedor", "process.json"), `{"ci":{"enabled":true,"workflow":"Tests","job":"check"}}`)
	w.git(w.checkout, "add", ".")
	w.git(w.checkout, "commit", "-m", "process")
	w.git(w.checkout, "push", "origin", "main")
	w.editGH(func(st ghState) { st["workflows"] = []string{"Tests"} })
	w.createInstance(`{"tickIntervalMs":100,"accessTtlMs":1,"ciHoldMs":400,"landingQuietMs":1000}`)
	w.openIssue(12, "Fix login", "The login is broken.", "go")
	w.start()
	w.until("the draft", func() bool { return w.openPull() != nil })
	if w.openPull()["draft"] != true {
		t.Fatal("unchecked work is not a draft")
	}
	branch := w.openPull()["head"].(string)
	w.until("the checks make it ready", func() bool {
		w.check("main", branch)
		return w.reviewed()
	})
	w.ticks(3)
	if w.git(w.origin, "branch", "--list", "merge-queue") != "" {
		t.Fatal("work landed without a command")
	}

	land := exec.Command(w.bin, "land", "12", "--instance", instanceName)
	land.Dir, land.Env = w.checkout, w.env()
	if out, err := land.CombinedOutput(); err != nil || !strings.Contains(string(out), "Issue 12 merges when") {
		t.Fatalf("%v\n%s", err, out)
	}
	w.until("the task lands", func() bool {
		w.check("main", "merge-queue")
		return w.gh().list("issues")[0]["state"] == "CLOSED" && w.gh().labels(12) == "[]"
	})
	if w.git(w.origin, "rev-parse", "main") != w.git(w.origin, "rev-parse", "merge-queue") {
		t.Fatal("main is not the tested commit")
	}
	if text := w.git(w.origin, "show", "main:work.txt"); text != "run 1" {
		t.Fatalf("landed %q", text)
	}
	if w.gh().list("pulls")[0]["state"] != "MERGED" {
		t.Fatal("GitHub does not show the merge")
	}
}
