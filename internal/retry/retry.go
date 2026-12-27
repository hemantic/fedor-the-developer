package retry

import (
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
)

// Kind is one class of problem with its own count and pause.
type Kind string

const (
	// KindAgentRun is a failed or timed-out agent run.
	KindAgentRun Kind = "agent-run"
	// KindPlanning is a failed or timed-out planning run.
	KindPlanning Kind = "planning"
	// KindProvision is worktree preparation.
	KindProvision Kind = "provision"
	// KindPrepush is the project's checks before publishing.
	KindPrepush Kind = "prepush"
	// KindConflict is a merge conflict.
	KindConflict Kind = "conflict"
	// KindCheckFailed is a failed check of the candidate.
	KindCheckFailed Kind = "check-failed"
	// KindCIInfra is a confirmed infrastructure failure of CI.
	KindCIInfra Kind = "ci-infra"
	// KindCIMissing is a CI run that is missing or does not end.
	KindCIMissing Kind = "ci-missing"
	// KindCIUnresolved is a CI diagnosis that stayed unknown.
	KindCIUnresolved Kind = "ci-unresolved"
	// KindSource is a source of collected issues that does not answer.
	KindSource Kind = "source"
)

// Wait is why a claimed task is not running.
type Wait string

const (
	// WaitRunning means the task is being worked on.
	WaitRunning Wait = "running"
	// WaitRetry means the task waits for its next retry.
	WaitRetry Wait = "retry"
	// WaitPerson means a person must act.
	WaitPerson Wait = "person"
	// WaitBaseBroken means the base branch checks failed.
	WaitBaseBroken Wait = "baseBroken"
	// WaitLanding means the task is in the landing path.
	WaitLanding Wait = "landing"
	// WaitChat means a chat holds the task.
	WaitChat Wait = "chat"
	// WaitCI means the task waits for CI.
	WaitCI Wait = "ci"
)

// Policy is the count and pauses of one kind.
type Policy struct {
	Count         int
	FirstPauseMin int
	MaxPauseMin   int
}

// PolicyFor returns the settings of one kind, inheriting the default.
func PolicyFor(settings config.Retries, kind Kind) Policy {
	override := overrideFor(settings, kind)
	policy := Policy{Count: 10, FirstPauseMin: 5, MaxPauseMin: 1440}
	applyOverride(&policy, settings.Default)
	applyOverride(&policy, override)
	return policy
}

func overrideFor(settings config.Retries, kind Kind) config.RetryOverride {
	switch kind {
	case KindAgentRun:
		return settings.AgentRun
	case KindPlanning:
		return settings.Planning
	case KindProvision:
		return settings.Provision
	case KindPrepush:
		return settings.Prepush
	case KindConflict:
		return settings.Conflict
	case KindCheckFailed:
		return settings.CheckFailed
	case KindCIInfra:
		return settings.CIInfra
	case KindCIMissing:
		return settings.CIMissing
	case KindCIUnresolved:
		return settings.CIUnresolved
	case KindSource:
		return settings.Source
	default:
		return config.RetryOverride{}
	}
}

func applyOverride(policy *Policy, override config.RetryOverride) {
	if override.Count != nil {
		policy.Count = *override.Count
	}
	if override.FirstPauseMin != nil {
		policy.FirstPauseMin = *override.FirstPauseMin
	}
	if override.MaxPauseMin != nil {
		policy.MaxPauseMin = *override.MaxPauseMin
	}
}

// Pause is min(first * 2^(n-1), longest) for retry n, starting at 1.
func Pause(policy Policy, count int) time.Duration {
	if count < 1 {
		count = 1
	}
	minutes := policy.FirstPauseMin
	for i := 1; i < count; i++ {
		if minutes >= policy.MaxPauseMin {
			minutes = policy.MaxPauseMin
			break
		}
		minutes *= 2
	}
	if minutes > policy.MaxPauseMin {
		minutes = policy.MaxPauseMin
	}
	return time.Duration(minutes) * time.Minute
}

// Task is the durable retry state of one issue.
type Task struct {
	Counts      map[Kind]int       `json:"counts"`
	NextAt      map[Kind]time.Time `json:"nextAt"`
	LastFailure map[Kind]string    `json:"lastFailure"`
	Saved       map[Kind]int       `json:"saved"`
	Wait        Wait               `json:"wait"`
	Reason      string             `json:"reason"`
	// Resume asks the loop to continue the task at once. The loop clears it.
	Resume bool `json:"resume,omitempty"`
}

// NewTask returns empty retry state.
func NewTask() Task {
	return Task{
		Counts:      make(map[Kind]int),
		NextAt:      make(map[Kind]time.Time),
		LastFailure: make(map[Kind]string),
		Saved:       make(map[Kind]int),
		Wait:        WaitRunning,
	}
}

