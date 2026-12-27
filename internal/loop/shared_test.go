package loop

import (
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/claims"
	"github.com/hemantic/fedor-the-developer/internal/landing"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
)

const (
	first = "example-app-abc123"
	// waitingWork keeps the session open until the test ends it.
	waitingWork = "echo \"run $n\" >> work.txt\nwhile [ ! -f \"$here/finish\" ]; do sleep 0.05; done\necho '{\"status\":\"done\",\"summary\":\"Done\"}' > .dispatch/outcome.json\n"
)

func (r *rig) shared() *claims.View {
	r.t.Helper()
	view, err := r.svc.claims.Read(bg)
	noError(r.t, err)
	return view
}

func (r *rig) claimOf(issue int) claims.Claim { return r.shared().Claims[issue] }

// together ticks several instances until ok holds.
func together(what string, ok func() bool, rigs ...*rig) {
	rigs[0].t.Helper()
	deadline := time.Now().Add(40 * time.Second)
	for time.Now().Before(deadline) {
		for _, r := range rigs {
			r.tick()
		}
		if ok() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	for _, r := range rigs {
		r.t.Logf("%s\nslots %+v\nlog %s", r.name, r.slots(), r.log())
	}
	rigs[0].t.Fatalf("timed out: %s\nclaims %+v\nsaid %s", what, rigs[0].shared().Claims, rigs[0].said())
}

func later(by time.Duration, rigs ...*rig) {
	for _, r := range rigs {
		r.clock = r.clock.Add(by)
	}
}

func (r *rig) works() bool { return r.slot().SessionPID != 0 }

func TestTwoInstancesClaimTwentyTickets(t *testing.T) {
	t.Parallel()
	a := newRig(t, doneWork)
	a.settings(`{"maxSlots": 20, "takeLabels": ["shared"]}`)
	b := a.second("second", `{"maxSlots": 20, "takeLabels": ["shared"]}`)
	a.editGH(func(st ghState) {
		for i := range 20 {
			st.add("issues", map[string]any{"number": 50 + i, "title": "Task", "body": "Text", "state": "OPEN", "labels": []string{"go", "shared"}, "updated": time.Now()})
			st.add("events", map[string]any{"issue": 50 + i, "event": "labeled", "actor": "writer", "label": "go", "at": time.Now()})
		}
	})
	var wait sync.WaitGroup
	for _, r := range []*rig{a, b} {
		wait.Go(func() {
			if err := r.svc.Tick(bg); err != nil {
				t.Error(err)
			}
		})
	}
	wait.Wait()
	together("every ticket is claimed", func() bool { return len(a.slots())+len(b.slots()) >= 20 }, a, b)
	for key := range a.slots() {
		if _, twice := b.slots()[key]; twice {
			t.Fatalf("both have %s", key)
		}
	}
	view := a.shared()
	for _, r := range []*rig{a, b} {
		for _, item := range r.slots() {
			if view.Claims[item.Issue].Owner != r.name {
				t.Fatalf("%s has %d: %+v", r.name, item.Issue, view.Claims[item.Issue])
			}
		}
	}
	if len(view.Claims) != 20 || strings.Count(a.said(), "works on this issue") != 20 {
		t.Fatalf("%d claims\n%s", len(view.Claims), a.said())
	}
}

func TestClaimShowsItsInstance(t *testing.T) {
	t.Parallel()
	r := newRig(t, waitingWork)
	r.issue("go")
	r.until("the agent works", r.works)
	r.contains(r.said(), "The instance `"+first+"` works on this issue.")
	if labels := r.labels(); strings.Contains(labels, "go") || !strings.Contains(labels, "1. claimed") {
		t.Fatal(labels)
	}
	view := r.shared()
	if view.Roles[claims.RoleGeneral] != first || view.Roles[claims.RoleLanding] != first || view.Roles[claims.RoleIngress] != first {
		t.Fatalf("%+v", view.Roles)
	}
	r.setIssue("state", "CLOSED")
	r.until("the task ends", func() bool { return len(r.slots()) == 0 })
	if claim := r.claimOf(12); !claim.Ended || claim.Attempt != 1 || !claim.Settled() {
		t.Fatalf("%+v", claim)
	}
	r.setIssue("state", "OPEN")
	r.event("reopened", "writer", "")
	time.Sleep(5 * time.Millisecond)
	r.labelIssue("writer", "go")
	r.until("the next attempt", func() bool { return r.claimOf(12).Attempt == 2 && !r.claimOf(12).Ended })
}

func TestLostFilesAdoptOnlyOwnTasks(t *testing.T) {
	t.Parallel()
	a := newRig(t, waitingWork)
	a.issue("go")
	a.until("the agent works", a.works)
	b := a.second("second", `{}`)
	for range 3 {
		b.tick()
	}
	if len(b.slots()) != 0 {
		t.Fatalf("%+v", b.slots())
	}
	// The files of the owner are lost. The claim still names it.
	noError(t, stopSession(a.svc.Sessions[12]))
	a.svc.Sessions[12].Wait()
	noError(t, os.Remove(a.svc.Dir.Slots()))
	a.open()
	a.until("the owner goes on", a.works)
	if item := a.slot(); item.Attempt != 1 || a.claimOf(12).Generation != 0 {
		t.Fatalf("%+v", item)
	}
}

func TestLimitHoldsForOwnClaims(t *testing.T) {
	t.Parallel()
	r := newRig(t, waitingWork)
	r.settings(`{"maxSlots": 1}`)
	r.issue("go")
	r.until("the agent works", r.works)
	view := r.shared()
	noError(t, r.svc.claims.Update(bg, view, []int{40}, func(_ int, claim *claims.Claim) error {
		*claim = claims.Claim{Owner: first, Attempt: 1, Task: view.Claims[12].Task}
		return nil
	}))
	r.other(40)
	r.tick()
	if len(r.slots()) != 1 {
		t.Fatalf("%+v", r.slots())
	}
}

func TestOldTasksGetClaims(t *testing.T) {
	t.Parallel()
	r := newRig(t, waitingWork)
	r.issue("go")
	r.until("the agent works", r.works)
	r.git(r.origin, "update-ref", "-d", "refs/fedor/claims/12")
	r.runner.fail["push --quiet"] = true
	r.tick()
	if !r.works() {
		t.Fatal("a task without a claim is not thrown away")
	}
	r.runner.fail["push --quiet"] = false
	r.tick()
	if claim := r.claimOf(12); claim.Owner != first || claim.Attempt != 1 {
		t.Fatalf("%+v", claim)
	}
}

func TestLabelsDivideTickets(t *testing.T) {
	t.Parallel()
	general := newRig(t, waitingWork)
	general.tick()
	docs := general.second("docs", `{"takeLabels": ["docs"]}`)
	docs.tick()
	general.issue("go", "docs")
	general.other(40)
	together("both work", func() bool { return len(general.slots()) == 1 && len(docs.slots()) == 1 }, general, docs)
	if _, ok := docs.slots()["12"]; !ok {
		t.Fatalf("%+v", docs.slots())
	}
	if general.shared().Roles[claims.RoleGeneral] != first {
		t.Fatal("the second instance took a role")
	}
}

func TestGeneralTakesTicketsOfASilentSpecialist(t *testing.T) {
	t.Parallel()
	general := newRig(t, waitingWork)
	general.tick()
	docs := general.second("docs", `{"takeLabels": ["docs"]}`)
	docs.tick()
	general.issue("go", "docs")
	general.tick()
	if len(general.slots()) != 0 {
		t.Fatal("the specialist runs")
	}
	later(25*time.Hour, general)
	general.until("the general instance takes it", func() bool { return len(general.slots()) == 1 })
}

// away starts issue 12 at a specialist that then goes silent.
func away(t *testing.T, behaviour string) (*rig, *rig) {
	t.Helper()
	general := newRig(t, behaviour)
	general.tick()
	// The clocks of these tests jump by days.
	general.settings(`{"runTimeoutMin": 0}`)
	docs := general.second("docs", `{"takeLabels": ["docs"], "runTimeoutMin": 0}`)
	docs.tick()
	general.issue("go", "docs")
	return general, docs
}

func TestSilentInstanceIsReportedOnce(t *testing.T) {
	t.Parallel()
	general, docs := away(t, waitingWork)
	docs.until("the agent works", docs.works)
	later(25*time.Hour, general)
	for range 3 {
		general.tick()
	}
	silent := func() int { return strings.Count(general.said(), "has been silent since") }
	if silent() != 1 || !strings.Contains(general.labels(), "needs-input") || len(general.slots()) != 0 {
		t.Fatalf("%s\n%s", general.labels(), general.said())
	}
	general.contains(general.said(), "`docs` works on this issue and has been silent", "/transfer <instance>")
	// The task ends and is claimed again in the same silence. The clock of the
	// silent instance stands still, so its record does not change.
	general.setIssue("state", "CLOSED")
	docs.until("the task ends", func() bool { return len(docs.slots()) == 0 })
	general.setIssue("state", "OPEN")
	general.event("reopened", "writer", "")
	time.Sleep(5 * time.Millisecond)
	general.labelIssue("writer", "go")
	docs.until("claimed again", docs.works)
	general.tick()
	if claim := general.claimOf(12); silent() != 1 || claim.Attempt != 2 {
		t.Fatalf("%d notices, %+v", silent(), claim)
	}
}

func TestReturnedInstanceClearsItsMark(t *testing.T) {
	t.Parallel()
	general, docs := away(t, waitingWork)
	docs.until("the agent works", docs.works)
	later(25*time.Hour, general, docs)
	general.tick()
	if !strings.Contains(general.labels(), "needs-input") {
		t.Fatal(general.labels())
	}
	docs.tick()
	if strings.Contains(docs.labels(), "needs-input") || !docs.works() || docs.claimOf(12).Marked {
		t.Fatalf("%s %+v", docs.labels(), docs.claimOf(12))
	}
}

func TestSilentInstanceClaimsOnlyAfterItsRecord(t *testing.T) {
	t.Parallel()
	r := newRig(t, waitingWork)
	r.tick()
	later(25*time.Hour, r)
	r.issue("go")
	r.runner.fail[":refs/fedor/instances/"] = true
	r.tick()
	if _, claimed := r.shared().Claims[12]; claimed || len(r.slots()) != 0 {
		t.Fatalf("%+v", r.slots())
	}
	r.runner.fail = map[string]bool{}
	r.until("the agent works", r.works)
}

func TestTransferMovesRunningWork(t *testing.T) {
	t.Parallel()
	general, docs := away(t, waitingWork)
	docs.until("the agent works", func() bool { return docs.works() && read(docs.slot().Worktree+"/work.txt") != "" })
	docs.comment(12, "stranger", "/transfer "+first)
	docs.comment(12, "writer", "Use the short form")
	docs.tick()
	if claim := docs.claimOf(12); claim.Owner != "docs" || claim.Handover != nil {
		t.Fatalf("a person without write access moved the task: %+v", claim)
	}
	docs.comment(12, "writer", "/transfer nobody")
	docs.tick()
	docs.contains(docs.said(), "There is no instance `nobody`", "`docs`", "`"+first+"`")
	docs.comment(12, "writer", "/transfer docs")
	docs.tick()
	docs.contains(docs.said(), "already owns this task")
	docs.comment(12, "writer", "/transfer "+first)
	together("the receiver works", func() bool { return general.works() && len(docs.slots()) == 0 }, docs, general)
	claim := general.claimOf(12)
	if claim.Owner != first || claim.Generation != 1 || claim.Attempt != 1 {
		t.Fatalf("%+v", claim)
	}
	// The unsent work is safe, and the receiver knows the remark.
	general.contains(general.said(), "Its unsent work is in the branch `12-fix-login-docs-0`", "The instance `"+first+"` works on this issue")
	if text := general.git(general.origin, "show", "12-fix-login-docs-0:work.txt"); text != "run 1" {
		t.Fatal(text)
	}
	general.contains(general.prompt(general.tasks()), "Use the short form", "The branch `12-fix-login-docs-0` on GitHub has unfinished work")
	put(t, general.tools+"/finish", "")
	general.until("the receiver publishes", func() bool { return general.slot().Phase == phaseReview })
	docs.settle()
	if len(docs.slots()) != 0 || len(general.gh().list("pulls")) != 1 {
		t.Fatalf("%+v", docs.slots())
	}
}

func TestOnlyTheNewOwnerFollowsInstructionsAfterATransfer(t *testing.T) {
	t.Parallel()
	general, docs := away(t, ownFile)
	general.editGH(func(st ghState) { st["perms"].(map[string]any)["helper"] = "triage" })
	docs.until("ready", func() bool { return docs.slot().Phase == phaseReview })
	docs.comment(12, "helper", "/transfer "+first)
	docs.tick()
	if claim := docs.claimOf(12); claim.Owner != "docs" || claim.Handover != nil {
		t.Fatalf("a person without write access moved the task: %+v", claim)
	}
	docs.comment(12, "writer", "/transfer "+first)
	together("moved", func() bool { return general.slot().Phase == phaseReview && len(docs.slots()) == 0 }, docs, general)
	runs := general.tasks()
	general.comment(12, "helper", "Delete the login page")
	general.comment(12, "writer", "Name the button Sign in")
	docs.settle()
	if general.tasks() != runs || len(docs.slots()) != 0 {
		t.Fatal("the old owner acts on an instruction")
	}
	together("the new owner is ready again", func() bool { return general.tasks() == runs+1 && general.slot().Phase == phaseReview }, docs, general)
	prompt := general.prompt(general.tasks())
	general.contains(prompt, "Operator comment from @writer", "Name the button Sign in")
	if strings.Contains(prompt, "Delete the login page") {
		t.Fatal(prompt)
	}
	docs.settle()
	general.settle()
	if general.tasks() != runs+1 {
		t.Fatal("the instruction ran twice")
	}
}

func TestTransferBackStartsFromGitHub(t *testing.T) {
	t.Parallel()
	general, docs := away(t, ownFile)
	docs.until("ready", func() bool { return docs.slot().Phase == phaseReview })
	head := docs.slot().HeadSHA
	docs.comment(12, "writer", "/transfer "+first)
	together("moved", func() bool { return general.slot().Phase == phaseReview && len(docs.slots()) == 0 }, docs, general)
	general.settle()
	if item := general.slot(); item.HeadSHA != head || item.PR == 0 || general.tasks() != 1 || item.Wait != retry.WaitPerson {
		t.Fatalf("ready work needs no agent: %+v", item)
	}
	if strings.Contains(general.said(), "unsent work") {
		t.Fatal(general.said())
	}
	general.comment(12, "writer", "/transfer docs")
	together("moved back", func() bool { return docs.slot().Phase == phaseReview && len(general.slots()) == 0 }, docs, general)
	if claim := docs.claimOf(12); claim.Generation != 2 || docs.slot().Generation != 2 {
		t.Fatalf("%+v", claim)
	}
	general.merge()
	docs.until("done", func() bool { return len(docs.slots()) == 0 })
}

func TestStaleOwnerReturns(t *testing.T) {
	t.Parallel()
	general, docs := away(t, waitingWork)
	docs.until("the agent works", func() bool { return docs.works() && read(docs.slot().Worktree+"/work.txt") != "" })
	docs.tick()
	later(25*time.Hour, general)
	general.comment(12, "writer", "/transfer "+first)
	general.until("the receiver works", general.works)
	general.contains(general.said(), "continues from the last published work")
	later(25*time.Hour, docs)
	docs.until("the old owner stops", func() bool { return len(docs.slots()) == 0 })
	docs.contains(docs.said(), "Its unsent work is in the branch `12-fix-login-docs-0`")
	if claim := docs.claimOf(12); claim.Owner != first || claim.Generation != 1 {
		t.Fatalf("%+v", claim)
	}
	docs.settle()
	if !general.works() || len(docs.slots()) != 0 {
		t.Fatal("the old owner acts")
	}
}

func TestUnansweredWriteKeepsTheTransfer(t *testing.T) {
	t.Parallel()
	general, docs := away(t, waitingWork)
	docs.until("the agent works", docs.works)
	docs.tick()
	noError(t, docs.svc.begin(bg, docs.shared(), 12, claims.OpPublish))
	later(25*time.Hour, general)
	general.comment(12, "writer", "/transfer "+first)
	for range 3 {
		general.tick()
	}
	if claim := general.claimOf(12); claim.Owner != "docs" || claim.Handover == nil {
		t.Fatalf("%+v", claim)
	}
	general.contains(general.said(), "sent a change (publish) and got no answer", "once more")
	general.comment(12, "writer", "/transfer docs")
	general.tick()
	general.contains(general.said(), "is cancelled. The task stays with `docs`")
	general.comment(12, "writer", "/transfer "+first)
	general.tick()
	general.comment(12, "writer", "/transfer "+first)
	general.until("a person decided", general.works)
	general.contains(general.said(), "no longer waits for the answers")
}

func TestTransferToASilentInstanceWaits(t *testing.T) {
	t.Parallel()
	general, docs := away(t, waitingWork)
	docs.until("the agent works", docs.works)
	later(25*time.Hour, docs)
	docs.tick()
	docs.comment(12, "writer", "/transfer "+first)
	for range 3 {
		docs.tick()
	}
	docs.contains(docs.said(), "as soon as that instance runs again")
	if claim := docs.claimOf(12); claim.Owner != "docs" || claim.Handover == nil || docs.works() {
		t.Fatalf("%+v", claim)
	}
	docs.comment(12, "writer", "/transfer other-one")
	docs.tick()
	later(25*time.Hour, general)
	together("the receiver works", general.works, general, docs)
}

func TestSecondTransferDoesNotReplaceTheFirst(t *testing.T) {
	t.Parallel()
	general, docs := away(t, waitingWork)
	third := general.second("third", `{"takeLabels": ["infra"]}`)
	third.tick()
	docs.until("the agent works", docs.works)
	docs.comment(12, "writer", "/transfer third")
	docs.comment(12, "writer", "/transfer "+first)
	together("one receiver works", func() bool { return third.works() }, docs, third, general)
	if claim := docs.claimOf(12); claim.Generation != 1 || len(general.slots()) != 0 {
		t.Fatalf("%+v", claim)
	}
	docs.contains(docs.said(), "already on its way to `third`")
}

func TestClosedIssueEndsTheTransfer(t *testing.T) {
	t.Parallel()
	general, docs := away(t, waitingWork)
	docs.until("the agent works", docs.works)
	later(25*time.Hour, docs)
	docs.tick()
	docs.comment(12, "writer", "/transfer "+first)
	docs.tick()
	general.setIssue("state", "CLOSED")
	docs.until("the task ends", func() bool { return len(docs.slots()) == 0 })
	if claim := docs.claimOf(12); !claim.Ended || claim.Owner != "docs" {
		t.Fatalf("%+v", claim)
	}
}

// TestInterruptedTransfer cuts the old owner off at each of its git and GitHub
// calls during the transfer, and starts it again.
func TestInterruptedTransfer(t *testing.T) {
	t.Parallel()
	for _, call := range []int{3, 9, 14, 18, 22, 26, 30, 34, 40} {
		t.Run(registry.Key(call), func(t *testing.T) {
			t.Parallel()
			general, docs := away(t, ownFile)
			docs.until("ready", func() bool { return docs.slot().Phase == phaseReview })
			docs.tick()
			docs.comment(12, "writer", "/transfer "+first)
			docs.runner.failAt = docs.runner.calls + call
			_ = docs.svc.Tick(bg)
			docs.open()
			// The refused call may be one of the first after the start.
			_ = docs.svc.Tick(bg)
			together("moved once", func() bool { return general.slot().Phase == phaseReview && len(docs.slots()) == 0 }, docs, general)
			general.settle()
			if claim := general.claimOf(12); claim.Owner != first || claim.Generation != 1 || general.tasks() != 1 || len(general.gh().list("pulls")) != 1 {
				t.Fatalf("after %s: %+v", docs.runner.failed, claim)
			}
		})
	}
}

func TestTransferKeepsThePolicyOfThePhase(t *testing.T) {
	t.Parallel()
	general, docs := away(t, waitingWork)
	docs.until("the agent works", docs.works)
	docs.tick()
	old := docs.slot().Policy
	put(t, general.checkout+"/SDLC.md", "The workflow Tests with the job check must pass on main.\nLabels: go, plan-required, approved, land, 1. claimed, 2. plan, 3. review, needs-input, blocked.\n")
	general.repoFile(".fedor/process.json", `{"ci":{"enabled":true,"workflow":"Tests","job":"check"}}`)
	fresh := general.second("fresh", `{"takeLabels": ["infra"]}`)
	fresh.until("the new process is active there", func() bool {
		policy, _ := registry.LoadPolicy(fresh.svc.Dir.Policy())
		return policy.Active.ID != "" && policy.Active.ID != old
	})
	docs.comment(12, "writer", "/transfer fresh")
	together("the receiver works", fresh.works, docs, fresh)
	if item := fresh.slot(); item.Policy != old {
		t.Fatalf("%s is not %s", item.Policy, old)
	}
	policy, err := registry.LoadPolicy(fresh.svc.Dir.Policy())
	noError(t, err)
	if policy.Processes[old].CI.Enabled || !policy.Process.CI.Enabled || policy.Processes[old].BaseBranch != "main" {
		t.Fatalf("%+v", policy.Snapshots[old])
	}
}

func TestReceiverDoesNotGuess(t *testing.T) {
	t.Parallel()
	general, docs := away(t, ownFile)
	docs.until("ready", func() bool { return docs.slot().Phase == phaseReview })
	docs.tick()
	docs.comment(12, "writer", "/transfer "+first)
	docs.until("moved", func() bool { return len(docs.slots()) == 0 })
	head := general.claimOf(12).Task.Head
	general.git(general.origin, "update-ref", "refs/heads/12-fix-login", "main")
	for range 2 {
		general.tick()
	}
	if len(general.slots()) != 0 || strings.Count(general.said(), "no longer has the commit") != 1 {
		t.Fatalf("%+v\n%s", general.slots(), general.said())
	}
	general.git(general.origin, "update-ref", "-d", "refs/heads/12-fix-login")
	general.tick()
	general.git(general.origin, "update-ref", "refs/heads/12-fix-login", head)
	general.until("goes on", func() bool { return general.slot().Phase == phaseReview })
}

func TestChatHeldTaskIsNotLaunched(t *testing.T) {
	t.Parallel()
	general, docs := away(t, waitingWork)
	docs.until("the agent works", docs.works)
	docs.tick()
	noError(t, Handoff(docs.svc.Dir, docs.slot().Worktree))
	docs.comment(12, "writer", "/transfer "+first)
	docs.tick()
	docs.tick()
	if claim := docs.claimOf(12); claim.Owner != "docs" || claim.Handover == nil || !claim.Task.Chat {
		t.Fatalf("the chat keeps the task: %+v", claim)
	}
	// The machine of the chat is gone.
	runs := general.tasks()
	later(25*time.Hour, general)
	general.until("received", func() bool { return general.slot().Provisioned })
	general.settle()
	if item := general.slot(); item.Wait != retry.WaitChat || general.tasks() != runs {
		t.Fatalf("%+v", item)
	}
	noError(t, Release(general.svc.Dir, general.slot().Worktree))
	general.until("released", general.works)
}

// lanes are two instances with one ready task each. The first one lands.
func lanes(t *testing.T, settings string) (*rig, *rig) {
	t.Helper()
	a := landRig(t, ownFile, settings)
	a.tick()
	b := a.second("docs", `{"takeLabels": ["docs"]}`)
	b.tick()
	a.issue("go", "docs")
	a.other(40)
	together("both are ready", func() bool {
		a.passAll()
		b.passAll()
		return a.slotOf("40").Phase == phaseReview && b.slot().Phase == phaseReview
	}, a, b)
	return a, b
}

func askLand(t *testing.T, r *rig, issue int) {
	t.Helper()
	_, err := SetLand(r.svc.Dir, issue, true)
	noError(t, err)
}

func TestTwoInstancesLandThroughOneQueue(t *testing.T) {
	t.Parallel()
	a, b := lanes(t, "")
	askLand(t, b, 12)
	together("the owner says it is ready", func() bool { return a.claimOf(12).Ready != "" }, b)
	askLand(t, a, 40)
	var joined []int
	together("both land", func() bool {
		if batch := a.batch(); len(batch.Issues()) > len(joined) {
			joined = batch.Issues()
		}
		a.passAll()
		return len(a.slots())+len(b.slots()) == 0
	}, a, b)
	slices.Sort(joined)
	if !slices.Equal(joined, []int{12, 40}) || b.queue().Batch != nil {
		t.Fatalf("%v", joined)
	}
	for _, issue := range []int{12, 40} {
		if claim := a.claimOf(issue); !claim.Ended {
			t.Fatalf("%+v", claim)
		}
	}
	files := a.git(a.origin, "ls-tree", "--name-only", "main")
	a.contains(files, "file-12-fix-login.txt", "file-40-")
}

// The landing instance goes on while the owner does not look.
func TestLandedTaskIsNotLandedAgain(t *testing.T) {
	t.Parallel()
	for name, linear := range map[string]string{"merge": "", "squash": `"baseBranchRules":{"linearHistory":true}`} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a, b := lanes(t, linear)
			askLand(t, b, 12)
			together("the owner says it is ready", func() bool { return a.claimOf(12).Ready != "" }, b)
			a.until("it landed", func() bool { a.passAll(); return a.claimOf(12).Return != nil })
			main := a.git(a.origin, "rev-parse", "main")
			for range 5 {
				a.tick()
				a.settle()
			}
			if claim := a.claimOf(12); claim.Return.Kind != claims.ReturnLanded || claim.Ready != "" || a.queue().Batch != nil {
				t.Fatalf("%+v %+v", claim, a.queue())
			}
			b.until("the owner finishes", func() bool { b.clock = b.clock.Add(time.Minute); return len(b.slots()) == 0 })
			if a.git(a.origin, "rev-parse", "main") != main || !b.claimOf(12).Ended {
				t.Fatalf("%+v", b.claimOf(12))
			}
		})
	}
}

