package loop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/harness"
	"github.com/hemantic/fedor-the-developer/internal/heal"
	"github.com/hemantic/fedor-the-developer/internal/landing"
	"github.com/hemantic/fedor-the-developer/internal/machine"
	"github.com/hemantic/fedor-the-developer/internal/metrics"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/internal/sdlc"
	"github.com/hemantic/fedor-the-developer/internal/slot"
)

// tickets adds ready issues with one more label.
func (r *rig) tickets(from, count int, label string) {
	r.editGH(func(st ghState) {
		for i := range count {
			st.add("issues", map[string]any{"number": from + i, "title": "Task", "body": "Text", "state": "OPEN", "labels": []string{"go", label}, "updated": time.Now()})
			st.add("events", map[string]any{"issue": from + i, "event": "labeled", "actor": "writer", "label": "go", "at": time.Now()})
		}
	})
}

func (r *rig) places() []machine.Place {
	r.t.Helper()
	agents, err := machine.Read(r.svc.Home)
	noError(r.t, err)
	return agents.Places
}

func (r *rig) finish() { put(r.t, filepath.Join(r.tools, "finish"), "") }

func TestThreeInstancesShareTheMachine(t *testing.T) {
	t.Parallel()
	a := newRig(t, waitingWork)
	a.settings(`{"takeLabels": ["one"]}`)
	rigs := []*rig{a, a.beside("second", `{"takeLabels": ["two"]}`), a.beside("third", `{"takeLabels": ["three"]}`)}
	for i, label := range []string{"one", "two", "three"} {
		a.tickets(100*(i+1), 10, label)
	}
	served := map[string]bool{}
	check := func() {
		t.Helper()
		if places := a.places(); len(places) > 5 {
			t.Fatalf("%d sessions: %+v", len(places), places)
		}
		for _, r := range rigs {
			for _, item := range r.slots() {
				served[r.name] = served[r.name] || len(item.Sessions) > 0
			}
		}
	}
	together("the machine is full", func() bool { check(); return len(a.places()) == 5 }, rigs...)
	a.finish()
	together("every instance gets places", func() bool { check(); return served[first] && served["second"] && served["third"] }, rigs...)
}

func TestSessionOutlivesTheService(t *testing.T) {
	t.Parallel()
	outlives(t, false)
}

func TestSessionThatNobodyRecorded(t *testing.T) {
	t.Parallel()
	outlives(t, true)
}

func outlives(t *testing.T, forgetPlace bool) {
	t.Helper()
	r := newRig(t, waitingWork)
	r.issue("go")
	r.until("the session runs", r.works)
	// The service was killed before it saved the task.
	slots, err := registry.LoadSlots(r.svc.Dir.Slots())
	noError(t, err)
	item := slots.Slots["12"]
	pid := item.SessionPID
	started := item.Sessions
	item.SessionPID, item.Sessions = 0, nil
	slots.Slots["12"] = item
	noError(t, registry.SaveSlots(r.svc.Dir.Slots(), slots))
	if forgetPlace {
		// It was killed before it wrote down the process as well.
		agents, err := machine.Read(r.svc.Home)
		noError(t, err)
		agents.Places[0].PID, agents.Places[0].Start = 0, time.Time{}
		noError(t, durable.WriteJSON(filepath.Join(r.svc.Home.Machine(), "agents.json"), agents))
	}
	r.open()
	if len(r.places()) != 1 {
		t.Fatal("the live session keeps its place")
	}
	r.tick()
	if r.slot().SessionPID != pid || r.tasks() != 1 {
		t.Fatalf("a second session: %+v", r.slot())
	}
	if found := r.slot().Sessions; len(found) != 1 || found[0].Log != started[0].Log || found[0].Role != registry.RolePrimary {
		t.Fatalf("the task does not know its session: %+v", found)
	}
	r.finish()
	r.until("the work is published", r.inReview)
	if len(r.places()) != 0 {
		t.Fatalf("%+v", r.places())
	}
}

