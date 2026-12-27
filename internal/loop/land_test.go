package loop

import (
	"fmt"
	"maps"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/landing"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
)

// ownFile makes every task change a file of its own.
const ownFile = "touch \"file-$(basename \"$PWD\").txt\"\necho '{\"status\":\"done\",\"summary\":\"Done\"}' > .dispatch/outcome.json\n"

// landRig is a repository with CI on and one of the landing settings.
func landRig(t *testing.T, behaviour, settings string) *rig {
	t.Helper()
	r := ciRig(t, behaviour)
	if settings != "" {
		r.process(settings)
	}
	r.editGH(func(st ghState) { st["mergeCommits"] = true })
	r.ci(r.baseSHA(), "main", "completed", "success")
	return r
}

// process changes process.json on main and waits until it is active.
func (r *rig) process(settings string) {
	r.t.Helper()
	r.git(r.checkout, "pull", "-q", "origin", "main")
	text := `{"ci":{"enabled":true,"workflow":"Tests","job":"check"},` + settings + `}`
	r.repoFile(".fedor/process.json", text)
	r.until("the process is active", r.active(text))
}

func (r *rig) active(text string) func() bool {
	return func() bool {
		policy, _ := registry.LoadPolicy(r.svc.Dir.Policy())
		return policy.Text == text && policy.Validation == "valid"
	}
}

func (r *rig) set(name string, value any) { r.editGH(func(st ghState) { st[name] = value }) }

func (r *rig) setPull(field string, value any) {
	r.editGH(func(st ghState) { st.list("pulls")[0][field] = value })
}

// green lets CI pass on whatever head a task or the queue waits for.
func (r *rig) green(what string, ok func() bool) {
	r.t.Helper()
	r.until(what, func() bool {
		r.passAll()
		return ok()
	})
}

func (r *rig) passAll() {
	slots, _ := registry.LoadSlots(r.svc.Dir.Slots())
	seen := map[string]bool{}
	for _, run := range r.gh().list("runs") {
		seen[run["sha"].(string)] = true
	}
	for _, item := range slots.Slots {
		if item.Wait == retry.WaitCI && !seen[item.HeadSHA] {
			r.ci(item.HeadSHA, item.Branch, "completed", "success")
		}
	}
	if batch := r.batch(); batch.State == landing.Testing && !seen[batch.Candidate] {
		r.ci(batch.Candidate, landing.Branch, "completed", "success")
	}
}

func (r *rig) queue() landing.Queue {
	queue, _, err := landing.Load(r.svc.Dir.Queue())
	if err != nil {
		r.t.Fatal(err)
	}
	return queue
}

func (r *rig) batch() landing.Batch {
	if batch := r.queue().Batch; batch != nil {
		return *batch
	}
	return landing.Batch{}
}

func (r *rig) testing(issues ...int) func() bool {
	return func() bool {
		batch := r.batch()
		return batch.State == landing.Testing && fmt.Sprint(batch.Issues()) == fmt.Sprint(issues)
	}
}

func (r *rig) says(text string) func() bool {
	return func() bool { return strings.Contains(r.said(), text) }
}

// ready brings issue 12 to a pull request with green checks.
func (r *rig) ready() {
	r.t.Helper()
	r.issue("go")
	r.until("CI", r.waits(retry.WaitCI))
	if r.pull()["draft"] != true {
		r.t.Fatal("unchecked work is not a draft")
	}
	r.green("review", r.inReview)
	if r.pull()["draft"] != false {
		r.t.Fatal("checked work is still a draft")
	}
}

func (r *rig) landed() {
	r.t.Helper()
	if r.labels() != "[]" || r.gh().list("issues")[0]["state"] != "CLOSED" {
		r.t.Fatalf("labels %s", r.labels())
	}
	if text := r.git(r.origin, "show", "main:work.txt"); !strings.Contains(text, "run 1") {
		r.t.Fatalf("the base branch has no work: %s", text)
	}
}