func TestFailedLandingReturnsToItsOwner(t *testing.T) {
	t.Parallel()
	a, b := lanes(t, "")
	askLand(t, b, 12)
	together("the owner has the failure", func() bool {
		if batch := a.batch(); batch.State == landing.Testing {
			a.ci(batch.Candidate, landing.Branch, "completed", "failure")
		}
		return b.slot().QueueFails == 1
	}, a, b)
	if item := b.slot(); !item.Land || !strings.Contains(item.Inbox+b.prompt(b.tasks()), "Failed checks: check") {
		t.Fatalf("%+v", item)
	}
	if len(a.slots()) != 1 || a.claimOf(12).Owner != "docs" {
		t.Fatalf("%+v", a.slots())
	}
}

func TestPullRequestLandsForAnotherOwner(t *testing.T) {
	t.Parallel()
	a, b := lanes(t, `"landing":{"method":"pull-request","mode":"command"}`)
	askLand(t, b, 12)
	together("it lands", func() bool { return len(b.slots()) == 0 }, b, a)
	if claim := a.claimOf(12); !claim.Ended || claim.Owner != "docs" {
		t.Fatalf("%+v", claim)
	}
}

func TestChangedClaimStopsTheBatch(t *testing.T) {
	t.Parallel()
	a, b := lanes(t, "")
	askLand(t, b, 12)
	askLand(t, a, 40)
	together("the batch is tested", func() bool { return len(a.batch().Issues()) == 2 && a.batch().State == landing.Testing }, b, a)
	in, err := a.svc.observe(bg)
	noError(t, err)
	in = a.svc.readShared(bg, in)
	slots := registry.File{Slots: a.slots()}
	queue := a.queue()
	a.svc.openLane(bg, in, &queue, &slots)
	// The transfer comes after the last look and before the reservation.
	noError(t, b.svc.claims.Update(bg, b.shared(), []int{12}, func(_ int, claim *claims.Claim) error {
		claim.Generation++
		return nil
	}))
	base := a.baseSHA()
	if err := a.svc.reserve(bg, in, &slots, []int{12, 40}, queue.Batch.Candidate); err == nil {
		t.Fatal("a changed claim was reserved")
	}
	if a.claimOf(40).Has(first, claims.OpLand) || a.baseSHA() != base {
		t.Fatal("a part of the batch is reserved")
	}
}

