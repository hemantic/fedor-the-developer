package loop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/diagnose"
	"github.com/hemantic/fedor-the-developer/internal/github"
	"github.com/hemantic/fedor-the-developer/internal/landing"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/internal/safety"
)

const (
	openPull  = `{"state":"OPEN","headRefOid":"head","baseRefName":"main","mergeStateStatus":"CLEAN"}`
	noRules   = `{"rules":[{"name":"nativeMergeQueue","state":"absent"}]}`
	lintRule  = `{"rules":[{"name":"nativeMergeQueue","state":"absent"},{"name":"requiredChecks","state":"known","value":["lint"]}]}`
	greenRun  = `[{"databaseId":3,"headSha":"head","status":"completed","conclusion":"success"}]`
	closedRun = `[{"databaseId":3,"headSha":"head","status":"in_progress","conclusion":""},{"databaseId":4,"headSha":"x","status":"completed","conclusion":"success"}]`
)

// landing12 is issue 12 at the entry to landing, with everything in order.
func landing12(t *testing.T, answers ...[2]string) (*Service, stepInput, registry.Slot) {
	t.Helper()
	calm := [][2]string{{"pr view", openPull}, {"/reviews", "[]"}, {"rules/branches", "[]"}, {"run list", greenRun}, {"run view", `{"jobs":[]}`}, {"rev-parse", "base"}}
	svc, in, item := bare(t, append(answers, calm...)...)
	put(t, svc.Dir.BranchRules(), noRules)
	in.layers.Process.BaseBranch = "main"
	in.layers.Process.Landing.Mode = "command"
	in.baseRead = true
	item.Phase, item.Wait, item.Land = phaseReview, retry.WaitPerson, true
	return svc, in, item
}

func TestAdmitWaitsForAnswers(t *testing.T) {
	t.Parallel()
	svc, in, item := landing12(t)
	if after := svc.awaitLand(bg, in, item); after.Wait != retry.WaitLanding {
		t.Fatalf("%+v", after)
	}
	for name, answer := range map[string][2]string{
		"pull request": {"pr view", "!down"}, "reviews": {"/reviews", "!down"}, "base runs": {"--branch", "!down"},
		"base jobs": {"run view", "!down"}, "runs of the head": {"--commit", "!down"}, "closed": {"pr view", `{"state":"CLOSED"}`},
		"merge state": {"pr view", strings.Replace(openPull, "CLEAN", "UNKNOWN", 1)},
		"writer":      {"/reviews", `[{"id":1,"state":"APPROVED","user":{"login":"a"}}]`},
	} {
		svc, in, item := landing12(t, answer, [2]string{"permission", "!down"})
		if name == "merge state" {
			in.layers.Process.Landing.Method = "pull-request"
			put(t, svc.Dir.BranchRules(), `{"rules":[{"name":"nativeMergeQueue","state":"absent"},{"name":"mergeMethods","value":["squash"]}]}`)
		}
		if after := svc.awaitLand(bg, in, item); after.Wait != retry.WaitPerson || after.Reason != "" || len(after.LandNotices) != 0 {
			t.Fatalf("%s: %+v", name, after)
		}
	}
}

func TestAdmitSendsBack(t *testing.T) {
	t.Parallel()
	svc, in, item := landing12(t, [2]string{"--commit", "[]"})
	if after := svc.awaitLand(bg, in, item); after.Wait != retry.WaitCI || after.Phase != phaseImplement {
		t.Fatalf("no evidence for the head: %+v", after)
	}
	svc, in, item = landing12(t, [2]string{"pr view", strings.Replace(openPull, "CLEAN", "DIRTY", 1)}, [2]string{"push", "!no push"})
	if after := svc.awaitLand(bg, in, item); after.Phase != phaseReview {
		t.Fatalf("the update was not pushed: %+v", after)
	}
	svc, in, item = landing12(t)
	in.layers.Process.CI.Enabled = false
	if after := svc.awaitLand(bg, in, item); after.Reason != CIOffAnswer {
		t.Fatalf("%+v", after)
	}
}

