package loop

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/claims"
	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/github"
	"github.com/hemantic/fedor-the-developer/internal/harness"
	"github.com/hemantic/fedor-the-developer/internal/landing"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/internal/safety"
	"github.com/hemantic/fedor-the-developer/internal/sdlc"
)

const (
	openIssue = `{"number":12,"title":"Fix login","body":"b","state":"OPEN","labels":[]}`
)

var (
	refuse   = [2]string{"git push", "!down"}
	noEdit   = [2]string{"issue edit", "!down"}
	issue12  = [2]string{"issue view", openIssue}
	noAnswer = [2]string{"issue view", "!down"}
)

// owned is a service that owns ticket 12, on its own among the instances.
func owned(t *testing.T, answers ...[2]string) (*Service, stepInput, registry.Slot) {
	t.Helper()
	svc, in, item := bare(t, append(answers, [2]string{"hash-object", "tree"}, [2]string{"commit-tree", "new"})...)
	view, err := svc.claims.Read(bg)
	noError(t, err)
	view.Claims[12] = claims.Claim{Owner: svc.me(), Attempt: 1, Task: claims.Task{PR: 30}}
	view.Instances[svc.me()] = claims.Instance{Active: time.Now()}
	view.Instances["other"] = claims.Instance{Active: time.Now()}
	view.Roles[claims.RoleLanding] = svc.me()
	in.view, in.baseRead = view, true
	in.client.Guard = func(ctx context.Context, number int, write func() error) error {
		return svc.guarded(ctx, view, number, write)
	}
	item.Announced = true
	return svc, in, item
}

func change(in stepInput, edit func(*claims.Claim)) {
	claim := in.view.Claims[12]
	edit(&claim)
	in.view.Claims[12] = claim
}

func handover(to string) func(*claims.Claim) {
	return func(claim *claims.Claim) { claim.Handover = &claims.Handover{To: to} }
}

func ended(claim *claims.Claim) { claim.Ended = true }

func TestWritesNeedTheClaim(t *testing.T) {
	t.Parallel()
	svc, in, item := owned(t)
	change(in, handover("other"))
	if err := svc.begin(bg, in.view, 12, claims.OpPublish); !errors.Is(err, errHandover) {
		t.Fatal(err)
	}
	if _, ok := svc.updateFromBase(bg, in, item); ok {
		t.Fatal("the branch changed during a transfer")
	}
	item.Job = registry.JobPublish
	if after := svc.stepJob(bg, in, item); after.Job != registry.JobPublish || svc.jobs.busy(12) {
		t.Fatalf("%+v", after)
	}
	svc.logged(t, "nothing is published")
	change(in, func(claim *claims.Claim) { claim.Owner, claim.Handover = "other", nil })
	in.view.Roles[claims.RoleLanding] = "other"
	if err := svc.begin(bg, in.view, 12, claims.OpPublish); !errors.Is(err, errForeign) {
		t.Fatal(err)
	}
	wrote := 0
	write := func() error { wrote++; return nil }
	noError(t, svc.guarded(bg, in.view, 99, write))
	if err := svc.guarded(bg, in.view, 30, write); err == nil || wrote != 1 {
		t.Fatalf("%v %d", err, wrote)
	}
}

func TestClaimsThatGitHubRefuses(t *testing.T) {
	t.Parallel()
	svc, in, item := owned(t, refuse)
	in.githubOK = true
	if svc.endClaim(bg, in, item) {
		t.Fatal("the claim is not ended")
	}
	svc.settleLand(bg, in, []int{12}, svc.me(), landing.Moved)
	change(in, func(claim *claims.Claim) { claim.Begin(claims.Op{By: svc.me(), Kind: claims.OpLand, ID: "c"}) })
	svc.settleLand(bg, in, []int{12}, svc.me(), landing.Moved)
	svc.logged(t, "the result of a landing was not recorded")
	change(in, func(claim *claims.Claim) { claim.Ops, claim.Handover = nil, &claims.Handover{To: "other"} })
	svc.commitHandover(bg, in, 12, claims.Task{})
	svc.logged(t, "the transfer was not finished")
	change(in, func(claim *claims.Claim) {
		claim.Handover, claim.Ready, claim.Return = nil, "head", &claims.Return{Kind: claims.ReturnAgain}
	})
	item.Wait = retry.WaitLanding
	if after := svc.takeReturn(bg, in, item); after.Wait != retry.WaitLanding {
		t.Fatalf("%+v", after)
	}
	item.Holder, item.Return = "other", &claims.Return{Kind: claims.ReturnAgain}
	slots := registry.File{Slots: map[string]registry.Slot{"12": item}}
	svc.closeLane(bg, in, &slots)
	svc.logged(t, "did not get the result of the merge")

	in.view = nil
	if !svc.endClaim(bg, in, item) || svc.transfer(bg, in, 12, github.Comment{}) {
		t.Fatal("without records there is nothing to end or to move")
	}
}

