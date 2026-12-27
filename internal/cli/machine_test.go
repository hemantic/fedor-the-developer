package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/lock"
	"github.com/hemantic/fedor-the-developer/internal/machine"
	"github.com/hemantic/fedor-the-developer/internal/registry"
)

func TestMachineInStatus(t *testing.T) {
	t.Parallel()
	w, dir := connected(t)
	pool := machine.Pool{Home: w.home, Instance: dir.Name, Own: 5, Now: time.Now, Patience: time.Hour}
	started, err := lock.StartOf(os.Getpid())
	must(t, err)
	must(t, machine.SaveSettings(w.home, machine.Settings{MaxSessions: 2, GitHubReserve: 20}))
	for _, launch := range []string{"12", machine.KindHeal} {
		kind := machine.KindWork
		if launch == machine.KindHeal {
			kind = launch
		}
		if got, err := pool.Take(launch, kind); err != nil || !got {
			t.Fatal(got, err)
		}
	}
	must(t, pool.Started("12", os.Getpid(), started))
	if got, err := pool.Take("13", machine.KindWork); err != nil || got {
		t.Fatal(got, err)
	}
	must(t, registry.SaveSkipped(dir.Skipped(), registry.Skipped{Reason: "all places are taken", Tickets: []registry.Skip{{Issue: 14, Reason: "blocked by #12"}}}))
	must(t, os.WriteFile(dir.Notes(), []byte("Use the small runner."), 0o644))
	must(t, machine.SaveImprove(w.home, machine.Improve{At: time.Now(), Result: "opened pull request 5"}))
	has(t, w.fedor(ExitOK, "status"), "2 of 2 sessions, self-improvement off, last time", "opened pull request 5", dir.Name+": work on #12\n", "self-heal, its session is not known yet",
		"waits for a place since", "takes no new tickets: all places are taken", "#14 is not taken: blocked by #12", "instructions "+dir.Notes())
	must(t, os.WriteFile(filepath.Join(w.home.Machine(), "settings.json"), []byte("{"), 0o644))
	has(t, w.fedor(ExitOK, "status"), "problem: ")
}

func TestStatusWithoutInstances(t *testing.T) {
	t.Parallel()
	has(t, newWorld(t).fedor(ExitOK, "status"), "No instance exists")
}

func TestTuneTheMachine(t *testing.T) {
	t.Parallel()
	w, dir := connected(t)
	has(t, w.fedor(ExitOK, "tune", "--machine-sessions", "3", "--dry-run"), "Would change the settings of this machine")
	has(t, w.fedor(ExitOK, "tune", "--machine-sessions", "3", "--github-reserve", "30", "--self-improvement", "on"), "are written")
	got, err := machine.LoadSettings(w.home)
	must(t, err)
	if got != (machine.Settings{MaxSessions: 3, GitHubReserve: 30, SelfImprovement: true, Update: machine.Update{Auto: true, DelayHours: 24}}) {
		t.Fatalf("%+v", got)
	}
	w.fedor(ExitOK, "tune", "--instance", dir.Name, "--machine-sessions", "4", "--max-slots", "2")
	if got, _ = machine.LoadSettings(w.home); got.MaxSessions != 4 {
		t.Fatalf("%+v", got)
	}
	for _, args := range [][]string{{"--machine-sessions", "0"}, {"--github-reserve", "101"}, {"--github-reserve", "many"}} {
		w.fedor(ExitUsage, append([]string{"tune"}, args...)...)
	}
	w.fedor(ExitUsage, "tune", "--instance", dir.Name, "--machine-sessions", "0")
	has(t, w.fedor(ExitUsage, "tune", "--undo", "--machine-sessions", "3"), "goes without")
	must(t, os.WriteFile(filepath.Join(w.home.Machine(), "settings.json"), []byte(`{"other":1}`), 0o644))
	if text := w.fedor(ExitFail, "tune", "--machine-sessions", "3"); !strings.Contains(text, "settings.json") {
		t.Fatal(text)
	}
}