func TestUnreadableRulesDecideNothing(t *testing.T) {
	t.Parallel()
	svc, in, item := landing12(t)
	inTheWay(t, svc.Dir.BranchRules())
	view := github.PullState{Head: "head", Base: "main"}
	for name, check := range map[string]landCheck{"reviews": svc.checkReviews, "rules": svc.checkRules, "required": svc.checkRequired} {
		if _, known := check(bg, in, item, view); known {
			t.Fatal(name)
		}
	}
	queue := landing.Queue{}
	item.Wait = retry.WaitLanding
	svc.buildBatch(in, &queue, &registry.File{Slots: map[string]registry.Slot{"12": item}})
	if queue.Batch != nil {
		t.Fatal("a batch without rules")
	}
	batch := &landing.Batch{State: landing.Testing, Members: []landing.Member{{Issue: 12, Head: "head"}}}
	queue.Batch = batch
	noError(t, svc.batchPassed(bg, in, &queue, &registry.File{}))
	if queue.Batch == nil {
		t.Fatal("the candidate waits for the rules")
	}
	svc, in, item = landing12(t, [2]string{"diff", "!down"})
	item.Land = false
	if _, known := svc.checkGate(bg, in, item, view); known {
		t.Fatal("unknown files")
	}
}

func TestBaseChecksThatRunNow(t *testing.T) {
	t.Parallel()
	svc, in, item := landing12(t, [2]string{"run list", closedRun})
	if reason, known := svc.checkBase(bg, in, item, github.PullState{Base: "main"}); reason != "" || !known {
		t.Fatal("the last finished run counts")
	}
}

func TestLandLabelWithoutAnswers(t *testing.T) {
	t.Parallel()
	removed := `[{"event":"unlabeled","actor":{"login":"writer"},"label":{"name":"land"}}]`
	pull := safety.Pull{Number: 30}
	for name, answers := range map[string][][2]string{
		"issue events": {{"issues/12/events", "!down"}},
		"pull events":  {{"issues/12/events", removed}, {"issues/30/events", "!down"}},
		"access":       {{"issues/12/events", removed}, {"issues/30/events", "[]"}, {"permission", "!down"}},
	} {
		svc, in, item := landing12(t, answers...)
		item.LandLabel = true
		if after := svc.syncLand(bg, in, item, github.Issue{}, pull); !after.Land || !after.LandLabel {
			t.Fatal(name)
		}
	}
	svc, in, item := landing12(t, [2]string{"issue edit", "!down"})
	if after := svc.syncLand(bg, in, item, github.Issue{}, pull); after.LandLabel {
		t.Fatal("the label was not set")
	}
	svc.logged(t, "label land was not set")
}

func TestSetLand(t *testing.T) {
	t.Parallel()
	svc, _, item := bare(t)
	noError(t, registry.SaveSlots(svc.Dir.Slots(), registry.File{Slots: map[string]registry.Slot{"12": item}}))
	after, err := SetLand(svc.Dir, 30, true)
	if err != nil || !after.Land {
		t.Fatal(after, err)
	}
	if after, err = SetLand(svc.Dir, 12, false); err != nil || after.Land {
		t.Fatal(after, err)
	}
	if _, err = SetLand(svc.Dir, 5, true); err == nil || !strings.Contains(err.Error(), "5 is not a task") {
		t.Fatal(err)
	}
	inTheWay(t, svc.Dir.Slots())
	if _, err = SetLand(svc.Dir, 12, true); err == nil {
		t.Fatal("unreadable slots")
	}
	inTheWay(t, svc.Dir.StateLock())
	if _, err = SetLand(svc.Dir, 12, true); err == nil {
		t.Fatal("no lock")
	}
}