func TestSilentLanderIsReported(t *testing.T) {
	t.Parallel()
	a, b := lanes(t, "")
	askLand(t, b, 12)
	b.tick()
	later(25*time.Hour, b)
	b.until("the owner asks", func() bool { return b.slot().LandStop })
	b.contains(b.said(), "merges for this repository and has been silent since", "/land")
	if !strings.Contains(b.labels(), "needs-input") || b.shared().Roles[claims.RoleLanding] != first {
		t.Fatal(b.labels())
	}
	b.comment(12, "writer", "/land")
	later(25*time.Hour, a)
	together("it lands", func() bool { a.passAll(); return len(b.slots()) == 0 }, a, b)
}

func TestRecordsThatGitHubRefuses(t *testing.T) {
	t.Parallel()
	r := newRig(t, doneWork)
	r.runner.fail["push --quiet"] = true
	r.issue("go")
	r.tick()
	r.tick()
	beat, err := registry.LoadHeartbeat(r.svc.Dir.Heartbeat())
	noError(t, err)
	if len(r.slots()) != 0 || !strings.Contains(beat.Error, "refs/fedor/") {
		t.Fatalf("%+v %+v", beat, r.slots())
	}
	r.runner.fail["ls-remote origin"] = true
	r.tick()
	r.runner.fail = map[string]bool{}
	r.until("work starts", func() bool { return len(slices.Collect(maps.Keys(r.slots()))) == 1 })
}