func TestQueueLandsOnCommand(t *testing.T) {
	t.Parallel()
	r := landRig(t, doneWork, "")
	r.ready()
	r.settle()
	if r.slot().Wait != retry.WaitPerson || r.batch().State != "" {
		t.Fatal("work landed without a command")
	}
	r.comment(12, "stranger", "/land")
	r.settle()
	if r.slot().Land {
		t.Fatal("a stranger asked for a merge")
	}
	r.comment(int(r.pull()["number"].(float64)), "writer", "/land")
	r.until("the candidate is tested", r.testing(12))
	candidate := r.batch().Candidate
	if !strings.Contains(r.labels(), "land") || r.git(r.origin, "rev-parse", "merge-queue") != candidate {
		t.Fatalf("labels %s", r.labels())
	}
	r.green("the task lands", r.gone)
	r.landed()
	if r.baseSHA() != candidate {
		t.Fatal("another commit than the tested one is on main")
	}
	for _, call := range r.gh()["calls"].([]any) {
		if strings.HasPrefix(call.(string), "workflow run") {
			t.Fatalf("landing started a workflow: %s", call)
		}
	}
	if r.reviews() != 0 {
		t.Fatal("a review ran although it is off")
	}
}

func TestLandByLabelAndItsWithdrawal(t *testing.T) {
	t.Parallel()
	r := landRig(t, doneWork, "")
	r.ready()
	r.set("labels", append(r.gh()["labels"].([]any), "other"))
	drop := func(actor string) {
		r.event("unlabeled", actor, "land")
		r.setIssue("labels", []string{"3. review"})
	}
	r.labelIssue("writer", "land")
	r.until("the candidate is tested", r.testing(12))
	drop("stranger")
	r.settle()
	if !r.slot().Land || !strings.Contains(r.labels(), "land") {
		t.Fatal("a stranger withdrew the request")
	}
	drop("writer")
	r.until("the request is withdrawn", func() bool { return !r.slot().Land && r.inReview() && r.batch().State == "" })
	r.editGH(func(st ghState) {
		st.list("pulls")[0]["labels"] = []string{"land"}
		st.add("events", map[string]any{"issue": st.list("pulls")[0]["number"], "event": "labeled", "actor": "writer", "label": "land", "at": time.Now()})
	})
	r.green("the label on the pull request lands it", r.gone)
	if labels := r.gh().list("pulls")[0]["labels"]; fmt.Sprint(labels) != "[]" {
		t.Fatalf("labels %v", labels)
	}
}

func TestDraftDoesNotLand(t *testing.T) {
	t.Parallel()
	r := landRig(t, doneWork, "")
	r.issue("go")
	r.until("CI", r.waits(retry.WaitCI))
	r.comment(12, "writer", "/land")
	r.settle()
	if r.batch().State != "" {
		t.Fatal("unchecked work is in the queue")
	}
	r.green("the candidate is tested", r.testing(12))
	r.setPull("draft", true)
	r.green("the draft leaves the queue", r.says("is a draft"))
	r.settle()
	if !r.inReview() || r.pull()["draft"] != true {
		t.Fatal("a person's draft was made ready")
	}
	r.setPull("draft", false)
	r.green("it lands without a second command", r.gone)
	r.landed()
}

func TestRemarkLeavesTheQueueAndKeepsTheRequest(t *testing.T) {
	t.Parallel()
	r := landRig(t, doneWork, "")
	r.ready()
	r.comment(12, "writer", "/land")
	r.until("the candidate is tested", r.testing(12))
	r.comment(12, "writer", "Rename it.")
	r.until("the agent works again", func() bool { return r.tasks() == 2 })
	r.green("it lands", r.gone)
	if text := r.git(r.origin, "show", "main:work.txt"); !strings.Contains(text, "run 2") {
		t.Fatalf("landed %s", text)
	}
}

func TestCommitAfterTheChecks(t *testing.T) {
	t.Parallel()
	r := landRig(t, doneWork, "")
	r.ready()
	r.git(r.checkout, "fetch", "-q", "origin", branch12)
	r.git(r.checkout, "checkout", "-q", "--detach", "FETCH_HEAD")
	put(t, filepath.Join(r.checkout, "person.txt"), "mine")
	r.git(r.checkout, "add", "-A")
	r.git(r.checkout, "commit", "-q", "-m", "By hand")
	r.git(r.checkout, "push", "-q", "origin", "HEAD:"+branch12)
	pushed := r.git(r.checkout, "rev-parse", "HEAD")
	r.git(r.checkout, "checkout", "-q", "main")
	r.comment(12, "writer", "/land")
	r.until("the new head waits for CI", func() bool { return r.slot().Wait == retry.WaitCI && r.slot().HeadSHA == pushed })
	r.green("it lands", r.gone)
	if r.git(r.origin, "show", "main:person.txt") != "mine" {
		t.Fatal("the person's commit is lost")
	}
}