func TestLandingThatCannotBeSaved(t *testing.T) {
	t.Parallel()
	svc, in, item := landing12(t)
	in.layers.Process.Landing.Method = "pull-request"
	put(t, svc.Dir.BranchRules(), `{"rules":[{"name":"nativeMergeQueue","state":"absent"},{"name":"mergeMethods","value":["squash"]}]}`)
	item.Wait = retry.WaitLanding
	slots := registry.File{Slots: map[string]registry.Slot{"12": item}}
	inTheWay(t, svc.Dir.Slots())
	if _, err := svc.stepLanding(bg, in, &slots); err == nil {
		t.Fatal("the merge needs a saved request")
	}
	batch := landing.Queue{Batch: &landing.Batch{State: landing.Testing, Base: "base", Candidate: "head", Members: []landing.Member{{Issue: 12, Head: "head"}}}}
	if err := svc.pushCandidate(bg, in, &batch, &slots); err == nil {
		t.Fatal("the push needs a saved request")
	}
	in.layers.Process.Landing.Method = "queue"
	if err := svc.stepQueue(bg, in, &batch, &slots); err == nil {
		t.Fatal("the tick ends with the reason")
	}
	item.HeadSHA = "old"
	slots.Slots["12"] = item
	if err := svc.mergePull(bg, in, &slots, "12"); err != nil || slots.Slots["12"].HeadSHA != "head" {
		t.Fatal("a new head goes back to the checks")
	}
}

func TestResolveMergeWaits(t *testing.T) {
	t.Parallel()
	svc, in, item := landing12(t, [2]string{"pr list", "!down"})
	item.MergeSent, item.Candidate = time.Now().Add(-time.Hour), "candidate"
	if after := svc.resolveMerge(bg, in, item); after.MergeSent.IsZero() {
		t.Fatal("GitHub is down")
	}
	in.baseRead = false
	if after := svc.resolveMerge(bg, in, item); after.MergeSent.IsZero() {
		t.Fatal("the base branch was not read")
	}
	svc, in, _ = landing12(t, [2]string{"pr close", "!down"}, [2]string{"pr list", "[]"})
	if after := svc.resolveMerge(bg, in, item); after.MergeSent.IsZero() || after.Closed {
		t.Fatal("the pull request was not closed")
	}
	svc.logged(t, "pull request 30 was not closed")
}

func TestReadyForReviewTriesAgain(t *testing.T) {
	t.Parallel()
	draft := strings.Replace(openPull, `"OPEN"`, `"OPEN","isDraft":true`, 1)
	for name, answers := range map[string][][2]string{"unknown": {{"pr view", "!down"}}, "not ready": {{"pr view", draft}, {"pr ready", "!down"}}, "new head": {{"pr view", strings.Replace(draft, "head", "new", 1)}}} {
		svc, in, item := landing12(t, answers...)
		item.Draft = true
		if after := svc.readyForReview(bg, in, item); !after.Draft || after.Wait != retry.WaitCI || after.Phase != phaseImplement {
			t.Fatalf("%s: %+v", name, after)
		}
	}
	svc, _, item := bare(t)
	item.Wait = retry.WaitCI
	if after := svc.readyLater(item); !after.CISince.IsZero() {
		t.Fatal("the watch started again")
	}
}

func queued(item registry.Slot, state landing.State) (*landing.Queue, *registry.File) {
	item.Wait = retry.WaitLanding
	members := []landing.Member{{Issue: 12, Head: item.HeadSHA}}
	return &landing.Queue{Batch: &landing.Batch{State: state, Base: "base", Candidate: "head", Members: members, Since: time.Now()}}, &registry.File{Slots: map[string]registry.Slot{"12": item}}
}