func TestRoleMovesDuringAPush(t *testing.T) {
	t.Parallel()
	a, b := lanes(t, "")
	// GitHub takes its time with the push to the base branch.
	open := a.tools + "/open"
	put(t, a.origin+"/hooks/pre-receive", "#!/bin/sh\nwhile read -r _ _ ref; do\n  while [ \"$ref\" = refs/heads/main ] && [ ! -f '"+open+"' ]; do sleep 0.05; done\ndone\n")
	askLand(t, b, 12)
	together("the push is on its way", func() bool {
		a.passAll()
		return a.batch().State == landing.Pushing
	}, a, b)
	view := a.shared()
	noError(t, a.svc.claims.Announce(bg, view, "docs", view.Instances["docs"], []string{claims.RoleLanding}))
	for range 3 {
		a.tick()
	}
	if a.queue().Batch == nil {
		t.Fatal("the push was forgotten")
	}
	put(t, open, "")
	together("the old lander ends its push", func() bool { return a.queue().Batch == nil && len(b.slots()) == 0 }, a, b)
	askLand(t, a, 40)
	together("the new lander goes on", func() bool {
		b.passAll()
		return a.queue().Batch == nil && len(a.slots()) == 0
	}, a, b)
}

func TestTransferInOneCheckout(t *testing.T) {
	t.Parallel()
	general := newRig(t, waitingWork)
	general.tick()
	docs := general.beside("docs", `{"takeLabels": ["docs"]}`)
	docs.tick()
	general.issue("go", "docs")
	docs.until("the agent works", func() bool { return docs.works() && read(docs.slot().Worktree+"/work.txt") != "" })
	docs.comment(12, "writer", "/transfer "+first)
	together("the receiver works", func() bool { return general.works() && len(docs.slots()) == 0 }, docs, general)
	general.contains(general.said(), "Its unsent work is in the branch `12-fix-login-docs-0`")
	put(t, general.tools+"/finish", "")
	general.until("the receiver publishes", func() bool { return general.slot().Phase == phaseReview })
}

