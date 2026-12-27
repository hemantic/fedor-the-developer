package loop

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/lock"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/update"
)

// installed makes the service run as an installed version of its machine. Each
// version writes the mode that it is started with.
func (r *rig) installed(version string) {
	r.t.Helper()
	app := r.svc.Home.App()
	for _, name := range []string{"1.0.0", "1.1.0"} {
		mark := filepath.Join(r.tools, "started-"+name)
		put(r.t, update.Program(r.svc.Home, name), "#!/bin/sh\necho \"$2\" >> '"+mark+"'\n")
	}
	put(r.t, filepath.Join(app, "current"), version+"\n")
	r.svc.version, r.svc.holdPoll = version, time.Millisecond
}

func (r *rig) started(version string) string {
	return strings.TrimSpace(read(filepath.Join(r.tools, "started-"+version)))
}

func (r *rig) switching(step update.Step) {
	r.t.Helper()
	state := update.State{}
	if step != "" {
		state.Txn = &update.Txn{ID: "x", Old: "1.0.0", New: "1.1.0", Step: step}
	}
	data, err := json.Marshal(state)
	if err != nil {
		r.t.Fatal(err)
	}
	path := filepath.Join(r.svc.Home.Machine(), "update.json")
	put(r.t, path+".new", string(data))
	if err := os.Rename(path+".new", path); err != nil {
		r.t.Fatal(err)
	}
}

// admit asks for admission in the background.
func (r *rig) admit(ctx context.Context) chan error {
	out := make(chan error, 1)
	go func() { out <- r.svc.admitted(ctx) }()
	return out
}