func TestNoPlaceForTheTask(t *testing.T) {
	t.Parallel()
	r := newRig(t, doneWork)
	noError(t, machine.SaveSettings(r.svc.Home, machine.Settings{MaxSessions: 1, GitHubReserve: 20}))
	other := machine.Pool{Home: r.svc.Home, Instance: "other", Own: 5, Now: r.svc.now, Patience: time.Hour}
	r.issue("go")
	r.until("the ticket is claimed", func() bool { return r.slot().Issue == 12 })
	r.until("the work is published", r.inReview)
	if got, err := other.Take("1", machine.KindWork); err != nil || !got {
		t.Fatal(got, err)
	}
	r.tickets(50, 1, "other")
	r.tick()
	skipped, err := registry.LoadSkipped(r.svc.Dir.Skipped())
	noError(t, err)
	if !strings.Contains(skipped.Reason, "of this machine") || len(skipped.Tickets) != 1 || skipped.Tickets[0].Issue != 50 {
		t.Fatalf("%+v", skipped)
	}
	r.editGH(func(st ghState) { st["issues"] = st["issues"].([]any)[:1] })
	r.comment(12, "writer", "Please also fix the logout")
	r.until("the task waits for a place", func() bool { return r.slot().Reason == noPlace })
	// The settings cannot be read, so nothing starts and the status says why.
	put(t, filepath.Join(r.svc.Home.Machine(), "settings.json"), "{")
	r.tick()
	beat, err := registry.LoadHeartbeat(r.svc.Dir.Heartbeat())
	noError(t, err)
	if !strings.Contains(beat.Error, "settings.json") {
		t.Fatal(beat.Error)
	}
	noError(t, os.Remove(filepath.Join(r.svc.Home.Machine(), "settings.json")))
	noError(t, other.Settle(false))
	r.until("the task goes on", func() bool { return r.tasks() == 2 && r.inReview() })
}

func TestGitHubReserve(t *testing.T) {
	t.Parallel()
	r := newRig(t, waitingWork)
	r.issue("go")
	r.until("the session runs", r.works)
	r.tickets(50, 1, "other")
	r.set("remaining", map[string]int{"core": 4000, "graphql": 900})
	r.finish()
	r.until("the started task ends", r.inReview)
	if len(r.slots()) != 1 {
		t.Fatal("a new ticket below the reserve")
	}
	r.set("remaining", map[string]int{})
	r.until("the budget is back", func() bool { return len(r.slots()) == 2 })
}

func TestUsedUpBudgetStopsEveryInstance(t *testing.T) {
	t.Parallel()
	a := newRig(t, doneWork)
	b := a.beside("second", `{"takeLabels": ["two"]}`)
	together("both know the account", func() bool { return a.svc.github.Account().Name != "" }, a, b)
	a.set("remaining", map[string]int{"core": 0, "graphql": 0})
	a.issue("go")
	a.tick()
	sent := 0
	b.runner.before = func(call string) {
		if strings.HasPrefix(call, "gh ") {
			sent++
		}
	}
	b.tick()
	beat, err := registry.LoadHeartbeat(b.svc.Dir.Heartbeat())
	noError(t, err)
	if sent != 0 || !strings.Contains(beat.Error, "requests is used up until") {
		t.Fatal(sent, beat.Error)
	}
	if text := read(b.svc.Dir.Metrics()); !strings.Contains(text, `dispatch_rate_limited{instance="second"} 1`) || !strings.Contains(text, `result="rate_limited"`) {
		t.Fatal(text)
	}
	if len(a.svc.counters["dispatch_ticks_total"]) == 0 || taskCounts(a)[retry.KindAgentRun] != 0 {
		t.Fatal("no retries are spent")
	}
	a.set("remaining", map[string]int{})
	later(2*time.Hour, a, b)
	together("the work goes on", a.inReview, a, b)
}