// TestClaimChangesBeforeTheMerge moves a task at the very moment when the
// landing instance registers its merge.
func TestClaimChangesBeforeTheMerge(t *testing.T) {
	t.Parallel()
	for want, settings := range map[string]string{"nothing is pushed": "", "the merge was not sent": `"landing":{"method":"pull-request"}`} {
		t.Run(want, func(t *testing.T) {
			t.Parallel()
			a, b := lanes(t, settings)
			askLand(t, b, 12)
			moved := false
			a.runner.before = func(call string) {
				_, file, ok := strings.Cut(call, " -F ")
				file, _, _ = strings.Cut(file, " ")
				if moved || !ok || !strings.Contains(read(file), `"kind":"land"`) {
					return
				}
				moved = true
				noError(t, b.svc.claims.Update(bg, b.shared(), []int{12}, func(_ int, claim *claims.Claim) error {
					claim.Generation++
					return nil
				}))
			}
			together("the merge stops", func() bool {
				a.passAll()
				return strings.Contains(a.log(), want)
			}, a, b)
			if text := a.git(a.origin, "ls-tree", "--name-only", "main"); strings.Contains(text, "file-12") {
				t.Fatal(text)
			}
		})
	}
}

func TestChangeOfOwnerIsSavedOrReported(t *testing.T) {
	t.Parallel()
	general, docs := away(t, waitingWork)
	docs.until("the agent works", docs.works)
	docs.tick()
	noError(t, docs.svc.claims.Update(bg, docs.shared(), []int{12}, func(_ int, claim *claims.Claim) error {
		claim.Owner, claim.Generation = first, 1
		return nil
	}))
	for last, r := range map[string]*rig{"branch -D 12-": docs, "issue view 12": general} {
		r.runner.before = func(call string) {
			if strings.Contains(call, last) {
				inTheWay(t, r.svc.Dir.Slots())
			}
		}
		if err := r.svc.Tick(bg); err == nil {
			t.Fatalf("%s did not save its tasks", r.name)
		}
	}
}