func TestPersonMovesTheBaseDuringABatch(t *testing.T) {
	t.Parallel()
	r := landRig(t, doneWork, "")
	r.ready()
	r.comment(12, "writer", "/land")
	r.until("the candidate is tested", r.testing(12))
	first := r.batch().Candidate
	r.repoFile("person.txt", "mine")
	r.other(40)
	r.until("the batch is built again", func() bool { return r.testing(12)() && r.batch().Candidate != first })
	r.green("claiming goes on", func() bool { return r.slotOf("40").Issue == 40 })
	r.green("it lands", r.gone)
	r.landed()
	if r.git(r.origin, "show", "main:person.txt") != "mine" {
		t.Fatal("the person's push is lost")
	}
}

func TestOrdinaryMerge(t *testing.T) {
	t.Parallel()
	r := landRig(t, doneWork, `"landing":{"method":"pull-request","mode":"command"}`)
	r.set("rules", `[{"type":"pull_request","parameters":{}}]`)
	r.ready()
	r.set("loseAnswer", true)
	r.comment(12, "writer", "/land")
	r.until("the task ends", r.gone)
	r.landed()
	calls := 0
	for _, call := range r.gh()["calls"].([]any) {
		if strings.Contains(call.(string), "/merge ") {
			calls++
		}
	}
	if calls != 1 || r.gh().list("pulls")[0]["state"] != "MERGED" {
		t.Fatalf("%d merge requests", calls)
	}
}

func TestLostMergeRequestIsSentAgainAfterAPause(t *testing.T) {
	t.Parallel()
	r := landRig(t, doneWork, `"landing":{"method":"pull-request","mode":"command"}`)
	r.ready()
	r.set("mergeAnswer", "connection reset by peer")
	r.comment(12, "writer", "/land")
	r.until("the answer is lost", func() bool { return !r.slot().MergeSent.IsZero() })
	r.setIssue("state", "CLOSED")
	r.set("mergeAnswer", "")
	r.settle()
	if r.slot().Worktree == "" || r.pull()["state"] != "OPEN" {
		t.Fatal("the task was cleaned up or merged twice")
	}
	r.setIssue("state", "OPEN")
	r.clock = r.clock.Add(2 * time.Minute)
	r.until("the task ends", r.gone)
	r.landed()
}

func TestGitHubRefusesByARule(t *testing.T) {
	t.Parallel()
	r := landRig(t, doneWork, `"landing":{"method":"pull-request","mode":"command"}`)
	r.ready()
	r.set("mergeAnswer", "Repository rule violations found: Changes must be signed (HTTP 405)")
	r.comment(12, "writer", "/land")
	r.until("a person is asked", r.says("Changes must be signed"))
	r.contains(r.said(), "fedor tune check", "/land")
	r.contains(r.labels(), "needs-input")
	r.set("mergeAnswer", "")
	r.settle()
	if r.gone() {
		t.Fatal("the merge was tried again without a person")
	}
	r.comment(12, "writer", "/land")
	r.until("the task ends", r.gone)
	r.landed()
}

func TestMergeThatGitHubKeepsSendingBack(t *testing.T) {
	t.Parallel()
	r := landRig(t, doneWork, `"landing":{"method":"pull-request","mode":"command"}`)
	r.ready()
	r.set("mergeAnswer", "Base branch was modified. Review and try the merge again. (HTTP 405)")
	r.comment(12, "writer", "/land")
	r.until("a person is asked", r.says("GitHub did not merge the pull request"))
}

func TestPullRequestBehindTheBase(t *testing.T) {
	t.Parallel()
	r := landRig(t, doneWork, `"landing":{"method":"pull-request","mode":"command"}`)
	r.ready()
	r.repoFile("person.txt", "mine")
	r.ci(r.baseSHA(), "main", "completed", "success")
	r.setPull("merge", "BEHIND")
	head := r.slot().HeadSHA
	r.comment(12, "writer", "/land")
	r.until("the base is merged in and checked", func() bool { return r.waits(retry.WaitCI)() && r.slot().HeadSHA != head })
	r.setPull("merge", "CLEAN")
	r.green("the task ends", r.gone)
	r.landed()
}