func TestClaimsThatChangedMeanwhile(t *testing.T) {
	t.Parallel()
	svc, in, item := owned(t)
	if err := svc.claim(bg, in, item); !errors.Is(err, claims.ErrLost) {
		t.Fatal(err)
	}
	item.Generation = 1
	if !svc.endClaim(bg, in, item) || in.view.Claims[12].Ended {
		t.Fatal("the claim of another generation was ended")
	}
	// The view shows a transfer, and the claim belongs to somebody else.
	change(in, func(claim *claims.Claim) { claim.Owner, claim.Handover = "other", &claims.Handover{To: "x"} })
	svc.dropHandover(bg, in, 12)
	if in.view.Claims[12].Handover == nil {
		t.Fatal("the transfer of another owner was dropped")
	}
	change(in, ended)
	item.Holder, item.Return = "other", &claims.Return{Kind: claims.ReturnAgain}
	svc.closeLane(bg, in, &registry.File{Slots: map[string]registry.Slot{"12": item}})
	if in.view.Claims[12].Return != nil {
		t.Fatal("an ended claim got a result")
	}
	change(in, func(claim *claims.Claim) { claim.Notice = in.view.Silence("other") })
	before := claims.Claim{Owner: "other"}
	svc.noticeSilence(bg, in, github.Issue{Number: 12}, before)
}

func TestSyncSkipsWhatIsWritten(t *testing.T) {
	t.Parallel()
	svc, in, item := owned(t)
	slots := registry.File{Slots: map[string]registry.Slot{"12": item}}
	next, err := json.Marshal(svc.settled(in, slots, 12, in.view.Claims[12]))
	noError(t, err)
	// The same change arrived already, so nothing is left to write.
	svc.claims.Runner = script{refuse, {"ls-remote", "theirs\trefs/fedor/claims/12"}, {"log --no-walk", "theirs " + string(next)}, {"commit-tree", "new"}}
	svc.syncClaims(bg, in, slots)
	if in.view.Claims[12].Task.Branch != item.Branch {
		t.Fatalf("%+v", in.view.Claims[12])
	}
}

func TestAnnouncementIsRepeated(t *testing.T) {
	t.Parallel()
	for _, needle := range []string{"--add-label", "--remove-label", "issue comment"} {
		svc, in, item := owned(t, [2]string{needle, "!down"})
		item.Announced = false
		if after := svc.stepOwned(bg, in, item); after.Announced {
			t.Fatal(needle)
		}
	}
}

func TestSilenceProblems(t *testing.T) {
	t.Parallel()
	svc, in, item := owned(t, noEdit)
	in.view.Instances["other"] = claims.Instance{}
	change(in, func(claim *claims.Claim) { claim.Owner = "other" })
	svc.noticeSilence(bg, in, github.Issue{Number: 12}, in.view.Claims[12])
	svc.logged(t, "label needs-input was not set")
	change(in, func(claim *claims.Claim) { claim.Owner, claim.Marked = svc.me(), true })
	svc.clearMark(bg, in, item)
	if !in.view.Claims[12].Marked {
		t.Fatal("the mark is still on GitHub")
	}

	svc, in, _ = owned(t, noAnswer)
	in.view.Instances["other"] = claims.Instance{}
	in.view.Roles[claims.RoleGeneral] = svc.me()
	change(in, func(claim *claims.Claim) { claim.Owner = "other" })
	svc.watchSilent(bg, in)
	if in.view.Claims[12].Notice != "" {
		t.Fatal("nobody read the issue")
	}
}

