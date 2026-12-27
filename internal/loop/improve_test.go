package loop

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/machine"
	"github.com/hemantic/fedor-the-developer/internal/proc"
)

// workshop answers for the repository of the dispatcher and passes the rest on.
type workshop struct {
	proc.Runner
	origin string
	push   bool
	fail   string
	pulls  int
}

func (w *workshop) Run(ctx context.Context, dir, name string, args ...string) (proc.Result, error) {
	call := filepath.Base(name) + " " + strings.Join(args, " ")
	switch {
	case w.fail != "" && strings.Contains(call, w.fail):
		return proc.Result{}, ferr.New(ferr.KindProcess, "refused "+w.fail)
	case !strings.Contains(call, machine.Source):
		return w.Runner.Run(ctx, dir, name, args...)
	case strings.HasPrefix(call, "gh repo clone"):
		return proc.OS{}.Run(ctx, "", "git", "clone", "-q", "-c", "user.name=t", "-c", "user.email=t@example.com", w.origin, args[len(args)-1])
	case strings.HasPrefix(call, "gh pr create"):
		w.pulls++
		return proc.Result{Stdout: "https://github.com/" + machine.Source + "/pull/5\n"}, nil
	case w.push:
		return proc.Result{Stdout: `{"default_branch":"main","permissions":{"push":true}}`}, nil
	default:
		return proc.Result{Stdout: `{"default_branch":"main","permissions":{"push":false}}`}, nil
	}
}

// improving is a machine with self-improvement on. The agent does work.
func improving(t *testing.T, work string) (*rig, *workshop) {
	t.Helper()
	r := newRig(t, work)
	w := &workshop{Runner: r.runner, origin: r.origin, push: true}
	r.svc.Runner = w
	noError(t, machine.SaveSettings(r.svc.Home, machine.Settings{MaxSessions: 5, GitHubReserve: 20, SelfImprovement: true}))
	return r, w
}

func (r *rig) improve() machine.Improve {
	r.t.Helper()
	run, err := machine.LoadImprove(r.svc.Home)
	noError(r.t, err)
	return run
}

func TestSelfImprovement(t *testing.T) {
	t.Parallel()
	r, w := improving(t, doneWork+"cp -R .dispatch/metrics \"$here/seen\"\n")
	before := r.git(r.checkout, "rev-parse", "HEAD")
	r.until("the first run ends", func() bool { return r.improve().Result != "" })
	run := r.improve()
	if run.Result != "opened pull request 5 in "+machine.Source || w.pulls != 1 || run.PID != 0 {
		t.Fatalf("%+v", run)
	}
	if names, _ := os.ReadDir(filepath.Join(r.tools, "seen")); len(names) == 0 {
		t.Fatal("the session sees the metrics")
	}
	if files := r.git(r.origin, "diff", "--name-only", "main", run.Branch); files != "work.txt" {
		t.Fatal(files)
	}
	if r.git(r.checkout, "rev-parse", "HEAD") != before || r.git(r.checkout, "status", "--porcelain") != "" {
		t.Fatal("the checkout of the service changed")
	}
	r.settle()
	if r.tasks() != 1 {
		t.Fatal("once a day")
	}
	later(25*time.Hour, r)
	w.push = false
	r.until("the next day", func() bool { return strings.Contains(r.improve().Result, "may not push") })
	r.contains(r.log(), "self-improvement: stopped")
}

func TestSelfImprovementThatCannotGoOn(t *testing.T) {
	t.Parallel()
	for _, item := range []struct{ fail, work, want string }{
		{"gh api repos/" + machine.Source, doneWork, "did not start"},
		{"repo clone", doneWork, "did not start"},
		{"checkout --quiet", doneWork, "did not start"},
		{"push --no-verify", doneWork, "was not published"},
		{"commit -m", doneWork, "was not published"},
		{"pr create", doneWork, "was not opened"},
		{"", "exit 0\n", "without a result"},
		{"", "echo '{\"status\":\"no_change\",\"summary\":\"All is well\"}' > .dispatch/outcome.json\n", "nothing was changed: All is well"},
		{"", "echo '{\"status\":\"done\",\"summary\":\"Nothing\"}' > .dispatch/outcome.json\n", "changed nothing"},
	} {
		t.Run(item.fail+item.want, func(t *testing.T) {
			t.Parallel()
			r, w := improving(t, item.work)
			w.fail = item.fail
			r.until(item.want, func() bool { return strings.Contains(r.improve().Result, item.want) })
		})
	}
}

func TestSelfImprovementOfAnotherInstance(t *testing.T) {
	t.Parallel()
	r, _ := improving(t, waitingWork)
	r.until("the session runs", func() bool { return r.improve().PID != 0 })
	other := r.beside("second", `{}`)
	other.svc.Runner = r.svc.Runner
	other.tick()
	if r.tasks() != 1 || r.improve().PID == 0 {
		t.Fatal("one run for the whole machine")
	}
	r.settle0()
	later(3*time.Hour, r, other)
	together("the session ran too long", func() bool { return strings.Contains(r.improve().Result, "without a result") }, other)
}

func TestSelfImprovementNeedsItsFiles(t *testing.T) {
	t.Parallel()
	r, _ := improving(t, doneWork)
	in, err := r.svc.observe(bg)
	noError(t, err)
	clone := machine.ImproveClone(r.svc.Home)
	noError(t, os.MkdirAll(filepath.Join(clone, ".git"), 0o755))
	client := in.client
	client.Repo = "none"
	if r.svc.prepareImprove(bg, client, "x") == nil {
		t.Fatal("no default branch")
	}
	noError(t, os.RemoveAll(clone))
	r.tick()
	noError(t, os.RemoveAll(clone))
	later(25*time.Hour, r)
	inTheWay(t, filepath.Join(r.svc.Home.MachineMetrics(), "bad.prom"))
	r.svc.stepImprove(bg, in)
	if text := r.improve().Result; !strings.Contains(text, "did not start") {
		t.Fatal(text)
	}
	noError(t, os.RemoveAll(filepath.Join(r.svc.Home.MachineMetrics(), "bad.prom")))
	later(25*time.Hour, r)
	put(t, r.svc.Dir.HarnessJSON(), "{}")
	put(t, r.svc.Dir.Secrets(), "{")
	r.svc.stepImprove(bg, in)
	if text := r.improve().Result; !strings.Contains(text, "did not start") {
		t.Fatal(text)
	}
	inTheWay(t, machine.ImproveLock(r.svc.Home))
	r.svc.stepImprove(bg, in)
	r.contains(r.log(), "improve.lock")
}