func TestQueueJobsThatFail(t *testing.T) {
	t.Parallel()
	svc, in, item := landing12(t)
	queue, slots := queued(item, landing.Building)
	broken := jobResult{err: os.ErrInvalid}
	svc.endBuild(bg, in, queue, slots, broken)
	if queue.Batch != nil || slots.Slots["12"].LandStop {
		t.Fatal("the first failure is tried again")
	}
	queue.Batch, queue.Broken = &landing.Batch{Members: []landing.Member{{Issue: 12}}}, landTries-1
	svc.endBuild(bg, in, queue, slots, broken)
	if !slots.Slots["12"].LandStop {
		t.Fatal("a person looks at it")
	}
	queue, slots = queued(item, landing.Pushing)
	svc.endPush(bg, in, queue, slots, jobResult{output: "! [rejected] (fetch first)", err: os.ErrInvalid})
	if queue.Batch != nil || slots.Slots["12"].Wait != retry.WaitLanding {
		t.Fatal("the base branch moved")
	}
	queue, slots = queued(item, landing.Pushing)
	after := slots.Slots["12"]
	after.MergeSent = time.Now()
	slots.Slots["12"] = after
	svc.endPush(bg, in, queue, slots, jobResult{output: "the remote end hung up", err: os.ErrInvalid})
	if slots.Slots["12"].MergeSent.IsZero() || queue.Batch != nil {
		t.Fatal("the answer was lost")
	}
}

func TestQueueWithoutAnswers(t *testing.T) {
	t.Parallel()
	svc, in, item := landing12(t, [2]string{"rev-parse", "!down"})
	queue, slots := queued(item, landing.Testing)
	noError(t, svc.testBatch(bg, in, queue, slots))
	queue.Batch = nil
	svc.buildBatch(in, queue, slots)
	if queue.Batch != nil {
		t.Fatal("no base commit")
	}
	svc, in, item = landing12(t, [2]string{"run list", "!down"})
	queue, slots = queued(item, landing.Testing)
	noError(t, svc.testBatch(bg, in, queue, slots))
	if queue.Batch == nil {
		t.Fatal("unknown runs")
	}
	svc, in, item = landing12(t, [2]string{"workflow run", "!no trigger"})
	queue, slots = queued(item, landing.Testing)
	svc.retryBatch(bg, in, queue, slots, "lost")
	svc.logged(t, "CI was not started again")
	if queue.Batch == nil {
		t.Fatal("the next look counts")
	}
}

func TestCandidateWaitsForOtherRequiredChecks(t *testing.T) {
	t.Parallel()
	svc, in, item := landing12(t, [2]string{"check-runs", "{}"}, [2]string{"/status", "{}"})
	put(t, svc.Dir.BranchRules(), lintRule)
	queue, slots := queued(item, landing.Testing)
	noError(t, svc.batchPassed(bg, in, queue, slots))
	if queue.Batch == nil {
		t.Fatal("the check may still come")
	}
	queue.Batch.Since = time.Now().Add(-time.Hour)
	noError(t, svc.batchPassed(bg, in, queue, slots))
	if queue.Batch != nil || !slots.Slots["12"].LandStop {
		t.Fatal("the check never came")
	}
}

func TestQueueGivesTheDecisionToAPerson(t *testing.T) {
	t.Parallel()
	svc, in, item := landing12(t, [2]string{"--log-failed", "x"})
	item.QueueFails = landTries - 1
	queue, slots := queued(item, landing.Testing)
	svc.batchFailed(bg, in, queue, slots, diagnose.Run{RunID: 3, FailedChecks: []string{"check"}})
	if after := slots.Slots["12"]; !after.LandStop || after.QueueFails != 0 {
		t.Fatalf("%+v", after)
	}
	queue, slots = queued(item, landing.Testing)
	other := item
	other.Issue, other.Wait = 40, retry.WaitLanding
	slots.Slots["40"] = other
	queue.Batch.Members = append(queue.Batch.Members, landing.Member{Issue: 40, Head: "head"})
	queue.Failed = landing.Rounds
	svc.batchFailed(bg, in, queue, slots, diagnose.Run{RunID: 3, FailedChecks: []string{"check"}})
	if !slots.Slots["12"].LandStop || !slots.Slots["40"].LandStop || queue.Batch != nil {
		t.Fatal("the queue goes on without them")
	}
	queue, slots = queued(item, landing.Testing)
	slots.Slots["40"] = other
	queue.Batch.Members = append(queue.Batch.Members, landing.Member{Issue: 40, Head: "head"})
	svc.Runner = script{{"--commit base", "[]"}, {"--commit", `[{"databaseId":3,"headSha":"head","status":"completed","conclusion":"failure"}]`}, {"run view", `{"jobs":[{"name":"check","conclusion":"failure"}]}`}, {"rev-parse", "base"}}
	in.client = svc.gh(in.layers)
	noError(t, svc.testBatch(bg, in, queue, slots))
	if queue.Trial == nil {
		t.Fatal("without a run of the base the parts give the answer")
	}
}