func TestMetricsOfTwoInstances(t *testing.T) {
	t.Parallel()
	a := newRig(t, doneWork)
	b := a.beside("second", `{"takeLabels": ["two"]}`)
	a.issue("go")
	together("the work is published", a.inReview, a, b)
	for _, r := range []*rig{a, b} {
		text := read(r.svc.Dir.Metrics())
		if text == "" || text != read(filepath.Join(r.svc.Home.MachineMetrics(), r.name+".prom")) {
			t.Fatal("two equal files")
		}
		for line := range strings.Lines(text) {
			if !strings.HasPrefix(line, "#") && !strings.Contains(line, `{instance="`+r.name+`"`) {
				t.Fatal(line)
			}
		}
		for _, metric := range metrics.Catalog {
			if !strings.Contains(text, "# TYPE "+metric.Name+" "+metric.Type+"\n") {
				t.Fatal(metric.Name)
			}
		}
		if strings.Contains(text, "login") {
			t.Fatal("ticket text")
		}
	}
	r := a
	text := read(r.svc.Dir.Metrics())
	r.contains(text, `dispatch_up{instance="example-app-abc123"} 1`, `phase="review",owner="sdk"} 1`, `status="needs_operator"} 1`, `dispatch_launches_total{instance="example-app-abc123",prompt="implement"} 1`, `result="ok"}`)
	// Counters go on after a restart, and a failed write fails no tick.
	r.open()
	inTheWay(t, r.svc.Dir.Metrics())
	r.tick()
	if r.svc.counters["dispatch_launches_total"]["implement"] != 1 || !strings.Contains(r.log(), "the metrics were not written") {
		t.Fatal(r.svc.counters)
	}
}

func TestSlotInTheWordsOfTheCatalog(t *testing.T) {
	t.Parallel()
	ready := registry.Slot{Issue: 1, Phase: phaseImplement, Provisioned: true, Owner: slot.OwnerHarness, Wait: retry.WaitRunning, PR: 3}
	with := func(edit func(*registry.Slot)) registry.Slot { item := ready; edit(&item); return item }
	for _, item := range []struct {
		slot   registry.Slot
		phase  string
		gate   string
		bucket string
	}{
		{ready, "implement", unknown, "in_flight"},
		{with(func(s *registry.Slot) { s.Closed = true }), "cleanup", unknown, "in_flight"},
		{with(func(s *registry.Slot) { s.Job = registry.JobPublish; s.PR = 0 }), "publishing", "absent", "in_flight"},
		{with(func(s *registry.Slot) { s.Provisioned = false }), "provisioning", unknown, "in_flight"},
		{with(func(s *registry.Slot) { s.Wait = retry.WaitCI }), "awaiting_ci", "pending", "awaiting_ci"},
		{with(func(s *registry.Slot) { s.Wait = retry.WaitBaseBroken }), "awaiting_ci", "failed", "awaiting_ci"},
		{with(func(s *registry.Slot) { s.Wait, s.Phase = retry.WaitLanding, phaseLanding }), "landing", "green", "landing"},
		{with(func(s *registry.Slot) { s.Wait, s.Phase = retry.WaitPerson, phaseReview }), "review", "green", "needs_operator"},
		{with(func(s *registry.Slot) { s.Wait, s.Phase, s.Plan = retry.WaitPerson, phasePlan, "Plan" }), "awaiting_approve", unknown, "needs_operator"},
		{with(func(s *registry.Slot) { s.Wait, s.WantLabel = retry.WaitPerson, "blocked" }), "blocked", unknown, "needs_operator"},
		{with(func(s *registry.Slot) { s.Wait = retry.WaitPerson }), "needs_input", unknown, "needs_operator"},
		{with(func(s *registry.Slot) { s.Phase = phaseCheck }), "review", "green", "in_flight"},
		{with(func(s *registry.Slot) { s.Phase = "other"; s.Owner = slot.OwnerChat; s.Wait = retry.WaitChat }), unknown, unknown, ""},
	} {
		phase := phaseName(item.slot, "blocked")
		if gate, bucket := gateOf(item.slot), bucketOf(item.slot, phase); phase != item.phase || gate != item.gate || bucket != item.bucket {
			t.Errorf("%+v: %s %s %s", item, phase, gate, bucket)
		}
	}
	if classOf(ready) != "none" || classOf(with(func(s *registry.Slot) { s.Wait = retry.WaitBaseBroken })) != "inherited" {
		t.Error("class")
	}
}

