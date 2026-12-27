package loop

import (
	"flag"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/retry"
)

// The default sweep is a sample. The flags reach every call:
// go test ./internal/loop -run OneRefused -args -sweep.from 2 -sweep.step 9
var (
	sweepFrom = flag.Int("sweep.from", 1, "first refused call")
	sweepStep = flag.Int("sweep.step", 27, "distance between refused calls")
)

// lifecycle takes one ticket from the label through failed CI, a remark, and
// the merge. It returns the number of calls to git and gh.
func lifecycle(t *testing.T, failAt int) int {
	r := ciRig(t, doneWork)
	r.runner.mu.Lock()
	r.runner.calls, r.runner.failAt = 0, failAt
	r.runner.mu.Unlock()
	defer func() {
		if t.Failed() {
			t.Logf("refused call %d: %s", failAt, r.runner.failed)
		}
	}()
	due := func(ok func() bool) func() bool {
		return func() bool {
			if r.slot().Wait == retry.WaitRetry {
				r.clock = r.clock.Add(11 * time.Minute)
			}
			return ok()
		}
	}
	r.issue("go")
	r.until("CI", due(r.waits(retry.WaitCI)))
	first := r.slot().HeadSHA
	r.ci(r.baseSHA(), "main", "completed", "success")
	r.ci(first, branch12, "completed", "failure")
	r.until("the fix is published", due(func() bool { return r.waits(retry.WaitCI)() && r.slot().HeadSHA != first }))
	r.ci(r.slot().HeadSHA, branch12, "completed", "success")
	r.until("review", due(r.inReview))
	second := r.slot().HeadSHA
	r.comment(12, "writer", "Rename the field.")
	r.until("the remark is done", due(func() bool { return r.waits(retry.WaitCI)() && r.slot().HeadSHA != second }))
	r.ci(r.slot().HeadSHA, branch12, "completed", "success")
	r.until("review again", due(r.inReview))
	merged := r.merge()
	r.until("the task ends", due(r.gone))
	pulls := r.gh().list("pulls")
	if len(pulls) != 1 || r.labels() != "[]" || r.gh().list("issues")[0]["state"] != "CLOSED" {
		t.Fatalf("pulls %v labels %s", pulls, r.labels())
	}
	if text := r.git(r.origin, "show", merged+":work.txt"); !strings.Contains(text, "run 1") {
		t.Fatalf("lost work: %s", text)
	}
	r.runner.mu.Lock()
	defer r.runner.mu.Unlock()
	return r.runner.calls
}

// TestOneRefusedCallLosesNothing refuses each call of the lifecycle in turn.
func TestOneRefusedCallLosesNothing(t *testing.T) {
	t.Parallel()
	total := lifecycle(t, 0)
	for call := *sweepFrom; call <= total; call += *sweepStep {
		t.Run(fmt.Sprint(call), func(t *testing.T) {
			t.Parallel()
			lifecycle(t, call)
		})
	}
}
