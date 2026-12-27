package retry

import (
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
)

func intPtr(n int) *int { return &n }

func defaultSettings() config.Retries {
	return config.Retries{
		Default:   config.RetryOverride{Count: intPtr(10), FirstPauseMin: intPtr(5), MaxPauseMin: intPtr(1440)},
		CIMissing: config.RetryOverride{Count: intPtr(5)},
	}
}

func TestPolicyForAndPause(t *testing.T) {
	t.Parallel()

	settings := defaultSettings()
	missing := PolicyFor(settings, KindCIMissing)
	if missing.Count != 5 || missing.FirstPauseMin != 5 {
		t.Fatalf("missing %#v", missing)
	}
	agent := PolicyFor(settings, KindAgentRun)
	if agent.Count != 10 {
		t.Fatalf("agent %#v", agent)
	}
	unknown := PolicyFor(settings, Kind("other"))
	if unknown.Count != 10 {
		t.Fatalf("unknown %#v", unknown)
	}
	if Pause(agent, 1) != 5*time.Minute {
		t.Fatal(Pause(agent, 1))
	}
	if Pause(agent, 2) != 10*time.Minute {
		t.Fatal(Pause(agent, 2))
	}
	if Pause(agent, 0) != 5*time.Minute {
		t.Fatal("count 0")
	}
	capped := Policy{Count: 10, FirstPauseMin: 5, MaxPauseMin: 8}
	if Pause(capped, 3) != 8*time.Minute {
		t.Fatal(Pause(capped, 3))
	}
	if Pause(Policy{FirstPauseMin: 2000, MaxPauseMin: 1440}, 1) != 1440*time.Minute {
		t.Fatal("first longer than max")
	}
}

func TestFailLimitAndKindsIndependent(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	policy := Policy{Count: 2, FirstPauseMin: 5, MaxPauseMin: 1440}
	task := Fail(NewTask(), KindAgentRun, "timeout", now, policy)
	if task.Counts[KindAgentRun] != 1 || task.Wait != WaitRetry {
		t.Fatalf("first %#v", task)
	}
	if task.Counts[KindPlanning] != 0 {
		t.Fatal("other kind")
	}
	task = Fail(task, KindAgentRun, "timeout", now, policy)
	if task.Wait != WaitPerson || task.Counts[KindAgentRun] != 2 {
		t.Fatalf("limit %#v", task)
	}
}

func TestNewProblemRetryDueAndResets(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	policy := Policy{Count: 10, FirstPauseMin: 5, MaxPauseMin: 1440}
	task := NewProblem(NewTask(), KindCheckFailed, "lint", now, policy)
	if task.Wait != WaitRunning || task.Counts[KindCheckFailed] != 1 {
		t.Fatalf("new problem %#v", task)
	}
	task = Fail(NewTask(), KindAgentRun, "timeout", now, policy)
	if RetryDue(task, KindAgentRun, now) {
		t.Fatal("not due yet")
	}
	if !RetryDue(task, KindAgentRun, now.Add(5*time.Minute)) {
		t.Fatal("due")
	}
	task = BecomeRunning(task, KindAgentRun, now.Add(5*time.Minute))
	if task.Wait != WaitRunning {
		t.Fatal("running")
	}
	task = BecomeRunning(task, KindPlanning, now)
	if task.Wait != WaitRunning {
		t.Fatal("not due stays")
	}

	task = Fail(NewTask(), KindAgentRun, "timeout", now, policy)
	task = Fail(task, KindPlanning, "plan", now, policy)
	reset := PersonRetry(task)
	if reset.Counts[KindAgentRun] != 0 || reset.Wait != WaitRunning {
		t.Fatalf("person %#v", reset)
	}

	task = Fail(NewTask(), KindAgentRun, "timeout", now, policy)
	task = AgentRetry(task)
	if task.Saved[KindAgentRun] != 1 || task.Counts[KindAgentRun] != 0 {
		t.Fatalf("agent reset %#v", task)
	}
	task = Fail(task, KindAgentRun, "timeout", now, policy)
	if task.Counts[KindAgentRun] != 2 {
		t.Fatalf("same failure %#v", task)
	}

	task = Fail(NewTask(), KindAgentRun, "timeout", now, policy)
	task = Fail(task, KindPlanning, "plan", now, policy)
	task = Fail(task, KindProvision, "setup", now, policy)
	task = ChecksGreen(task)
	if task.Counts[KindAgentRun] != 0 || task.Counts[KindPlanning] != 1 || task.Counts[KindProvision] != 1 {
		t.Fatalf("green %#v", task)
	}
}

func TestCapacityHarnessAndKinds(t *testing.T) {
	t.Parallel()

	if !OccupiesCapacity(WaitRunning) {
		t.Fatal("running")
	}
	for _, wait := range []Wait{WaitRetry, WaitPerson, WaitBaseBroken, WaitLanding, WaitChat, WaitCI, Wait("other")} {
		if OccupiesCapacity(wait) {
			t.Fatalf("wait %s", wait)
		}
	}
	now := time.Now()
	policy := Policy{FirstPauseMin: 5, MaxPauseMin: 1440}
	pause := PauseHarness(HarnessPause{}, now, policy)
	if !HarnessBlocked(pause, now) {
		t.Fatal("blocked")
	}
	if HarnessBlocked(HarnessReady(), now) {
		t.Fatal("ready")
	}
	if HarnessBlocked(pause, pause.Until) {
		t.Fatal("until")
	}
	if len(Kinds()) != 10 {
		t.Fatal(Kinds())
	}
	empty := Fail(Task{}, KindAgentRun, "x", now, Policy{Count: 10, FirstPauseMin: 5, MaxPauseMin: 1440})
	if empty.Counts[KindAgentRun] != 1 {
		t.Fatal("ensure")
	}
	_ = AgentRetry(Task{})
	_ = ChecksGreen(Task{})
}

func TestPolicyForEveryKind(t *testing.T) {
	t.Parallel()

	settings := defaultSettings()
	for _, kind := range Kinds() {
		policy := PolicyFor(settings, kind)
		if policy.Count == 0 {
			t.Fatalf("%s", kind)
		}
	}
}

func TestNewProblemAtLimit(t *testing.T) {
	t.Parallel()

	now := time.Now()
	policy := Policy{Count: 1, FirstPauseMin: 5, MaxPauseMin: 1440}
	task := NewProblem(NewTask(), KindAgentRun, "x", now, policy)
	if task.Wait != WaitPerson {
		t.Fatalf("%#v", task)
	}
}

func TestReportTellsNewProblemFromRepeat(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 25, 1, 0, 0, 0, time.UTC)
	kind := Kinds()[0]
	policy := PolicyFor(defaultSettings(), kind)
	task := Report(NewTask(), kind, "a", now, policy)
	if RetryDue(task, kind, now) {
		t.Fatal("the first failure waits for its pause")
	}
	if task = Report(task, kind, "b", now, policy); !RetryDue(task, kind, now) || task.Counts[kind] != 2 {
		t.Fatalf("another failure starts at once: %#v", task)
	}
}