func TestYieldProblems(t *testing.T) {
	t.Parallel()
	svc, in, item := owned(t, noAnswer)
	change(in, handover("other"))
	item.Job = registry.JobPublish
	if after := svc.stepOwned(bg, in, item); after.Job != registry.JobPublish {
		t.Fatal("GitHub did not answer")
	}

	svc, in, item = owned(t, issue12)
	change(in, handover("other"))
	item.Job = registry.JobPublish
	if after := svc.stepOwned(bg, in, item); after.Job != registry.JobNone || in.view.Claims[12].Owner != "other" {
		t.Fatalf("%+v %+v", after, in.view.Claims[12])
	}

	// The publication ended while the command arrived.
	svc, in, item = owned(t, issue12)
	change(in, func(claim *claims.Claim) {
		handover("other")(claim)
		claim.Begin(claims.Op{By: svc.me(), Kind: claims.OpPublish})
	})
	item.Job = registry.JobPublish
	svc.jobs.done[12] = jobResult{head: "next", hasDiff: true, outcome: &safety.Outcome{Status: "done", Valid: true}}
	svc.stepOwned(bg, in, item)
	if claim := in.view.Claims[12]; claim.Owner != "other" || claim.Task.Head != "next" || claim.Task.Wait != retry.WaitCI {
		t.Fatalf("%+v", claim)
	}
	item.Job = registry.JobProvision
	if after := svc.recordJob(in, item, jobResult{}); after.Job != registry.JobNone {
		t.Fatalf("%+v", after)
	}
	item.Job = registry.JobPublish
	if after := svc.recordJob(in, item, jobResult{err: os.ErrInvalid, head: "x"}); after.HeadSHA != item.HeadSHA {
		t.Fatalf("%+v", after)
	}
}

func TestReconcileOps(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		answers [][2]string
		op      claims.Op
		sent    bool
		settled bool
	}{
		"a label is set again":       {nil, claims.Op{Kind: claims.OpLabels, Unknown: true}, false, true},
		"the answer came":            {nil, claims.Op{Kind: claims.OpPublish}, true, true},
		"the push arrived":           {[][2]string{{"ls-remote --heads", "head\tx"}, {"rev-parse HEAD", "head"}}, claims.Op{Kind: claims.OpPublish, Unknown: true}, false, true},
		"the push did not arrive":    {[][2]string{{"ls-remote --heads", "old\tx"}, {"rev-parse HEAD", "head"}}, claims.Op{Kind: claims.OpPublish, Unknown: true}, false, false},
		"the pull request is merged": {[][2]string{{"pr view", `{"state":"MERGED","headRefOid":"head"}`}}, claims.Op{Kind: claims.OpLand, ID: "head", Unknown: true}, false, true},
		"the pull request waits":     {[][2]string{{"pr view", `{"state":"OPEN","headRefOid":"head"}`}}, claims.Op{Kind: claims.OpLand, ID: "head", Unknown: true}, false, false},
		"the candidate is in main":   {nil, claims.Op{Kind: claims.OpLand, ID: "candidate", Unknown: true}, false, true},
		"the candidate still fits":   {[][2]string{{"--is-ancestor candidate", "!no"}}, claims.Op{Kind: claims.OpLand, ID: "candidate", Unknown: true}, false, false},
	} {
		svc, in, item := owned(t, test.answers...)
		test.op.By = svc.me()
		change(in, func(claim *claims.Claim) { claim.Begin(test.op) })
		if test.sent {
			svc.answered(12, test.op.Kind, nil)
		}
		svc.reconcileOps(bg, in, item)
		if got := in.view.Claims[12].Settled(); got != test.settled {
			t.Fatalf("%s: %+v", name, in.view.Claims[12])
		}
	}
}

func TestTransfersThatWait(t *testing.T) {
	t.Parallel()
	comment := `[{"id":5,"body":"/transfer other","user":{"login":"writer"}}]`
	svc, in, _ := owned(t, [2]string{"/comments", comment}, [2]string{"collaborators", "!down"})
	svc.readTransfers(bg, in, 12, 0)
	if in.view.Claims[12].Command != 0 {
		t.Fatal("nobody knows whether the person may do that")
	}
	svc, in, _ = owned(t, refuse, [2]string{"/comments", comment}, [2]string{"collaborators", `{"permission":"write"}`})
	svc.readTransfers(bg, in, 12, 0)
	if in.view.Claims[12].Command != 0 {
		t.Fatal("the command was not recorded")
	}
}