func TestSessionKinds(t *testing.T) {
	t.Parallel()
	plan := registry.Slot{Phase: phasePlan}
	revised := registry.Slot{Phase: phasePlan, Plan: "Plan"}
	work := registry.Slot{Phase: phaseImplement}
	asked := registry.Slot{Phase: phaseImplement, Unread: []int{1}}
	for want, got := range map[string]string{
		"plan": promptOf(plan, registry.Session{}, false), "plan-revision": promptOf(revised, registry.Session{}, true),
		"fix-ci": promptOf(work, registry.Session{For: "ci"}, false), "follow-up": promptOf(asked, registry.Session{}, true),
		"resume": promptOf(work, registry.Session{}, true), "implement": promptOf(work, registry.Session{}, false),
	} {
		if got != want {
			t.Errorf("%s, not %s", got, want)
		}
	}
	svc, _, item := bare(t)
	svc.countLaunch(item, "fix-ci")
	svc.countRun(item, svc.now().Add(-time.Minute), registry.Session{For: "ci", Model: "m1"}, harness.Report{Input: 7, Output: 2})
	svc.countRun(item, time.Time{}, registry.Session{Role: registry.RoleReview}, harness.Report{Input: 1})
	text := metrics.Render("x", metrics.Values{}, svc.counters)
	for _, want := range []string{`rework_total{instance="x",issue="12",prompt="fix-ci"} 1`, `stage="fix-ci",model="m1",kind="input"} 7`, `stage="review",model="unknown",kind="input"} 1`, `run_active_seconds_total{instance="x",stage="fix-ci",model="m1"} 6`} {
		if !strings.Contains(text, want) {
			t.Errorf("no %s in\n%s", want, text)
		}
	}
}

func TestPublishResults(t *testing.T) {
	t.Parallel()
	layers := config.Layers{Project: config.Project{FormatCommand: "make fmt"}}
	failure := ferr.New(ferr.KindProcess, "down")
	for want, result := range map[string]jobResult{
		"ok": {}, "push-failed": {err: failure}, "pr-failed": {err: failure, head: "abc"}, "format-failed": {command: "make fmt"}, "prepush-failed": {command: "make test"},
	} {
		if got := publishResult(layers, result); got != want {
			t.Errorf("%s, not %s", got, want)
		}
	}
}

func TestSlotsWithoutASignOfLife(t *testing.T) {
	t.Parallel()
	svc, _, item := bare(t)
	svc.blocked = "blocked"
	item.SessionPID, item.SessionSince = 7, svc.now().Add(-time.Hour)
	item.Sessions = []registry.Session{{Log: "sessions/1.log"}}
	waiting := item
	waiting.Issue, waiting.SessionPID, waiting.Wait, waiting.CISince = 13, 0, retry.WaitCI, svc.now()
	chat := item
	chat.Issue, chat.Owner, chat.SessionPID, chat.Wait = 14, slot.OwnerChat, 0, retry.WaitChat
	put(t, filepath.Join(item.Worktree, ".dispatch", "outcome.json"), "{")
	green := item
	green.Issue, green.SessionPID, green.Phase, green.Wait, green.WantLabel, green.Problem = 15, 0, phaseLanding, retry.WaitPerson, "blocked", retry.KindCIMissing
	queued := registry.Slot{Issue: 16, Phase: phaseLanding, Provisioned: true, Wait: retry.WaitLanding, PR: 5, LandSince: svc.now().Add(-time.Minute)}
	merging := queued
	merging.Issue = 17
	noError(t, registry.SaveSlots(svc.Dir.Slots(), registry.File{Slots: map[string]registry.Slot{"12": item, "13": waiting, "14": chat, "15": green, "16": queued, "17": merging}}))
	noError(t, landing.Save(svc.Dir.Queue(), landing.Queue{Broken: 1, Batch: &landing.Batch{State: landing.Pushing, Members: []landing.Member{{Issue: 17}}}}))
	noError(t, os.MkdirAll(filepath.Join(svc.Dir.Worktrees(), landing.Branch), 0o755))
	svc.Runner = script{{"is-bare-repository", "true"}}
	text := metrics.Render("x", svc.measure(bg), svc.counters)
	for _, want := range []string{
		"run_stale{instance=\"x\"} 1", `owner="chat"} 1`, "dispatch_outcome_invalid{instance=\"x\"} 3", "false_needs_input{instance=\"x\"} 1",
		`issue="13",gate="pending",class="none"} 0`, `mq_items{instance="x",status="testing"} 1`, `mq_items{instance="x",status="queued"} 1`,
		"main_guard{instance=\"x\"} 1", "git_bare{instance=\"x\"} 1", "mq_depth{instance=\"x\"} 1",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("no %s in\n%s", want, text)
		}
	}
	put(t, filepath.Join(item.Worktree, ".dispatch", "sessions", "1.log"), "new")
	if svc.now().Sub(svc.lastSign(item)) > time.Minute {
		t.Error("the log is a sign of life")
	}
	svc.gauges = nil
	svc.writeMetrics(false)
	if _, err := os.Stat(svc.Dir.Metrics()); err == nil {
		t.Error("nothing was measured yet")
	}
}

