package loop

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/claims"
	"github.com/hemantic/fedor-the-developer/internal/github"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/sdlc"
)

func (r *rig) skips() string {
	skipped, err := registry.LoadSkipped(r.svc.Dir.Skipped())
	noError(r.t, err)
	var out []string
	for _, skip := range skipped.Tickets {
		out = append(out, fmt.Sprintf("%d %s %v", skip.Issue, skip.Reason, skip.Held))
	}
	return strings.Join(out, "\n")
}

// setAt changes the issue with this number and shows it as updated.
func (r *rig) setAt(number int, field string, value any) {
	r.editGH(func(st ghState) {
		for _, item := range st.list("issues") {
			if item["number"] == float64(number) {
				item[field], item["updated"] = value, time.Now()
			}
		}
	})
}

func (r *rig) tasked(number int) func() bool {
	return func() bool { _, ok := r.slots()[registry.Key(number)]; return ok }
}

func TestTicketsOfOtherPeopleAreLeft(t *testing.T) {
	t.Parallel()
	r := newRig(t, waitingWork)
	r.issue("go")
	r.setIssue("assignees", []string{"stranger", "writer"})
	r.other(13)
	r.setAt(13, "assignees", []string{"writer", "operator"})
	r.until("the ticket of this account", r.tasked(13))
	r.settle0()
	r.contains(r.skips(), "12 assigned to @stranger, @writer true")
	if r.tasked(12)() || strings.Contains(r.said(), "assigned") || !strings.Contains(r.labels(), "go") {
		t.Fatal("a skipped ticket was touched")
	}
	r.setIssue("assignees", []string{})
	r.until("nobody has it now", r.tasked(12))
	r.setAt(12, "assignees", []string{"stranger"})
	r.tick()
	if !r.tasked(12)() {
		t.Fatal("a later assignment stopped the task")
	}
	r.finish()
}

func TestBlockedTicketsWait(t *testing.T) {
	t.Parallel()
	r := newRig(t, waitingWork)
	r.issue()
	r.comment(12, "writer", "/go")
	r.other(40)
	r.setAt(40, "labels", []string{})
	r.setIssue("blockedBy", []int{40, 99})
	r.until("it is seen", func() bool { return r.skips() != "" })
	r.contains(r.skips(), "12 blocked by #40, an issue that this account cannot read true")
	r.setIssue("blockedBy", []int{40})
	r.until("one is left", func() bool { return r.skips() == "12 blocked by #40 true" })
	r.runner.fail["dependencies/blocked_by"] = true
	r.tick()
	r.contains(r.skips(), "cannot read")
	r.setAt(40, "state", "CLOSED")
	r.until("nothing blocks it", r.tasked(12))
	r.finish()
}

func TestSkippedTicketsDoNotHideOthers(t *testing.T) {
	t.Parallel()
	r := newRig(t, waitingWork)
	r.editGH(func(st ghState) {
		for n := 100; n < 160; n++ {
			st.add("issues", map[string]any{"number": n, "title": "x", "state": "OPEN", "labels": []string{"go"}, "assignees": []string{"writer"}})
		}
	})
	r.other(200)
	r.until("the 61st", r.tasked(200))
	if n := len(strings.Split(r.skips(), "\n")); n != 60 {
		t.Fatal(n)
	}
	r.finish()
}

// backlog is a repository with a recorded minimal setup and open issues.
func backlog(t *testing.T, choice string) *rig {
	r := newRig(t, doneWork)
	put(t, filepath.Join(r.svc.Home.Machine(), registry.FirstRunFile), `{"4242":"`+choice+`"}`)
	r.issue()
	for n := 13; n < 17; n++ {
		r.other(n)
		r.setAt(n, "labels", []string{})
	}
	r.setAt(13, "linked", 1)
	r.setAt(14, "assignees", []string{"writer"})
	r.setAt(15, "state", "CLOSED")
	r.setAt(16, "created", r.clock.Add(time.Hour))
	return r
}

func (r *rig) pass() registry.Inventory {
	pass, err := registry.LoadInventory(r.svc.Dir.Inventory())
	noError(r.t, err)
	return pass
}

