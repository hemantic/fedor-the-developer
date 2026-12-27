package slot

import (
	"testing"

	"github.com/hemantic/fedor-the-developer/internal/retry"
)

func TestAfterNoChangeAndPlanning(t *testing.T) {
	t.Parallel()

	got := AfterNoChange("nothing to change")
	if got.StartRun || got.Label != "needs-input" || got.Comment == "" {
		t.Fatalf("%#v", got)
	}
	if AfterPlanning(false, false, false).AwaitPlan {
		t.Fatal("no plan")
	}
	if AfterPlanning(true, true, false).AwaitPlan || AfterPlanning(true, false, true).AwaitPlan {
		t.Fatal("failed plan")
	}
	if !AfterPlanning(true, false, false).AwaitPlan {
		t.Fatal("await")
	}
}

func TestChatHoldAndCapacity(t *testing.T) {
	t.Parallel()

	if !ChatKeepsTask(OwnerChat) || ChatKeepsTask(OwnerHarness) {
		t.Fatal("chat")
	}
	held := AfterChatProblem(OwnerChat, "ci failed")
	if held.GiveToAgent || held.StartRun || held.Wait != retry.WaitChat {
		t.Fatalf("%#v", held)
	}
	free := AfterChatProblem(OwnerHarness, "ci failed")
	if !free.GiveToAgent {
		t.Fatal("harness")
	}
	if Release(OwnerChat) != OwnerHarness || Release(OwnerHarness) != OwnerHarness {
		t.Fatal("release")
	}
	if PersonWaitExpired() {
		t.Fatal("timeout")
	}
	if !Occupies(retry.WaitRunning, true) || Occupies(retry.WaitCI, true) || Occupies(retry.WaitRunning, false) {
		t.Fatal("occupies")
	}
}