func TestQueueTreeErrors(t *testing.T) {
	t.Parallel()
	members := []landing.Member{{Issue: 12, Head: "head", Branch: branch12}}
	svc, in, _ := bare(t, [2]string{"worktree add", "!no space"})
	if svc.buildCandidate(bg, in, "base", members, false).err == nil {
		t.Fatal("no worktree")
	}
	svc, in, _ = bare(t, [2]string{"merge --no-ff", "!conflict"}, [2]string{"reset", "!broken"})
	if svc.buildCandidate(bg, in, "base", members, false).err == nil {
		t.Fatal("the worktree cannot be cleaned")
	}
	if svc.joinMember(bg, "", members[0], true) != nil {
		t.Fatal("squash")
	}
	svc.Runner = script{{"--squash", "!conflict"}}
	if svc.joinMember(bg, "", members[0], true) == nil {
		t.Fatal("squash conflict")
	}
	noError(t, os.MkdirAll(svc.queueTree(), 0o755))
	svc.Runner = script{{"--show-toplevel", svc.queueTree()}, {"checkout", "!broken"}}
	if svc.detachedTree(bg, svc.queueTree(), "base") == nil {
		t.Fatal("checkout")
	}
	svc.Runner = script{{"--show-toplevel", "!not a git repository"}}
	for range damagedAfter {
		_ = svc.detachedTree(bg, svc.queueTree(), "base")
	}
	if _, err := os.Stat(svc.queueTree()); err == nil {
		t.Fatal("the damaged worktree is still there")
	}
	noError(t, os.MkdirAll(svc.queueTree(), 0o755))
	noError(t, os.RemoveAll(filepath.Join(svc.Dir.History(), "damaged")))
	put(t, filepath.Join(svc.Dir.History(), "damaged"), "")
	for range damagedAfter {
		_ = svc.detachedTree(bg, svc.queueTree(), "base")
	}
	if _, err := os.Stat(svc.queueTree()); err != nil {
		t.Fatal("the damaged worktree was not kept")
	}
}

func TestReviewErrors(t *testing.T) {
	t.Parallel()
	svc, in, item := landing12(t, [2]string{"worktree add", "!no space"})
	item.Phase = phaseCheck
	if after := svc.launchReview(bg, in, item); after.Wait != retry.WaitRetry || !strings.Contains(after.Reason, "no space") {
		t.Fatalf("%+v", after)
	}
	item.Reviewed = "head"
	if after := svc.launchReview(bg, in, item); after.Phase != phaseReview {
		t.Fatal("this head was reviewed")
	}
	item.Reviewed = ""
	svc.Runner = script{}
	in.layers.Harness.Command = "/missing/harness"
	if after := svc.launchReview(bg, in, item); after.SessionPID != 0 || after.Phase != phaseCheck {
		t.Fatalf("%+v", after)
	}
	path := filepath.Join(svc.reviewTree(12), ".dispatch", "review.json")
	for _, text := range []string{"{", "{}"} {
		put(t, path, text)
		if _, err := readFindings(svc.reviewTree(12)); err == nil {
			t.Fatal(text)
		}
	}
	put(t, path, `{"findings":[{"text":"A typo."}]}`)
	svc.Runner = script{{"pr comment", "!down"}, {"worktree remove", "!busy"}}
	in.client = svc.gh(in.layers)
	if after := svc.afterReview(bg, in, item, time.Time{}); after.Phase != phaseReview {
		t.Fatalf("%+v", after)
	}
	svc.logged(t, "the review was not posted")
	svc.logged(t, "was not removed")
	svc.cleanupOrphans(bg, in, registry.File{})
}