func TestFirstPass(t *testing.T) {
	t.Parallel()
	r := backlog(t, "recorded")
	r.runner.fail["linkedBranches"] = true
	r.settle0()
	if got := r.pass().Issues["12"].Status; got != registry.PassUnchecked || len(r.slots()) != 0 {
		t.Fatalf("%s %v", got, r.slots())
	}
	r.runner.fail["linkedBranches"] = false
	r.until("the task", r.inReview)
	pass := r.pass()
	if len(pass.Issues) != 3 || pass.Issues["12"].Status != registry.PassAdmitted || pass.Issues["13"].Status != registry.PassSkipped ||
		!strings.Contains(pass.Issues["14"].Reason, "@writer") || registry.LoadFirstRuns(r.svc.Home)["4242"] != sdlc.AuthConsumed {
		t.Fatalf("%+v", pass)
	}
	// A crash between the claim and the record finds the same attempt.
	pass.Set("12", registry.PassPending, "")
	noError(t, registry.SaveInventory(r.svc.Dir.Inventory(), pass))
	r.open()
	r.settle()
	if r.pass().Issues["12"].Status != registry.PassAdmitted || r.slot().Attempt != 1 || r.tasks() != 1 || len(r.slots()) != 1 {
		t.Fatalf("%+v", r.pass())
	}
	r.comment(16, "writer", "/go")
	r.until("a later issue needs the command", r.tasked(16))
}

func TestNoFirstPassWithoutAChoice(t *testing.T) {
	t.Parallel()
	for _, choice := range []string{"absent", "consumed"} {
		r := backlog(t, choice)
		r.settle0()
		if len(r.slots()) != 0 || r.pass().Repository != "" {
			t.Fatal(choice)
		}
	}
	// Another repository of this machine chose it, or GitHub does not say.
	r := backlog(t, "recorded")
	put(t, filepath.Join(r.svc.Home.Machine(), registry.FirstRunFile), `{"1":"recorded"}`)
	r.settle0()
	if len(r.slots()) != 0 {
		t.Fatal("the choice of another repository counts here")
	}
}

func TestFirstPassStops(t *testing.T) {
	t.Parallel()
	svc, in, _ := bare(t)
	pass := registry.Inventory{Issues: map[string]registry.Disposition{}}
	for _, key := range []string{"12", "13", "14"} {
		pass.Set(key, registry.PassPending, "")
	}
	in.view = &claims.View{Claims: map[int]claims.Claim{12: {}, 13: {Ended: true}}}
	svc.settlePass(in, &pass, nil, registry.File{})
	if pass.Issues["12"].Reason != "claimed" || pass.Issues["13"].Reason != "the process changed" {
		t.Fatalf("%+v", pass)
	}

	r := backlog(t, "recorded")
	inTheWay(t, r.svc.Dir.Inventory())
	r.settle0()
	r.contains(r.log(), "the first pass stands still")
	r = backlog(t, "recorded")
	inTheWay(t, filepath.Join(r.svc.Home.Machine(), registry.FirstRunFile+".tmp"))
	r.settle0()
	r = backlog(t, "recorded")
	r.runner.fail["linkedBranches"] = true
	r.tick()
	r.setIssue("state", "CLOSED")
	r.tick()
	if r.pass().Issues["12"].Reason != "closed" {
		t.Fatalf("%+v", r.pass())
	}
}

func TestCommandWithoutAnAnswerIsReadAgain(t *testing.T) {
	t.Parallel()
	comment := [2]string{"comments", `[{"id":7,"body":"/go","user":{"login":"writer"}}]`}
	for _, answers := range []script{{{"permission", "!down"}, comment}, {{"permission", `{"permission":"write"}`}, comment, {"events", "!down"}}} {
		svc, in, _ := bare(t, answers...)
		if found := svc.asked(bg, in, github.Issue{Number: 12}, 0, "/go"); found.command != "" || len(svc.scanned) != 0 {
			t.Fatalf("%+v", found)
		}
	}
}

func TestInventoryThatCannotBeSaved(t *testing.T) {
	t.Parallel()
	svc, in, _ := bare(t)
	put(t, filepath.Join(svc.Home.Machine(), registry.FirstRunFile), `{"1":"recorded"}`)
	svc.Runner = blocker{script{{"gh api", `{"id":1}`}}, func(string) { inTheWay(t, svc.Dir.Inventory()) }}
	in.client = svc.gh(in.layers)
	if pass := svc.firstPass(bg, in, nil, registry.File{}); pass != nil {
		t.Fatal("a pass that is not recorded began")
	}
}

func TestATaskOfAnotherInstanceDoesNotBegin(t *testing.T) {
	t.Parallel()
	svc, in, item := bare(t, [2]string{"comments", "[]"})
	slots := &registry.File{Slots: map[string]registry.Slot{}, Attempts: map[string]int{}, StartSeen: map[string]int{}}
	svc.considerPull(bg, in, github.Issue{Number: 30, Pull: true}, slots, &registry.Skipped{}, false)
	in.view = &claims.View{Claims: map[int]claims.Claim{12: {Owner: "other", Attempt: 1}}}
	if err := svc.begins(bg, in, item, slots); err == nil || len(slots.Slots) != 0 {
		t.Fatal(err)
	}
}