func TestWhatTheMergeWaitsFor(t *testing.T) {
	t.Parallel()
	queueRule := `[{"type":"merge_queue"}]`
	review := func(state, author string) func(*rig) {
		return func(r *rig) {
			r.editGH(func(st ghState) {
				st.add("reviews", map[string]any{"id": len(st.list("reviews")) + 1, "pull": st.list("pulls")[0]["number"], "author": author, "state": state, "head": r.slot().HeadSHA})
			})
		}
	}
	for name, item := range map[string]struct {
		settings string
		before   func(*rig)
		says     string
		after    func(*rig)
	}{
		"native queue":      {"", func(r *rig) { r.set("rules", queueRule) }, "needs GitHub's own merge queue", func(r *rig) { r.set("rules", "[]") }},
		"unknown rules":     {"", func(r *rig) { r.set("rules", "{") }, "cannot see whether", func(r *rig) { r.set("rules", "[]") }},
		"changes requested": {"", review("CHANGES_REQUESTED", "writer"), "@writer asked for changes", review("DISMISSED", "writer")},
		"approval":          {`"baseBranchRules":{"requiredApprovals":1}`, review("APPROVED", "stranger"), "0 of 1 required approvals", review("APPROVED", "writer")},
		"github approval":   {"", func(r *rig) { r.setPull("decision", "REVIEW_REQUIRED") }, "still needs an approval", func(r *rig) { r.setPull("decision", "APPROVED") }},
		"github changes":    {"", func(r *rig) { r.setPull("decision", "CHANGES_REQUESTED") }, "shows requested changes", func(r *rig) { r.setPull("decision", "") }},
		"code owner":        {`"baseBranchRules":{"codeOwnerReview":true}`, func(*rig) {}, "review from a code owner", func(r *rig) { r.setPull("decision", "APPROVED") }},
		"fork":              {"", func(r *rig) { r.setPull("fork", true) }, "from a fork", func(r *rig) { r.setPull("fork", false) }},
		"other base":        {"", func(r *rig) { r.git(r.origin, "branch", "old", "main"); r.setPull("base", "old") }, "goes to `old`", func(r *rig) { r.setPull("base", "main") }},
		"red base":          {"", func(r *rig) { r.ci(r.baseSHA(), "main", "completed", "failure") }, "The checks of `main` fail: check", func(r *rig) { r.ci(r.baseSHA(), "main", "completed", "success") }},
		"required check":    {`"baseBranchRules":{"requiredChecks":["check","lint"]}`, func(*rig) {}, "have not passed on this revision: lint", func(r *rig) { r.set("passed", []string{"lint"}) }},
		"blocked":           {`"landing":{"method":"pull-request","mode":"command"}`, func(r *rig) { r.setPull("merge", "BLOCKED") }, "GitHub blocks the merge", func(r *rig) { r.setPull("merge", "CLEAN") }},
		"push restricted":   {`"baseBranchRules":{"pushRestricted":true}`, func(*rig) {}, "accepts no direct push", nil},
		"no method":         {`"landing":{"method":"pull-request","mode":"command"},"baseBranchRules":{"linearHistory":true,"mergeMethods":["merge"]}`, func(*rig) {}, "No merge method", nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := landRig(t, doneWork, item.settings)
			r.ready()
			item.before(r)
			r.comment(12, "writer", "/land")
			r.until("the reason is given", r.says(item.says))
			r.settle()
			if strings.Count(r.said(), item.says) != 1 || r.slot().Wait != retry.WaitPerson || !r.slot().Land {
				t.Fatalf("said %s", r.said())
			}
			if item.after == nil {
				return
			}
			item.after(r)
			r.green("it lands without a second command", r.gone)
			r.landed()
		})
	}
}

