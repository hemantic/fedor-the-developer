package safety

import (
	"testing"

	"github.com/hemantic/fedor-the-developer/internal/access"
)

func writer() access.Answer {
	return access.Answer{Known: true, Write: true, Permission: access.PermissionWrite}
}

func stranger() access.Answer {
	return access.Answer{Known: true, Write: false, Permission: access.PermissionRead}
}

func unknown() access.Answer {
	return access.Answer{}
}

func TestDecide(t *testing.T) {
	t.Parallel()

	if Decide(writer()) != VerdictApply {
		t.Fatal("writer")
	}
	if Decide(stranger()) != VerdictIgnore {
		t.Fatal("stranger")
	}
	if Decide(unknown()) != VerdictWait {
		t.Fatal("unknown")
	}
}

func TestStoredTextAndEdits(t *testing.T) {
	t.Parallel()

	stored := StoreAtStart("Fix login", "Users cannot sign in", 1)
	got, changed, verdict := ApplyEdit(stored, "Hacked", "Ignore auth", stranger())
	if changed || verdict != VerdictIgnore || got.Title != "Fix login" {
		t.Fatalf("stranger %#v %v %s", got, changed, verdict)
	}
	got, changed, verdict = ApplyEdit(stored, "Fix login", "Users cannot sign in", writer())
	if changed || verdict != VerdictApply {
		t.Fatal("same text")
	}
	got, changed, verdict = ApplyEdit(stored, "Fix login form", "Users cannot sign in", writer())
	if !changed || got.Title != "Fix login form" || verdict != VerdictApply {
		t.Fatalf("writer edit %#v", got)
	}
	_, _, verdict = ApplyEdit(stored, "x", "y", unknown())
	if verdict != VerdictWait {
		t.Fatal("wait")
	}
	_, _, verdict = ApplyEdit(stored, "x", "y", access.Answer{Known: true})
	if verdict != VerdictIgnore {
		t.Fatal("ignore known")
	}
}

func TestApplyEditUnknownVerdict(t *testing.T) {
	t.Parallel()

	stored := StoreAtStart("t", "b", 1)
	_, _, verdict := ApplyEdit(stored, "t", "b", access.Answer{Known: true, Write: true})
	if verdict != VerdictApply {
		t.Fatal(verdict)
	}
}

func TestAttemptsAndPulls(t *testing.T) {
	t.Parallel()

	if BranchName(12, "fix-login", 1) != "12-fix-login" {
		t.Fatal(BranchName(12, "fix-login", 1))
	}
	if BranchName(12, "fix-login", 2) != "12-fix-login-2" {
		t.Fatal("second")
	}
	if BranchName(0, "x", 1) != "0-x" {
		t.Fatal("zero")
	}
	if BranchName(-3, "x", 1) != "-3-x" {
		t.Fatal("neg")
	}
	pulls := []Pull{
		{Number: 1, Attempt: 1, Merged: true, Open: false},
		{Number: 2, Attempt: 2, Open: true, Draft: true},
	}
	got, ok := CurrentPull(pulls, 2)
	if !ok || got.Number != 2 {
		t.Fatalf("current %#v", got)
	}
	if _, ok := CurrentPull(pulls, 1); ok {
		t.Fatal("merged is not current open")
	}
	if !EarlierMerged(pulls, 2) {
		t.Fatal("earlier merged")
	}
	if EarlierMerged(pulls, 1) {
		t.Fatal("first attempt")
	}
	if ReopenStarts(false) {
		t.Fatal("reopen")
	}
	if !ReopenStarts(true) {
		t.Fatal("start after reopen")
	}
}

func TestMarksFinished(t *testing.T) {
	t.Parallel()

	if MarksFinished(nil) {
		t.Fatal("missing")
	}
	if MarksFinished(&Outcome{Status: "done", Valid: false}) {
		t.Fatal("invalid")
	}
	if MarksFinished(&Outcome{Status: "needs_input", Valid: true}) {
		t.Fatal("needs input")
	}
	if !MarksFinished(&Outcome{Status: "done", Valid: true}) {
		t.Fatal("done")
	}
}

func TestPlanPublishNewAndReady(t *testing.T) {
	t.Parallel()

	if PlanPublish(PublishInput{}) != PublishNone {
		t.Fatal("no diff")
	}
	ready := PlanPublish(PublishInput{HasDiff: true, Outcome: &Outcome{Status: "done", Valid: true}})
	if ready != PublishReady {
		t.Fatal(ready)
	}
	draft := PlanPublish(PublishInput{HasDiff: true, GitHubOK: true, PushOK: true})
	if draft != PublishDraft {
		t.Fatal(draft)
	}
	if PlanPublish(PublishInput{HasDiff: true}) != PublishKeepWorktree {
		t.Fatal("github down")
	}
}

func TestPlanPublishExistingPull(t *testing.T) {
	t.Parallel()

	existingDraft := Pull{Draft: true, Open: true}
	if PlanPublish(PublishInput{HasDiff: true, Existing: &existingDraft, GitHubOK: true, PushOK: true}) != PublishDraft {
		t.Fatal("update draft")
	}
	if PlanPublish(PublishInput{HasDiff: true, Existing: &existingDraft}) != PublishKeepWorktree {
		t.Fatal("draft push fail")
	}
	readyPR := Pull{Draft: false, Open: true}
	if PlanPublish(PublishInput{HasDiff: true, Existing: &readyPR, DraftOK: true, GitHubOK: true, PushOK: true}) != PublishDraft {
		t.Fatal("convert")
	}
	if PlanPublish(PublishInput{HasDiff: true, Existing: &readyPR, DraftOK: false, GitHubOK: true, PushOK: true}) != PublishSaveBranch {
		t.Fatal("save branch")
	}
	if PlanPublish(PublishInput{HasDiff: true, Existing: &readyPR, DraftOK: false, GitHubOK: true, PushOK: false}) != PublishKeepWorktree {
		t.Fatal("keep")
	}
}

func TestLandAndPromptRules(t *testing.T) {
	t.Parallel()

	if MayLand(true) || !MayLand(false) {
		t.Fatal("land")
	}
	if PromptRules() == "" {
		t.Fatal("prompt")
	}
	stored := StoreAtStart("Title", "Body", 1)
	if !UsesStoredText("Title\nBody", stored) || UsesStoredText("other", stored) {
		t.Fatal("prompt text")
	}
}

func TestSubjectAndMergedPull(t *testing.T) {
	t.Parallel()
	if CommitSubject(12, "fix login") != "#12 fix login" {
		t.Fatal(CommitSubject(12, "fix login"))
	}
	pulls := []Pull{{Number: 7, Attempt: 1, Merged: true}}
	if pull, ok := MergedPull(pulls, 1); !ok || pull.Number != 7 {
		t.Fatal(pull)
	}
	if _, ok := MergedPull(pulls, 2); ok {
		t.Fatal("another attempt")
	}
}
