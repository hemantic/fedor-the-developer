package loop

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/retry"
)

const (
	blockingReview = "echo mine > stray.txt\ngit add -A\ngit commit -q -m 'By the reviewer'\necho '{\"findings\":[{\"blocking\":true,\"path\":\"work.txt\",\"line\":1,\"text\":\"Lost case.\"},{\"text\":\"A typo.\"}]}' > .dispatch/review.json\n"
	clearReview    = "echo '{\"findings\":[]}' > .dispatch/review.json\n"
)

func reviewRig(t *testing.T, review string) *rig {
	t.Helper()
	r := landRig(t, doneWork, `"review":{"enabled":true}`)
	put(t, filepath.Join(r.tools, "review"), review)
	return r
}

func (r *rig) reviews() int {
	return strings.Count(read(filepath.Join(r.tools, "launches")), "review")
}

func TestReviewFindingsGoToTheAgent(t *testing.T) {
	t.Parallel()
	r := reviewRig(t, "[ \"$(grep -c review \"$here/launches\")\" = 2 ] && "+clearReview+"[ \"$(grep -c review \"$here/launches\")\" = 1 ] || exit 0\n"+blockingReview)
	r.issue("go")
	r.until("CI", r.waits(retry.WaitCI))
	r.comment(12, "writer", "/land")
	first := r.slot().HeadSHA
	r.green("the agent fixes the findings", func() bool { return r.tasks() == 2 })
	r.contains(r.prompt(2), "**Blocking.** `work.txt:1` Lost case.")
	r.contains(r.said(), "Review of "+short(first), "- A typo.")
	r.contains(read(filepath.Join(r.tools, "review-prompt.md")), "Approved title: Fix login", "git diff origin/main...HEAD")
	r.green("the fix is reviewed and lands", r.gone)
	r.landed()
	if r.reviews() != 2 {
		t.Fatalf("%d reviews", r.reviews())
	}
	if text := r.git(r.origin, "log", "--all", "--format=%s"); strings.Contains(text, "By the reviewer") {
		t.Fatal("the reviewer's commit was published")
	}
	if text := r.git(r.checkout, "worktree", "list"); strings.Contains(text, "review-12") {
		t.Fatal(text)
	}
}

func TestReviewRoundsEndWithAPerson(t *testing.T) {
	t.Parallel()
	r := reviewRig(t, blockingReview)
	r.settings(`{"reviewRounds":2}`)
	r.issue("go")
	r.green("a person decides", r.says("still has blocking findings after 2 rounds"))
	r.contains(r.labels(), "needs-input")
	if r.pull()["draft"] != true {
		t.Fatal("a blocked change was made ready")
	}
	r.comment(12, "writer", "/land")
	r.setPull("draft", false)
	r.green("the request does not override the review", r.says("has blocking findings."))
	r.comment(12, "writer", "Drop the case.")
	r.green("a remark continues the work", func() bool { return r.tasks() == 3 })
}

func TestReviewWithoutAResult(t *testing.T) {
	t.Parallel()
	r := reviewRig(t, "exit 1\n")
	r.settings(`{"retries":{"agent-run":{"count":2}}}`)
	r.issue("go")
	r.green("the review is tried again", r.waits(retry.WaitRetry))
	r.clock = r.clock.Add(11 * time.Minute)
	r.green("a person hears about it", r.says("the review ended without a result"))
	r.contains(r.labels(), "blocked")
	if r.tasks() != 1 {
		t.Fatal("the agent of the task paid for the review")
	}
	put(t, filepath.Join(r.tools, "review"), clearReview)
	r.comment(12, "writer", "/retry")
	r.green("review", r.inReview)
}

func TestRemarkDuringReview(t *testing.T) {
	t.Parallel()
	r := reviewRig(t, "sleep 1\n"+clearReview)
	r.issue("go")
	r.green("the reviewer reads", func() bool { return r.reviews() == 1 })
	r.comment(12, "writer", "Rename it.")
	r.green("the remark goes first", func() bool { return r.tasks() == 2 })
	r.contains(r.prompt(2), "Rename it.")
}

func TestReviewWithoutCI(t *testing.T) {
	t.Parallel()
	r := newRig(t, doneWork)
	put(t, filepath.Join(r.tools, "review"), clearReview)
	r.repoFile(".fedor/process.json", `{"review":{"enabled":true}}`)
	r.until("the process is active", r.active(`{"review":{"enabled":true}}`))
	r.issue("go")
	r.until("review", r.inReview)
	if r.reviews() != 1 || r.pull()["draft"] != false {
		t.Fatalf("reviews %d, pull %v", r.reviews(), r.pull())
	}
}

func TestReviewTextOnGitHub(t *testing.T) {
	t.Parallel()
	r := newRig(t, doneWork)
	r.issue("go")
	r.until("review", r.inReview)
	number := r.pull()["number"]
	r.editGH(func(st ghState) {
		st.add("reviews", map[string]any{"id": 5, "pull": number, "author": "writer", "state": "APPROVED", "body": "Looks good."})
	})
	r.settle()
	if r.tasks() != 1 {
		t.Fatal("an approval started work")
	}
	r.editGH(func(st ghState) {
		st.add("reviews", map[string]any{"id": 6, "pull": number, "author": "writer", "state": "CHANGES_REQUESTED", "body": "Split the file."})
	})
	r.until("the agent works", func() bool { return r.tasks() == 2 })
	r.contains(r.prompt(2), "Split the file.")
}

func TestCIThatSkipsDrafts(t *testing.T) {
	t.Parallel()
	r := ciRig(t, doneWork)
	r.issue("go")
	r.until("CI", r.waits(retry.WaitCI))
	r.ci(r.slot().HeadSHA, branch12, "completed", "skipped")
	r.until("a person is asked", r.says("skips draft pull requests"))
	if r.pull()["draft"] != true {
		t.Fatal("an unchecked draft was made ready")
	}
	r.comment(12, "writer", "/retry")
	r.until("CI starts again", r.waits(retry.WaitCI))
}