func TestPushRefusedByARuleOrAHook(t *testing.T) {
	t.Parallel()
	hook := "#!/bin/sh\nwhile read -r _ _ ref _; do\n  if [ \"$ref\" = refs/heads/main ] && [ \"$MAY_PUSH\" != 1 ]; then echo 'main needs MAY_PUSH' >&2; exit 1; fi\ndone\n"
	r := landRig(t, doneWork, "")
	r.ready()
	put(t, filepath.Join(r.checkout, ".git", "hooks", "pre-push"), hook)
	r.comment(12, "writer", "/land")
	r.green("a person is asked", r.says("main needs MAY_PUSH"))
	r.contains(r.said(), "pushEnvironment", "fedor tune check")
	if r.batch().State != "" || r.slot().LandStop != true {
		t.Fatalf("queue %+v", r.queue())
	}
	put(t, filepath.Join(r.checkout, ".git", "hooks", "pre-push"), "")
	r.process(`"baseBranchRules":{"pushEnvironment":{"MAY_PUSH":"1"}}`)
	r.ci(r.baseSHA(), "main", "completed", "success")
	put(t, filepath.Join(r.checkout, ".git", "hooks", "pre-push"), hook)
	r.comment(12, "writer", "/land")
	r.green("it lands with the named variable", r.gone)
	r.landed()
}

func TestLinearHistoryClosesThePullRequestWithProof(t *testing.T) {
	t.Parallel()
	r := landRig(t, doneWork, `"baseBranchRules":{"linearHistory":true}`)
	r.ready()
	r.comment(12, "writer", "/land")
	r.green("the candidate is on main", func() bool { return !r.slot().MergeSent.IsZero() && r.slot().Candidate == r.baseSHA() })
	r.settle()
	if r.pull()["state"] != "OPEN" {
		t.Fatal("the pull request was closed before GitHub had time")
	}
	r.clock = r.clock.Add(2 * time.Minute)
	r.until("the task ends", r.gone)
	r.landed()
	r.contains(r.said(), "did not mark pull request")
	if parents := strings.Fields(r.git(r.origin, "log", "-1", "--format=%P", "main")); len(parents) != 1 {
		t.Fatalf("a merge commit in a linear history: %v", parents)
	}
}

// several brings the tasks 12, 40, 41, … into the queue at once.
func (r *rig) several(count int) {
	r.t.Helper()
	r.issue("go")
	for i := range count - 1 {
		r.other(40 + i)
	}
	r.green("every task is ready", func() bool {
		slots, _ := registry.LoadSlots(r.svc.Dir.Slots())
		ready := 0
		for item := range maps.Values(slots.Slots) {
			if item.Phase == phaseReview {
				ready++
			}
		}
		return ready == count
	})
	for key := range r.slots() {
		if _, err := SetLand(r.svc.Dir, r.slotOf(key).Issue, true); err != nil {
			r.t.Fatal(err)
		}
	}
}

func (r *rig) slots() map[string]registry.Slot {
	slots, err := registry.LoadSlots(r.svc.Dir.Slots())
	if err != nil {
		r.t.Fatal(err)
	}
	return slots.Slots
}

// decide answers CI of each candidate by the issues in it.
func (r *rig) decide(what string, fails func(issues []int) bool, ok func() bool) {
	r.t.Helper()
	r.until(what, func() bool {
		if batch := r.batch(); batch.State == landing.Testing && fails(batch.Issues()) {
			r.ci(batch.Candidate, landing.Branch, "completed", "failure")
		}
		r.passAll()
		return ok()
	})
}

func has(issues []int, want ...int) bool {
	found := 0
	for _, issue := range issues {
		for _, item := range want {
			if issue == item {
				found++
			}
		}
	}
	return found == len(want)
}

func TestOneBadTaskOfABatch(t *testing.T) {
	t.Parallel()
	r := landRig(t, ownFile, "")
	r.several(3)
	r.decide("the good tasks land", func(issues []int) bool { return has(issues, 40) }, func() bool {
		return len(r.slots()) == 1 && r.slotOf("40").Wait != retry.WaitLanding
	})
	bad := r.slotOf("40")
	if !bad.Land || bad.QueueFails != 1 || !strings.Contains(bad.Inbox, "Failed checks: check") {
		t.Fatalf("%+v", bad)
	}
	if text := r.said(); strings.Contains(text, "fail together") {
		t.Fatal(text)
	}
}

