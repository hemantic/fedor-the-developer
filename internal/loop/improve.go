package loop

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/github"
	"github.com/hemantic/fedor-the-developer/internal/harness"
	"github.com/hemantic/fedor-the-developer/internal/lock"
	"github.com/hemantic/fedor-the-developer/internal/machine"
)

const improveEvery = 24 * time.Hour

const improvePrompt = `This is the repository of Fedor, the dispatcher that started you. Improve it.

.dispatch/metrics holds the Prometheus files of the dispatchers on this
machine. Their names and labels are explained in docs/user/metrics.md. Find
one problem of the dispatcher itself that they show, such as failed ticks,
repeated tries, or stalled slots. A problem of a repository that a dispatcher
serves is not yours.

Read AGENTS.md. Fix the cause of that one problem with tests, or change
nothing. Do not commit, push, or open a pull request: the dispatcher does it.
Do not copy numbers, names of instances, or issue numbers from the metrics into
the repository or into your summary.

When you stop, write .dispatch/outcome.json:

{"status": "done", "summary": "What was wrong and what you changed"}

Use the status "no_change" when the metrics show no such problem.`

// stepImprove runs the self-improvement of the dispatcher, once a day for the
// whole machine. Any instance starts it, and any instance finishes it.
func (s *Service) stepImprove(ctx context.Context, in stepInput) {
	if !in.githubOK || !s.improves() {
		return
	}
	hold, err := lock.Shared(machine.ImproveLock(s.Home))
	s.logFailure(err)
	if err != nil {
		return
	}
	defer func() { _ = hold.Close() }()
	// Another instance may have been here a moment ago.
	run, _ := machine.LoadImprove(s.Home)
	owner, repo, _ := strings.Cut(machine.Source, "/")
	client := github.Client{Runner: s.Runner, GH: in.client.GH, Owner: owner, Repo: repo}
	switch {
	case run.PID != 0:
		if s.improveRuns(in, run) {
			return
		}
		run.PID, run.Result = 0, s.finishImprove(ctx, client, run.Branch)
	case s.now().Sub(run.At) < improveEvery || s.launchesPaused() || !s.place(in, machine.KindImprove, machine.KindImprove):
		return
	default:
		run = s.startImprove(ctx, in, client)
	}
	if run.Result != "" {
		s.writeLog("self-improvement: " + run.Result)
	}
	s.logFailure(machine.SaveImprove(s.Home, run))
}

func (s *Service) logFailure(err error) {
	if err != nil {
		s.writeLog(err.Error())
	}
}

// improves reports that a run is under way, or that one is wanted and has
// metrics to read.
func (s *Service) improves() bool {
	settings, err := machine.LoadSettings(s.Home)
	run, runErr := machine.LoadImprove(s.Home)
	if err != nil || runErr != nil {
		return false
	}
	return run.PID != 0 || settings.SelfImprovement && len(s.metricFiles()) > 0
}

func (s *Service) metricFiles() []string {
	files, _ := filepath.Glob(filepath.Join(s.Home.MachineMetrics(), "*.prom"))
	return files
}

// improveRuns stops a session that is over its limit.
func (s *Service) improveRuns(in stepInput, run machine.Improve) bool {
	session := harness.Attach(run.PID, run.Start, machine.ImproveClone(s.Home))
	if session.Ended() {
		return false
	}
	limit := time.Duration(in.layers.Service.RunTimeoutMin) * time.Minute
	if limit > 0 && s.now().Sub(run.At) >= limit {
		_ = stopSession(session)
	}
	return true
}

func (s *Service) startImprove(ctx context.Context, in stepInput, client github.Client) machine.Improve {
	run := machine.Improve{At: s.now(), Instance: s.Dir.Name, Branch: "improve-" + s.now().UTC().Format("20060102-150405")}
	allowed, err := client.CanWrite(ctx)
	if err == nil && !allowed {
		run.Result = "stopped, because this account may not push to " + machine.Source
		return run
	}
	if err == nil {
		err = s.prepareImprove(ctx, client, run.Branch)
	}
	if err != nil {
		run.Result = "did not start: " + err.Error()
		return run
	}
	session, err := s.startSession(in, machine.KindImprove, harness.Request{Worktree: machine.ImproveClone(s.Home), Prompt: improvePrompt})
	if err != nil {
		run.Result = "did not start: " + err.Error()
		return run
	}
	run.PID, run.Start = session.PID, session.Started
	return run
}

// prepareImprove brings the machine's own clone to the newest commit. No
// service runs from it.
func (s *Service) prepareImprove(ctx context.Context, client github.Client, branch string) error {
	clone := machine.ImproveClone(s.Home)
	if _, err := os.Stat(filepath.Join(clone, ".git")); err != nil {
		_ = os.RemoveAll(clone)
		if _, err := s.Runner.Run(ctx, "", client.GH, "repo", "clone", machine.Source, clone); err != nil {
			return err
		}
	}
	base, err := client.DefaultBranch(ctx)
	if err != nil {
		return err
	}
	for _, args := range [][]string{
		{"fetch", "--quiet", "origin", "+refs/heads/" + base + ":refs/remotes/origin/" + base},
		{"reset", "--quiet", "--hard"},
		{"clean", "-fdq"},
		{"checkout", "--quiet", "-B", branch, remoteBase(base)},
	} {
		if _, err := git(ctx, s.Runner, clone, args...); err != nil {
			return err
		}
	}
	_ = os.Remove(filepath.Join(clone, ".dispatch", "outcome.json"))
	for _, path := range s.metricFiles() {
		text, err := os.ReadFile(path)
		err = cmp.Or(err, writeLive(filepath.Join(clone, ".dispatch", "metrics"), filepath.Base(path), string(text)))
		if err != nil {
			return err
		}
	}
	return harness.Prepare(clone)
}

// finishImprove publishes what the session changed.
func (s *Service) finishImprove(ctx context.Context, client github.Client, branch string) string {
	clone := machine.ImproveClone(s.Home)
	outcome := harness.ReadOutcome(clone)
	if outcome == nil || !outcome.Valid {
		return "the session ended without a result"
	}
	if outcome.Status != "done" {
		return "nothing was changed: " + outcome.Summary
	}
	title, _, _ := strings.Cut(strings.TrimSpace(outcome.Summary), "\n")
	base, err := client.DefaultBranch(ctx)
	if err == nil {
		err = commitAll(ctx, s.Runner, clone, title, true)
	}
	if err != nil {
		return "the change was not published: " + err.Error()
	}
	if !hasDiff(ctx, s.Runner, clone, remoteBase(base)) {
		return "the session changed nothing"
	}
	if err := pushTo(ctx, s.Runner, clone, branch); err != nil {
		return "the change was not published: " + err.Error()
	}
	number, err := client.CreatePR(ctx, title, outcome.Summary, branch, base, false)
	if err != nil {
		return "the pull request was not opened: " + err.Error()
	}
	return fmt.Sprintf("opened pull request %d in %s", number, machine.Source)
}