func TestFailedTicksAreCounted(t *testing.T) {
	t.Parallel()
	svc, _, _ := bare(t)
	put(t, svc.Dir.Slots(), "{")
	if svc.Tick(bg) == nil {
		t.Fatal("unreadable slots")
	}
	svc.step = "tick"
	svc.record(bg, svc.now(), ferr.New(ferr.KindConflict, "the dispatcher is busy"))
	text := read(svc.Dir.Metrics())
	for _, want := range []string{`step="reconcile"} 1`, `result="error"} 1`, `result="lock_skip"} 1`, "dispatch_healthy{instance=\"example-app-abc123\"} 0", "dispatch_last_tick_unixtime{instance=\"example-app-abc123\"} 0\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %s in\n%s", want, text)
		}
	}
	noError(t, os.Remove(svc.Dir.Slots()))
	noError(t, registry.SaveHeartbeat(svc.Dir.Heartbeat(), registry.Heartbeat{}))
	if Verdict(svc.Dir, nil) != "idle_done" {
		t.Error("nothing to do")
	}
	noError(t, registry.SaveClaiming(svc.Dir.Claiming(), registry.Claiming{Paused: true}))
	if Verdict(svc.Dir, nil) != "paused" {
		t.Error("paused")
	}
}

func TestNoPlaceForOtherSessions(t *testing.T) {
	t.Parallel()
	svc, in, item := bare(t)
	noError(t, machine.SaveSettings(svc.Home, machine.Settings{MaxSessions: 1}))
	other := machine.Pool{Home: svc.Home, Instance: "other", Own: 5, Now: svc.now, Patience: time.Hour}
	if got, err := other.Take("1", machine.KindWork); err != nil || !got {
		t.Fatal(got, err)
	}
	svc.Runner = script{{"show", "text"}}
	svc.saveCheck(sdlc.Check{Digest: "digest"})
	svc.offerRepair(bg, in, registry.PolicyFile{})
	svc.startCompare(in.layers, "digest", "", "")
	svc.startHeal(in, registry.HealFile{}, heal.Finding{Issue: 12})
	item.Phase = phaseCheck
	if item = svc.launchReview(bg, in, item); item.Reason != noPlace || kindOf(item) != machine.KindReview || kindOf(registry.Slot{Phase: phasePlan}) != machine.KindPlan {
		t.Fatalf("%+v", item)
	}
	if len(svc.Sessions) != 0 || svc.compare.PID != 0 || svc.healing != nil || svc.repair != nil {
		t.Fatal("a session above the limit")
	}
	// A place that cannot be written down is reported.
	noError(t, other.Settle(false))
	if !svc.place(in, "12", machine.KindWork) {
		t.Fatal("a free place")
	}
	inTheWay(t, filepath.Join(svc.Home.Machine(), "agents.lock"))
	if text := svc.noRoom(in, registry.Claiming{}, registry.File{}); !strings.Contains(text, "agents.lock") && !strings.Contains(text, "lock") {
		t.Fatal(text)
	}
	put(t, filepath.Join(svc.Home.Machine(), "settings.json"), "{")
	if text := svc.noRoom(in, registry.Claiming{}, registry.File{}); !strings.Contains(text, "settings.json") {
		t.Fatal(text)
	}
}

func TestPlaceThatIsNotWrittenDown(t *testing.T) {
	t.Parallel()
	r := newRig(t, waitingWork)
	in, err := r.svc.observe(bg)
	noError(t, err)
	inTheWay(t, filepath.Join(r.svc.Home.Machine(), "agents.lock"))
	session, err := r.svc.startSession(in, "12", harness.Request{Worktree: r.checkout, Prompt: "x"})
	noError(t, err)
	defer func() { _ = session.Stop(bg) }()
	if r.svc.placeErr == "" {
		t.Fatal("nobody hears of it")
	}
}