func TestTasksThatFailOnlyTogether(t *testing.T) {
	t.Parallel()
	r := landRig(t, ownFile, "")
	r.several(2)
	base := r.baseSHA()
	r.decide("the interaction is reported", func(issues []int) bool { return has(issues, 12, 40) }, r.says("pass the checks in parts and fail together"))
	if r.baseSHA() != base || r.slotOf("12").QueueFails+r.slotOf("40").QueueFails != 0 {
		t.Fatal("a task was blamed")
	}
	r.decide("both land one after another", func(issues []int) bool { return has(issues, 12, 40) }, func() bool { return len(r.slots()) == 0 })
}

func TestConflictGoesToItsAgent(t *testing.T) {
	t.Parallel()
	r := landRig(t, doneWork, "")
	r.several(2)
	r.green("one lands and the other gets the conflict", func() bool {
		slots := r.slots()
		return len(slots) == 1 && r.slotOf("12").Problem+r.slotOf("40").Problem == retry.KindConflict
	})
	for _, item := range r.gh().list("issues") {
		if item["state"] == "OPEN" && strings.Contains(fmt.Sprint(item["labels"]), "3. review") {
			t.Fatalf("the task still waits for a merge: %v", item["labels"])
		}
	}
}

func TestQueueWithoutCI(t *testing.T) {
	t.Parallel()
	r := landRig(t, doneWork, "")
	r.ready()
	r.comment(12, "writer", "/land")
	r.until("the candidate is tested", r.testing(12))
	r.until("the queue gives up", func() bool {
		r.clock = r.clock.Add(31 * time.Minute)
		return r.slot().LandStop
	})
	r.contains(r.said(), "runs on pushes to this branch", "`merge-queue`")
	if r.batch().State != "" {
		t.Fatal("the queue is stuck")
	}
	// A retry in the same second builds the same commit, whose run has not ended.
	r.editGH(func(st ghState) {
		for _, run := range st.list("runs") {
			run["status"], run["conclusion"] = "completed", "success"
		}
	})
	r.comment(12, "writer", "/retry")
	r.green("it lands", r.gone)
}

func TestQueueTellsInfrastructureAndTheBaseApart(t *testing.T) {
	t.Parallel()
	r := landRig(t, doneWork, "")
	r.ready()
	r.comment(12, "writer", "/land")
	r.until("the candidate is tested", r.testing(12))
	r.editGH(func(st ghState) {
		st.add("runs", map[string]any{"id": 700, "sha": r.batch().Candidate, "branch": "merge-queue", "workflow": "Tests", "status": "completed", "conclusion": "startup_failure"})
	})
	r.until("the run starts again", func() bool { return r.batch().Tries == 1 })
	r.editGH(func(st ghState) {
		for _, run := range st.list("runs") {
			if run["branch"] != branch12 {
				run["status"], run["conclusion"], run["job"] = "completed", "failure", "check"
			}
		}
	})
	r.until("the base is named", r.says("The checks of `main` fail: check"))
	if r.slot().QueueFails != 0 || r.batch().State != "" {
		t.Fatal("the task was blamed for the base branch")
	}
	r.ci(r.baseSHA(), "main", "completed", "success")
	r.until("a new candidate", r.testing(12))
}

func TestFailureWithoutARunOfTheBase(t *testing.T) {
	t.Parallel()
	r := landRig(t, doneWork, "")
	r.set("runs", []any{})
	r.ready()
	r.comment(12, "writer", "/land")
	r.until("the candidate is tested", r.testing(12))
	r.until("the queue gives up", func() bool {
		if r.batch().State == landing.Testing {
			r.ci(r.batch().Candidate, landing.Branch, "completed", "failure")
		}
		return r.slot().LandStop
	})
	r.contains(r.said(), "has no run of the same commit")
}

func TestRestartDuringAPush(t *testing.T) {
	t.Parallel()
	r := landRig(t, doneWork, "")
	r.ready()
	r.comment(12, "writer", "/land")
	r.until("the candidate is tested", r.testing(12))
	queue := r.queue()
	candidate := queue.Batch.Candidate
	slots, err := registry.LoadSlots(r.svc.Dir.Slots())
	noError(t, err)
	item := slots.Slots["12"]
	item.MergeSent, item.Candidate = r.clock, candidate
	slots.Slots["12"] = item
	queue.Batch.State = landing.Pushing
	noError(t, registry.SaveSlots(r.svc.Dir.Slots(), slots))
	noError(t, landing.Save(r.svc.Dir.Queue(), queue))
	r.open()
	r.settle()
	if r.slot().MergeSent.IsZero() {
		t.Fatal("the push was forgotten at once")
	}
	r.clock = r.clock.Add(2 * time.Minute)
	r.green("the push that never happened is made", r.gone)
	r.landed()
}