// Fail records a problem. When the limit is reached the task waits for a person.
func Fail(task Task, kind Kind, fingerprint string, now time.Time, policy Policy) Task {
	task = ensure(task)
	if saved, ok := task.Saved[kind]; ok && task.LastFailure[kind] == fingerprint {
		task.Counts[kind] = saved
		delete(task.Saved, kind)
	}
	task.Counts[kind]++
	task.LastFailure[kind] = fingerprint
	if task.Counts[kind] >= policy.Count {
		task.Wait = WaitPerson
		task.Reason = "retries spent for " + string(kind)
		delete(task.NextAt, kind)
		return task
	}
	task.Wait = WaitRetry
	task.NextAt[kind] = now.Add(Pause(policy, task.Counts[kind]))
	return task
}

// Report records a problem and picks the rule: a different failure of the same
// kind means the earlier one was fixed, so the next run starts at once.
func Report(task Task, kind Kind, fingerprint string, now time.Time, policy Policy) Task {
	last, seen := task.LastFailure[kind]
	if seen && last != fingerprint {
		return NewProblem(task, kind, fingerprint, now, policy)
	}
	return Fail(task, kind, fingerprint, now, policy)
}

// NewProblem starts the next run at once after a different failure, and still counts.
func NewProblem(task Task, kind Kind, fingerprint string, now time.Time, policy Policy) Task {
	task = Fail(task, kind, fingerprint, now, policy)
	if task.Wait == WaitRetry {
		task.Wait = WaitRunning
		task.NextAt[kind] = now
	}
	return task
}

// RetryDue reports whether the pause for kind has ended.
func RetryDue(task Task, kind Kind, now time.Time) bool {
	at, ok := task.NextAt[kind]
	return ok && !now.Before(at)
}

// BecomeRunning marks a due retry as running.
func BecomeRunning(task Task, kind Kind, now time.Time) Task {
	if RetryDue(task, kind, now) {
		task.Wait = WaitRunning
	}
	return task
}

// PersonRetry zeros every count and runs at once.
func PersonRetry(task Task) Task {
	task = NewTask()
	task.Resume = true
	return task
}

// AgentRetry saves the counts, zeros them, and runs at once.
func AgentRetry(task Task) Task {
	task = ensure(task)
	for kind, count := range task.Counts {
		if count > 0 {
			task.Saved[kind] = count
		}
		task.Counts[kind] = 0
	}
	task.Wait = WaitRunning
	task.Resume = true
	task.NextAt = make(map[Kind]time.Time)
	return task
}

// ChecksGreen resets CI kinds and agent runs. Planning and provision stay.
func ChecksGreen(task Task) Task {
	task = ensure(task)
	for _, kind := range []Kind{KindCheckFailed, KindCIInfra, KindCIMissing, KindCIUnresolved, KindAgentRun} {
		delete(task.Counts, kind)
		delete(task.NextAt, kind)
		delete(task.LastFailure, kind)
		delete(task.Saved, kind)
	}
	return task
}

// OccupiesCapacity reports whether a wait uses a slot in the instance limit.
func OccupiesCapacity(wait Wait) bool {
	switch wait {
	case WaitRunning:
		return true
	case WaitRetry, WaitPerson, WaitBaseBroken, WaitLanding, WaitChat, WaitCI:
		return false
	default:
		return false
	}
}

// HarnessPause is the machine pause for launches.
type HarnessPause struct {
	Until time.Time `json:"until"`
	Step  int       `json:"step"`
	// Reason is a problem that only a finished session disproves, such as an
	// expired login or a used-up limit.
	Reason string `json:"reason,omitempty"`
}

// PauseHarness grows the machine pause. Task counts do not change.
func PauseHarness(pause HarnessPause, now time.Time, policy Policy) HarnessPause {
	pause.Step++
	pause.Until = now.Add(Pause(policy, pause.Step))
	return pause
}

// HarnessReady clears the machine pause after a successful launch.
func HarnessReady() HarnessPause {
	return HarnessPause{}
}

// HarnessBlocked reports whether launches are paused.
func HarnessBlocked(pause HarnessPause, now time.Time) bool {
	return !pause.Until.IsZero() && now.Before(pause.Until)
}

func ensure(task Task) Task {
	if task.Counts == nil {
		task.Counts = make(map[Kind]int)
	}
	if task.NextAt == nil {
		task.NextAt = make(map[Kind]time.Time)
	}
	if task.LastFailure == nil {
		task.LastFailure = make(map[Kind]string)
	}
	if task.Saved == nil {
		task.Saved = make(map[Kind]int)
	}
	return task
}

// Kinds lists every retry kind.
func Kinds() []Kind {
	return []Kind{
		KindAgentRun, KindPlanning, KindProvision, KindPrepush, KindConflict,
		KindCheckFailed, KindCIInfra, KindCIMissing, KindCIUnresolved, KindSource,
	}
}
