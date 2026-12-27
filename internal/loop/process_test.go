package loop

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProcessIssue(t *testing.T) {
	t.Parallel()
	r := newRig(t, doneWork)
	r.tick()
	grow := func(label string, by float64) { r.svc.count("dispatch_ci_class_total", by, label) }
	day := func() {
		t.Helper()
		r.clock = r.clock.Add(25 * time.Hour)
		r.tick()
	}
	count := func(want int) {
		t.Helper()
		if got := len(r.gh().list("issues")); got != want {
			t.Fatalf("%d issues, want %d: %v", got, want, r.gh().list("issues"))
		}
	}
	grow("infra", 9)
	day()
	count(0)
	r.settings(`{"processIssues":true}`)
	day()
	count(0) // The first look only remembers the numbers.
	grow("infra", 4)
	grow("own", 7)
	r.tick()
	count(0)
	r.runner.fail["issue create"] = true
	day()
	count(0)
	r.runner.fail = map[string]bool{}
	r.tick()
	count(1)
	made := r.gh().list("issues")[0]
	r.contains(made["title"].(string)+made["body"].(string), "CI finds what the local checks did not", "This happened 7 times", "<!-- intake:process:largest -->")
	if r.labels() != "[]" {
		t.Fatal(r.labels())
	}
	grow("infra", 9)
	day()
	count(1) // One is open.
	r.closeAs(made["number"], "completed")
	grow("infra", 5)
	day()
	count(2)
	if r.settle(); r.tasks() != 0 {
		t.Fatal("no work starts")
	}
}

// The task that repairs the base branch must not wait for the base branch.
func TestRepairOfTheBaseBranch(t *testing.T) {
	t.Parallel()
	r := ciRig(t, doneWork)
	base := r.baseSHA()
	r.ci(base, "main", "completed", "failure")
	r.issue("go")
	r.setIssue("body", "Red.\n\n<!-- intake:broken-base:abc -->")
	r.until("a pull request", func() bool { return r.pull()["head"] != nil && r.slot().HeadSHA != "" })
	r.ci(r.slot().HeadSHA, r.slot().Branch, "completed", "failure")
	r.until("the agent repairs it", func() bool {
		r.clock = r.clock.Add(time.Minute)
		return r.tasks() == 2
	})
	if !strings.Contains(read(filepath.Join(r.tools, "prompt-2.md")), "Fix CI") {
		t.Fatal("no evidence")
	}
}

func TestWaitingTaskNamesTheIssue(t *testing.T) {
	t.Parallel()
	r := ciRig(t, doneWork)
	r.ci(r.baseSHA(), "main", "completed", "failure")
	r.issue("go")
	r.until("a pull request", func() bool { return r.pull()["head"] != nil && r.slot().HeadSHA != "" })
	r.editGH(func(st ghState) {
		st.add("issues", map[string]any{"number": 40, "title": "The checks fail on main", "body": "<!-- intake:broken-base:abc -->", "state": "OPEN", "author": "operator", "updated": time.Now()})
	})
	r.ci(r.slot().HeadSHA, r.slot().Branch, "completed", "failure")
	r.until("the link", func() bool { return strings.Contains(r.said(), "described in #40") })
	r.settle()
	if strings.Count(r.said(), "described in #40") != 1 {
		t.Fatal("said twice")
	}
}