func (r *rig) wait(what string, done func() bool) {
	r.t.Helper()
	for range 2000 {
		if done() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	r.t.Fatal("no " + what)
}

func (r *rig) answered() update.Answer { return update.LoadAnswer(r.svc.Home, r.svc.unit(), "x") }

func TestServiceHoldsDuringASwitch(t *testing.T) {
	t.Parallel()
	r := newRig(t, doneWork)
	r.installed("1.0.0")
	ctx := context.Background()
	if err := r.svc.admitted(ctx); err != nil {
		t.Fatal(err)
	}
	r.switching(update.StepBarrier)
	admitted := r.admit(ctx)
	r.wait("answer", func() bool { return r.answered() == update.Answer{Txn: "x", Version: "1.0.0", Stage: update.StageHeld} })
	if len(admitted) != 0 {
		t.Fatal("it works during the switch")
	}
	// The switch was given up, so the service goes on.
	r.switching("")
	if err := <-admitted; err != nil {
		t.Fatal(err)
	}
	// It takes the new version when the machine has one.
	r.switching(update.StepBarrier)
	admitted = r.admit(ctx)
	put(t, filepath.Join(r.svc.Home.App(), "current"), "1.1.0\n")
	r.switching(update.StepVerifying)
	if err := <-admitted; !errors.Is(err, ErrRestart) {
		t.Fatal(err)
	}
	r.svc.version = "1.1.0"
	admitted = r.admit(ctx)
	r.wait("verification", func() bool {
		return r.answered() == update.Answer{Txn: "x", Version: "1.1.0", Stage: update.StageVerified, Starts: 1}
	})
	if len(admitted) != 0 || read(r.svc.Dir.Heartbeat()) != "" {
		t.Fatal("it works before the switch is decided")
	}
	r.switching("")
	if err := <-admitted; err != nil {
		t.Fatal(err)
	}
	// The new version leaves when the old one comes back, also afterwards.
	r.switching(update.StepRollingBack)
	if err := r.svc.admitted(ctx); !errors.Is(err, ErrRestart) {
		t.Fatal(err)
	}
	put(t, filepath.Join(r.svc.Home.App(), "current"), "1.0.0\n")
	r.switching("")
	if err := r.svc.admitted(ctx); !errors.Is(err, ErrRestart) {
		t.Fatal(err)
	}
}

func TestTheNewVersionCannotReadTheState(t *testing.T) {
	t.Parallel()
	r := newRig(t, doneWork)
	r.installed("1.1.0")
	r.switching(update.StepVerifying)
	put(t, r.svc.Dir.Slots(), "{")
	if err := update.SaveAnswer(r.svc.Home, r.svc.unit(), update.Answer{Txn: "x", Version: "1.1.0", Stage: update.StageStarting, Starts: 1}); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	admitted := r.admit(ctx)
	r.wait("problem", func() bool { return r.answered().Problem != "" })
	stop()
	if err := <-admitted; err != nil || r.answered().Starts != 2 || r.answered().Stage != update.StageStarting {
		t.Fatal(err, r.answered())
	}
}

// A job that takes too long is cut off, and the service starts anew, because
// its job has to run again.
func TestSwitchCutsJobs(t *testing.T) {
	t.Parallel()
	r := newRig(t, doneWork)
	r.installed("1.0.0")
	jobCtx, stop := context.WithCancel(context.Background())
	r.svc.stopJobs, r.svc.settleLimit = stop, 10*time.Millisecond
	r.svc.jobs.start(12, func() jobResult {
		<-jobCtx.Done()
		return jobResult{}
	}, func() {})
	r.switching(update.StepBarrier)
	admitted := r.admit(context.Background())
	r.wait("answer", func() bool { return r.answered().Stage == update.StageHeld })
	r.switching("")
	if err := <-admitted; !errors.Is(err, ErrRestart) {
		t.Fatal(err)
	}
}

// When the process of a switch died, a service starts the old version to
// finish it. While it lives, nobody interferes.
func TestOrphanedSwitch(t *testing.T) {
	t.Parallel()
	r := newRig(t, doneWork)
	r.installed("1.0.0")
	r.switching(update.StepBarrier)
	hold, ok, err := lock.Try(filepath.Join(r.svc.Home.Machine(), "update.lock"))
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	clock := make(chan time.Duration, 1)
	clock <- 0
	start := r.clock
	r.svc.Now = func() time.Time {
		passed := <-clock + 5*time.Second
		clock <- passed
		return start.Add(passed)
	}
	ctx, stop := context.WithCancel(context.Background())
	admitted := r.admit(ctx)
	time.Sleep(50 * time.Millisecond)
	if r.started("1.0.0") != "" {
		t.Fatal("its process lives")
	}
	if err := hold.Close(); err != nil {
		t.Fatal(err)
	}
	r.wait("recovery", func() bool { return strings.HasPrefix(r.started("1.0.0"), update.ModeResume) })
	stop()
	if err := <-admitted; err != nil {
		t.Fatal(err)
	}
}

func TestDamagedUpdateState(t *testing.T) {
	t.Parallel()
	r := newRig(t, doneWork)
	r.installed("1.0.0")
	put(t, filepath.Join(r.svc.Home.Machine(), "update.json"), "{")
	ctx, stop := context.WithCancel(context.Background())
	admitted := r.admit(ctx)
	r.wait("heartbeat", func() bool {
		beat, _ := registry.LoadHeartbeat(r.svc.Dir.Heartbeat())
		return strings.Contains(beat.Error, "update.json")
	})
	stop()
	if err := <-admitted; err != nil {
		t.Fatal(err)
	}
}

func TestServiceLooksForReleases(t *testing.T) {
	t.Parallel()
	r := newRig(t, doneWork)
	r.tick()
	if r.started("1.0.0") != "" {
		t.Fatal("a build of a developer follows no release")
	}
	r.installed("1.0.0")
	r.tick()
	r.wait("look", func() bool { return r.started("1.0.0") == update.ModeAuto })
	r.tick()
	if r.started("1.0.0") != update.ModeAuto {
		t.Fatal("it looked twice")
	}
	r.svc.startUpdate(r.tools+"/none", update.ModeAuto)
	inTheWay(t, update.Log(r.svc.Home))
	r.svc.startUpdate(r.tools+"/none", update.ModeAuto)
	if text := read(filepath.Join(r.svc.Dir.Logs(), "dispatcher.log")); !strings.Contains(text, "none") || !strings.Contains(text, "update.log") {
		t.Fatal(text)
	}
}

func TestNoteOutdated(t *testing.T) {
	t.Parallel()
	r := newRig(t, doneWork)
	for range 2 {
		r.svc.noteOutdated([]string{"trunk is called baseBranch now"})
	}
	if n := strings.Count(read(filepath.Join(r.svc.Dir.Logs(), "dispatcher.log")), "trunk is called"); n != 1 {
		t.Fatal(n)
	}
}

func TestNoteVersion(t *testing.T) {
	t.Parallel()
	r := newRig(t, doneWork)
	r.svc.noteVersion()
	r.installed("1.0.0")
	r.svc.noteVersion()
	r.svc.noteVersion()
	rec, _, err := instance.Load(r.svc.Home, r.name)
	if err != nil || rec.DispatcherVersion != "1.0.0" {
		t.Fatal(rec, err)
	}
}

// Run ends with a restart when the machine has another version.
func TestRunRestarts(t *testing.T) {
	t.Parallel()
	r := newRig(t, doneWork)
	r.installed("1.0.0")
	put(t, filepath.Join(r.svc.Home.App(), "current"), "1.1.0\n")
	if err := r.svc.Run(context.Background()); !errors.Is(err, ErrRestart) {
		t.Fatal(err)
	}
}

// Another machine has a later version that writes a newer format. This one
// takes nothing and changes nothing in the records.
func TestNewerRecordsOfAnotherMachine(t *testing.T) {
	t.Parallel()
	r := newRig(t, doneWork)
	r.until("a view", func() bool { return r.git(r.origin, "for-each-ref", "refs/fedor/") != "" })
	tree := r.git(r.origin, "hash-object", "-t", "tree", "-w", "/dev/null")
	sha := r.git(r.origin, "-c", "user.name=x", "-c", "user.email=x", "commit-tree", tree, "-m", `{"format":99,"owner":"other-abc123","attempt":1}`)
	r.git(r.origin, "update-ref", "refs/fedor/claims/40", sha)
	before := r.git(r.origin, "for-each-ref", "refs/fedor/")
	r.issue("go")
	for range 4 {
		r.clock = r.clock.Add(2 * time.Hour)
		r.tick()
	}
	skipped, err := registry.LoadSkipped(r.svc.Dir.Skipped())
	if err != nil || !strings.Contains(skipped.Reason, "newer format") || r.tasks() != 0 {
		t.Fatal(skipped, err)
	}
	if r.git(r.origin, "for-each-ref", "refs/fedor/") != before {
		t.Fatal("a record changed")
	}
}

func TestMinimumVersion(t *testing.T) {
	t.Parallel()
	r := newRig(t, doneWork)
	r.repoFile(".fedor/process.json", `{"minVersion":"1.1.0"}`)
	r.issue("go")
	r.svc.version = "1.0.0"
	for range 4 {
		r.tick()
	}
	skipped, err := registry.LoadSkipped(r.svc.Dir.Skipped())
	if err != nil || !strings.Contains(skipped.Reason, "needs Fedor 1.1.0") || r.tasks() != 0 {
		t.Fatal(skipped, err)
	}
	r.svc.version = "1.1.0"
	r.until("a claim", func() bool { return r.slot().Issue == 12 })
}