const gate = `"landing":{"method":"queue","mode":"auto"},"ship":{"forbiddenPathPrefixes":["config/"],"testPathPrefixes":["tests/"],"dependencyFiles":["go.sum"]}`

func TestAutomaticLanding(t *testing.T) {
	t.Parallel()
	r := landRig(t, "mkdir -p tests\necho \"run $n\" > tests/a.txt\n"+doneWork, gate)
	r.issue("go")
	r.green("it lands without a command", r.gone)
	r.landed()
}

func TestAutomaticLandingLeavesTheRestToAPerson(t *testing.T) {
	t.Parallel()
	r := landRig(t, "mkdir -p config\necho a > config/a\necho b > go.sum\n"+doneWork, gate)
	r.issue("go")
	r.green("a person decides", r.says("does not land by itself"))
	r.contains(r.said(), "`config/a` is on the list for a person", "`go.sum` changes the dependencies", "no test changed")
	r.comment(12, "writer", "/land")
	r.green("it lands on command", r.gone)
	r.landed()
}

func TestNewProcessAtTheEntryToLanding(t *testing.T) {
	t.Parallel()
	r := landRig(t, doneWork, "")
	r.ready()
	put(t, filepath.Join(r.tools, "review"), "echo '{\"findings\":[]}' > .dispatch/review.json\n")
	r.process(`"review":{"enabled":true}`)
	r.ci(r.baseSHA(), "main", "completed", "success")
	r.comment(12, "writer", "/land")
	r.until("the review that the new process wants", func() bool { return r.slot().Reviewed != "" })
	r.green("it lands", r.gone)
	r.landed()
}

// SDLC.md allows the push, and GitHub does not.
func TestGitHubRefusesThePush(t *testing.T) {
	t.Parallel()
	r := landRig(t, doneWork, `"baseBranchRules":{"pushRestricted":false}`)
	r.ready()
	hook := filepath.Join(r.origin, "hooks", "pre-receive")
	put(t, hook, "#!/bin/sh\nwhile read -r _ _ ref; do\n  if [ \"$ref\" = refs/heads/main ]; then echo 'GH013: Repository rule violations found for refs/heads/main. Changes must be made through a pull request.' >&2; exit 1; fi\ndone\n")
	r.comment(12, "writer", "/land")
	r.green("a person is asked", r.says("Changes must be made through a pull request"))
	r.contains(r.labels(), "needs-input")
	r.contains(r.said(), "`landing.method` to `pull-request`", "fedor tune check")
	if r.pull()["state"] != "OPEN" || r.batch().State != "" {
		t.Fatal("the task was not kept")
	}
}

// The rule can appear after setup. Neither method writes, and a merge by a
// person still completes the task.
func TestNativeQueueLeavesTheMergeToAPerson(t *testing.T) {
	t.Parallel()
	for _, method := range []string{"queue", "pull-request"} {
		t.Run(method, func(t *testing.T) {
			t.Parallel()
			r := landRig(t, doneWork, `"landing":{"method":"`+method+`","mode":"command"}`)
			r.ready()
			r.set("rules", `[{"type":"merge_queue"}]`)
			base := r.baseSHA()
			r.comment(12, "writer", "/land")
			r.until("the reason is given", r.says("needs GitHub's own merge queue"))
			r.settle()
			for _, call := range r.gh()["calls"].([]any) {
				if strings.Contains(call.(string), "/merge ") || strings.Contains(call.(string), "enqueue") {
					t.Fatalf("a merge was asked for: %s", call)
				}
			}
			if r.baseSHA() != base || r.git(r.origin, "branch", "--list", "merge-queue") != "" {
				t.Fatal("something was pushed")
			}
			head := r.git(r.origin, "rev-parse", branch12)
			r.git(r.origin, "update-ref", "refs/heads/main", head)
			r.setPull("state", "MERGED")
			r.setPull("mergedAt", time.Now().Format(time.RFC3339))
			r.setPull("headOid", head)
			r.until("the merge by a person ends the task", r.gone)
		})
	}
}