func TestLeavingProblems(t *testing.T) {
	t.Parallel()
	svc, in, item := owned(t)
	svc.jobs.running[12] = true
	if _, left := svc.leave(bg, in, item); left {
		t.Fatal("a job still runs")
	}
	delete(svc.jobs.running, 12)
	noError(t, os.RemoveAll(item.Worktree))
	if _, left := svc.leave(bg, in, item); !left {
		t.Fatal("there is no worktree to keep")
	}
	svc, in, item = owned(t, [2]string{"status", "!down"}, [2]string{"rev-parse", "!down"})
	if _, left := svc.leave(bg, in, item); left {
		t.Fatal("the work is not safe")
	}
	svc.logged(t, "stays")
}

func TestAdoptProblems(t *testing.T) {
	t.Parallel()
	task := claims.Task{Policy: "p", Branch: branch12, Head: "head"}
	adopt := func(task claims.Task, answers ...[2]string) (registry.Slot, error) {
		svc, in, _ := owned(t, answers...)
		in.policy.Processes = map[string]config.Process{"p": in.layers.Process}
		in.policy.Snapshots = map[string]sdlc.Version{}
		return svc.adopt(bg, in, 12, claims.Claim{Task: task})
	}
	for name, answers := range map[string][][2]string{
		"the branch cannot be read":    {{"ls-remote --heads", "!down"}},
		"the branch cannot be fetched": {{"ls-remote --heads", "head\tx"}, {"fetch", "!down"}},
		"the issue cannot be read":     {{"ls-remote --heads", "head\tx"}, noAnswer},
	} {
		if _, err := adopt(task, answers...); err == nil {
			t.Fatal(name)
		}
	}
	other := task
	other.Policy, other.Revision = "unknown", "r"
	if _, err := adopt(other, [2]string{"rev-parse --verify", "!missing"}); err == nil {
		t.Fatal("the version is not on the base branch")
	}
	if _, err := adopt(other, [2]string{"git show", "{}"}); err == nil {
		t.Fatal("the version is another one")
	}
	head := [2]string{"ls-remote --heads", "head\tx"}
	task.Wait, task.Saved = retry.WaitRetry, "saved"
	item, err := adopt(task, head, issue12)
	if err != nil || item.Wait != retry.WaitRunning || !strings.Contains(item.Inbox, "`saved`") {
		t.Fatalf("%+v %v", item, err)
	}
	task.Wait = retry.WaitLanding
	item, err = adopt(task, head, issue12)
	if err != nil || item.Phase != phaseReview || item.Wait != retry.WaitPerson {
		t.Fatalf("%+v %v", item, err)
	}
}

func TestStateIsSavedAfterAChangeOfOwner(t *testing.T) {
	t.Parallel()
	svc, in, item := owned(t)
	change(in, func(claim *claims.Claim) { claim.Owner = "other" })
	noError(t, os.RemoveAll(item.Worktree))
	inTheWay(t, svc.Dir.Slots())
	if err := svc.reconcile(bg, in, &registry.File{Slots: map[string]registry.Slot{"12": item}}); err == nil {
		t.Fatal("the task left and the file does not say so")
	}
	svc, in, _ = owned(t, issue12)
	in.policy.Active.ID = "p"
	in.policy.Processes = map[string]config.Process{"p": in.layers.Process}
	change(in, func(claim *claims.Claim) { claim.Task = claims.Task{Policy: "p"} })
	inTheWay(t, svc.Dir.Slots())
	if err := svc.adoptOwned(bg, in, &registry.File{Slots: map[string]registry.Slot{}, Attempts: map[string]int{}}); err == nil {
		t.Fatal("the task came and the file does not say so")
	}
}

