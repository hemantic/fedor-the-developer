package slot

import "github.com/hemantic/fedor-the-developer/internal/retry"

// Owner is who currently holds the slot.
type Owner string

const (
	// OwnerHarness is the dispatch harness session.
	OwnerHarness Owner = "harness"
	// OwnerChat is a person in chat.
	OwnerChat Owner = "chat"
)

// Outcome is the agent's result for one run.
type Outcome string

const (
	// OutcomeDone asks the dispatcher to publish.
	OutcomeDone Outcome = "done"
	// OutcomeNeedsInput parks the slot for a person.
	OutcomeNeedsInput Outcome = "needs_input"
	// OutcomeNoChange means there is nothing to publish.
	OutcomeNoChange Outcome = "no_change"
	// OutcomeBlocked parks the slot as blocked.
	OutcomeBlocked Outcome = "blocked"
	// OutcomeNone means the run wrote no outcome.
	OutcomeNone Outcome = "none"
	// OutcomeInvalid means the outcome could not be read.
	OutcomeInvalid Outcome = "invalid"
)

// Result is the dispatcher action after a run ends.
type Result struct {
	Wait        retry.Wait
	Label       string
	Comment     string
	StartRun    bool
	AwaitPlan   bool
	GiveToAgent bool
}

// AfterNoChange posts one comment, sets needs-input, and starts no second run.
func AfterNoChange(explanation string) Result {
	return Result{
		Wait:     retry.WaitPerson,
		Label:    "needs-input",
		Comment:  explanation,
		StartRun: false,
	}
}

// AfterPlanning waits for approval only when a plan exists and the run succeeded.
func AfterPlanning(planExists, failed, timedOut bool) Result {
	if failed || timedOut || !planExists {
		return Result{Wait: retry.WaitRetry, StartRun: false, AwaitPlan: false}
	}
	return Result{Wait: retry.WaitPerson, AwaitPlan: true, Label: "2. plan"}
}

// ChatKeepsTask reports whether the dispatcher must leave a chat-held slot alone.
func ChatKeepsTask(owner Owner) bool {
	return owner == OwnerChat
}

// AfterChatProblem writes the inbox and does not give the task back to the agent.
func AfterChatProblem(owner Owner, problem string) Result {
	if !ChatKeepsTask(owner) {
		return Result{Wait: retry.WaitRunning, GiveToAgent: true, StartRun: true}
	}
	return Result{
		Wait:        retry.WaitChat,
		Comment:     problem,
		GiveToAgent: false,
		StartRun:    false,
	}
}

// Release gives a chat-held task back to the agent.
func Release(owner Owner) Owner {
	if owner == OwnerChat {
		return OwnerHarness
	}
	return owner
}

// PersonWaitExpired is always false. Waiting for a person has no time limit.
func PersonWaitExpired() bool {
	return false
}

// Occupies reports whether the slot uses a place in the instance limit.
func Occupies(wait retry.Wait, phaseActive bool) bool {
	if !phaseActive {
		return false
	}
	return retry.OccupiesCapacity(wait)
}
