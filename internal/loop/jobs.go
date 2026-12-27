package loop

import (
	"context"
	"fmt"
	"sync"

	"github.com/hemantic/fedor-the-developer/internal/claims"
	"github.com/hemantic/fedor-the-developer/internal/landing"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/safety"
)

// jobResult is what a job outside the tick found or changed.
type jobResult struct {
	err         error
	command     string
	output      string
	outcome     *safety.Outcome
	hasDiff     bool
	head        string
	base        string
	pull        safety.Pull
	drafted     bool
	savedBranch string
	// The merge queue reports which tasks it joined and which conflict.
	members   []landing.Member
	conflicts []int
}

// jobBoard holds the jobs of this process. A slot also names its job in
// slots.json, so a job cut off by a restart starts again.
type jobBoard struct {
	mu      sync.Mutex
	running map[int]bool
	done    map[int]jobResult
	wait    sync.WaitGroup
}

func newJobBoard() *jobBoard {
	return &jobBoard{running: map[int]bool{}, done: map[int]jobResult{}}
}

func (b *jobBoard) start(issue int, work func() jobResult, after func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.running[issue] {
		return
	}
	b.running[issue] = true
	b.wait.Add(1)
	go func() {
		defer b.wait.Done()
		result := work()
		b.mu.Lock()
		delete(b.running, issue)
		b.done[issue] = result
		b.mu.Unlock()
		after()
	}()
}

// busy reports whether a job runs or waits to be read.
func (b *jobBoard) busy(issue int) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	_, done := b.done[issue]
	return done || b.running[issue]
}

func (b *jobBoard) runs(issue int) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.running[issue]
}

func (b *jobBoard) take(issue int) (jobResult, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	result, ok := b.done[issue]
	delete(b.done, issue)
	return result, ok
}

// stepJob reads a finished job, or makes sure that the named one runs.
func (s *Service) stepJob(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	if result, ok := s.jobs.take(item.Issue); ok {
		job := item.Job
		item.Job = registry.JobNone
		return s.applyJob(ctx, in, item, job, result)
	}
	if item.Job == registry.JobPublish && !in.githubOK {
		return item
	}
	if item.Job == registry.JobPublish && !s.jobs.runs(item.Issue) {
		if err := s.begin(ctx, in.view, item.Issue, claims.OpPublish); err != nil {
			s.writeLog(fmt.Sprintf("issue %d: nothing is published: %v", item.Issue, err))
			return item
		}
	}
	// The write is registered as a whole, and a job must not touch the records.
	work := s.jobWork(in.plain(), item)
	s.jobs.start(item.Issue, work, s.wakeUp)
	return item
}

func (s *Service) jobWork(in stepInput, item registry.Slot) func() jobResult {
	if item.Job == registry.JobProvision {
		return func() jobResult { return s.provision(s.jobCtx, in, item) }
	}
	return func() jobResult { return s.publish(s.jobCtx, in, item) }
}

func (s *Service) applyJob(ctx context.Context, in stepInput, item registry.Slot, job registry.Job, result jobResult) registry.Slot {
	if job == registry.JobProvision {
		return s.applyProvision(ctx, in, item, result)
	}
	s.answered(item.Issue, claims.OpPublish, result.err)
	return s.applyPublish(ctx, in, item, result)
}

// wakeUp makes the next tick start now instead of after the full interval.
func (s *Service) wakeUp() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}