func TestResultsForTheOwner(t *testing.T) {
	t.Parallel()
	svc, in, item := owned(t)
	item.Holder = "other"
	for kind, got := range map[string]registry.Slot{
		claims.ReturnWaits:    svc.landWaits(bg, in, item, "r"),
		claims.ReturnStopped:  svc.landStopped(bg, in, item, "t", "d"),
		claims.ReturnConflict: svc.refreshHead(bg, in, item),
		claims.ReturnMoved:    svc.mergeMoved(bg, in, item, "r"),
		claims.ReturnAgain:    svc.adoptHead(in, item, "x"),
	} {
		if got.Return == nil || got.Return.Kind != kind {
			t.Fatalf("%s: %+v", kind, got.Return)
		}
	}
	for _, kind := range []string{claims.ReturnWaits, claims.ReturnStopped, claims.ReturnConflict, claims.ReturnMoved, claims.ReturnAgain} {
		svc, in, item := owned(t, [2]string{"merge --no-edit", "!conflict"})
		item.Wait = retry.WaitLanding
		change(in, func(claim *claims.Claim) { claim.Return = &claims.Return{Kind: kind, Detail: "d"} })
		svc.takeReturn(bg, in, item)
		if in.view.Claims[12].Return != nil {
			t.Fatal(kind)
		}
	}
}

func TestForeignTaskIsCheckedByItsOwner(t *testing.T) {
	t.Parallel()
	pull := [2]string{"pr view", `{"state":"OPEN","headRefOid":"head","baseRefName":"main","mergeStateStatus":"CLEAN"}`}
	svc, in, item := owned(t, pull)
	item.Holder = "other"
	in.layers.Process.Review.Enabled = true
	if after, ok := svc.admit(bg, in, item); ok || after.Return == nil {
		t.Fatalf("the review is missing: %+v", after)
	}
	in.layers.Process.Review.Enabled = false
	svc, in, item = owned(t, [2]string{"run list", "[]"})
	item.Holder, item.CISince = "other", svc.now()
	if after, ok := svc.admitChecked(bg, in, item, github.PullState{Head: "head"}); ok || after.Return == nil {
		t.Fatalf("the checks still run: %+v", after)
	}
}

func TestLaneProblems(t *testing.T) {
	t.Parallel()
	svc, in, _ := owned(t)
	change(in, func(claim *claims.Claim) {
		claim.Owner, claim.Ready = "other", "head"
		claim.Begin(claims.Op{By: svc.me(), Kind: claims.OpLand, ID: "c"})
	})
	// The process that sent the merge ended before the answer. The commit is
	// in the base branch, so the task is not taken again.
	slots := registry.File{Slots: map[string]registry.Slot{}}
	svc.openLane(bg, in, &landing.Queue{}, &slots)
	if op, _ := landOp(in.view.Claims[12], svc.me()); !op.Unknown || len(slots.Slots) != 0 {
		t.Fatalf("%+v %+v", op, slots.Slots)
	}

	in.view.Roles[claims.RoleLanding] = ""
	if text := svc.landerGone(in); !strings.Contains(text, "No instance has the role") {
		t.Fatal(text)
	}
	noError(t, landing.Save(svc.Dir.Queue(), landing.Queue{Batch: &landing.Batch{State: landing.Testing}}))
	_, err := svc.stepLanding(bg, in, &slots)
	noError(t, err)
	saved, _, err := landing.Load(svc.Dir.Queue())
	if err != nil || saved.Batch != nil {
		t.Fatalf("%+v %v", saved.Batch, err)
	}
}

func TestSessionThatDoesNotStop(t *testing.T) {
	old := stopSession
	t.Cleanup(func() { stopSession = old })
	stopSession = func(*harness.Session) error { return ferr.New(ferr.KindProcess, "still runs") }
	svc, in, item := owned(t, issue12)
	svc.Sessions[12] = harness.Attach(os.Getpid(), time.Time{}, item.Worktree)
	change(in, handover("other"))
	svc.stepOwned(bg, in, item)
	if in.view.Claims[12].Owner != svc.me() {
		t.Fatal("two agents work on the task")
	}
	if _, left := svc.leave(bg, in, item); left {
		t.Fatal("the session still runs")
	}
}

func TestUnsentWorkIsSavedLaterWhenItCannotBeSent(t *testing.T) {
	t.Parallel()
	svc, in, item := owned(t, [2]string{"git status", " M work.txt"}, [2]string{"git add", "!disk full"})
	item.Worktree = t.TempDir()
	if saved := svc.saveUnsent(bg, in, item); saved != "" || !strings.Contains(read(svc.Dir.Logs()+"/dispatcher.log"), "the unsent work was not sent yet") {
		t.Fatal(saved)
	}
	item.Worktree = t.TempDir() + "/gone"
	if saved := svc.saveUnsent(bg, in, item); saved != "" {
		t.Fatal(saved)
	}
}
