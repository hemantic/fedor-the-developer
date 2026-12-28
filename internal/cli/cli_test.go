package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/loop"
	"github.com/hemantic/fedor-the-developer/internal/machine"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/internal/setup"
	"github.com/hemantic/fedor-the-developer/internal/slot"
	"github.com/hemantic/fedor-the-developer/internal/update"
)

// fedor runs one command. Both streams are in the returned text.
func (w *world) fedor(code int, args ...string) string {
	w.t.Helper()
	var out bytes.Buffer
	if got := RunWith(args, &out, &out, w.opt); got != code {
		w.t.Fatalf("fedor %v: code %d, want %d\n%s", args, got, code, out.String())
	}
	return out.String()
}

// answer runs a command with a person at the terminal.
func (w *world) answer(input string, code int, args ...string) string {
	w.t.Helper()
	w.opt.Terminal, w.opt.Stdin = true, strings.NewReader(input)
	defer func() { w.opt.Terminal, w.opt.Stdin = false, nil }()
	return w.fedor(code, args...)
}

func has(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Fatalf("no %q in\n%s", part, text)
		}
	}
}

// connected has one instance whose service runs.
func connected(t *testing.T) (*world, instance.Dir) {
	t.Helper()
	w := newWorld(t)
	w.fedor(ExitOK, "init", "--config", "minimal")
	list, err := instance.List(w.home)
	must(t, err)
	return w, instance.Dir{Home: w.home, Name: list[0].Name}
}

func TestHelpAndUsage(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for _, item := range []struct {
		args string
		code int
		want string
	}{
		{"", 0, "Commands:"},
		{"-h", 0, "Commands:"},
		{"--help init", 0, "--no-ci"},
		{"help", 0, "tune check"},
		{"help tune check", 0, "fedor tune check"},
		{"pause -h", 0, "--dry-run"},
		{"daemon", 0, "daemon run"},
		{"daemon --help", 0, "daemon run"},
		{"help help", 0, "[command]"},
		{"help statuss", 2, "closest known name is status"},
		{"help pause now", 2, "unexpected argument now"},
		{"puase", 2, "closest known name is pause"},
		{"pause --al", 2, "closest known name is --all"},
		{"pause --instance", 2, "--instance needs a value"},
		{"pause --instance=", 2, "needs a value"},
		{"pause --all=yes", 2, "takes no value"},
		{"init --config all", 2, "is one of ready"},
		{"init --ci --no-ci", 2, "do not go together"},
		{"pause --all --instance x", 2, "do not go together"},
		{"retry", 2, "one issue number"},
		{"retry x", 2, "one issue number"},
		{"retry 12", 2, "--reason"},
		{"why", 2, "one issue number"},
		{"pause -- x", 1, "fedor init"},
		{"status", 0, "No instance exists"},
	} {
		has(t, w.fedor(item.code, strings.Fields(item.args)...), item.want)
	}
}

func TestJSONIsOneObject(t *testing.T) {
	t.Parallel()
	w, _ := connected(t)
	for _, args := range []string{"--json", "status --json", "pause --json", "pause --bad --json", "nothing --json", "help pause --json", "remove --json", "tune check --json"} {
		var out, errs bytes.Buffer
		code := RunWith(strings.Fields(args), &out, &errs, w.opt)
		var result struct {
			OK      bool
			Changed []string
			Result  any
			Error   *struct{ Code int }
		}
		if err := json.Unmarshal(out.Bytes(), &result); err != nil || errs.Len() > 0 {
			t.Fatalf("%s: %v\n%s%s", args, err, out.String(), errs.String())
		}
		if result.OK != (code == 0) || result.Changed == nil || result.Result == nil || !result.OK && result.Error.Code != code {
			t.Fatalf("%s: %d %s", args, code, out.String())
		}
	}
}

func TestInitWithFlags(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	has(t, w.fedor(ExitUsage, "init"), "the offer is base")
	has(t, w.fedor(ExitOK, "init", "--config", "base", "--dry-run"), "Would do this", "create the labels go")
	has(t, w.fedor(ExitOK, "init", "--config", "refuse"), "refusal is recorded")
	if list, _ := instance.List(w.home); len(list) != 0 {
		t.Fatal(list)
	}
	has(t, w.fedor(ExitOK, "init", "--config", "base", "--no-ci"), "https://github.com/owner/example-app/pull/7", "Add your own rules to SDLC.md", "no tickets before that")
	has(t, w.fedor(ExitOK, "status"), "waits for the merge of pull request 7", "paused", "declined ci")
	made, err := instance.List(w.home)
	must(t, err)
	dir := instance.Dir{Home: w.home, Name: made[0].Name}
	saved, err := registry.LoadSetup(dir.Setup())
	must(t, err)
	saved.Merged = true
	must(t, registry.SaveSetup(dir.Setup(), saved))
	has(t, w.fedor(ExitOK, "status"), "setup is merged; claiming starts when", "paused")
	has(t, w.fedor(ExitOK, "init"), "already has the instance", "fedor tune --instance")

	w.remote = "git@github.com:owner/other.git"
	has(t, w.fedor(ExitOK, "init", "--config", "minimal"), "other dispatchers already run on this machine")

	w = newWorld(t)
	w.fail["gh auth"] = true
	has(t, w.fedor(ExitPerson, "init"), "gh is not logged in")
	w = newWorld(t)
	must(t, os.WriteFile(w.home.Root, nil, 0o644))
	has(t, w.fedor(ExitFail, "init", "--config", "refuse"), "fedor")
	w = newWorld(t)
	closed := filepath.Join(filepath.Dir(w.checkout), "closed")
	must(t, os.Mkdir(closed, 0o555))
	w.opt.Home = filepath.Join(closed, "fedor")
	has(t, w.fedor(ExitFail, "init", "--config", "refuse"), "permission denied")
	has(t, w.fedor(ExitFail, "init", "--config", "minimal"), "permission denied")
}

func TestInitAsksOnlyOpenQuestions(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.fail["codex login"] = false
	has(t, w.answer("q\n", ExitOK, "init"), "Which harness", "Cancelled")
	has(t, w.answer("1\nq\n", ExitOK, "init"), "does not describe its process yet", "1. base ", "It creates nothing before you confirm", "Cancelled")
	has(t, w.answer("1\n\n\n\nno\n", ExitOK, "init"), "Continue?", "Cancelled")
	if list, _ := instance.List(w.home); len(list) != 0 {
		t.Fatal(list)
	}
	has(t, w.answer("codex\n3\noff\nno\n", ExitOK, "init", "--config", "minimal"), "configuration minimal", "Cancelled")
	w.files["AGENTS.md"] = "x"
	w.labels = []string{"go"}
	w.withCI("test", "lint")
	has(t, w.answer("codex\n\n\n\nno\n", ExitOK, "init"), "warning: CI counts as passed when the job test passes")
	has(t, w.answer("both\ncodex\n\n3\noff\nyes\n", ExitOK, "init"), "Choose one of the answers", "Found in the repository: AGENTS.md, the workflow Tests, labels that fit (1).", "1. from-repository", "job test", "for all its repositories?", "/pull/7")
	has(t, w.answer("codex\n", ExitOK, "init", "--config", "minimal"), "already has")
	if got, err := machine.LoadSettings(w.home); err != nil || got.MaxSessions != 3 || got.Update.Auto {
		t.Fatal(got, err)
	}
	w = newWorld(t)
	has(t, w.answer("q\n", ExitOK, "init", "--config", "minimal"), "for all its repositories?", "Cancelled")
	has(t, w.answer("\nq\n", ExitOK, "init", "--config", "minimal"), "new releases of Fedor", "Cancelled")
	w.fedor(ExitUsage, "init", "--config", "minimal", "--machine-sessions", "0")
}

func TestInterruptedInitContinuesWithTune(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.fail["gh pr create"] = true
	has(t, w.fedor(ExitFail, "init", "--config", "base"), "refused", "Next: fedor tune --instance")
	has(t, w.fedor(ExitOK, "status"), "setup unfinished")
	w.fail["gh pr create"] = false
	has(t, w.fedor(ExitOK, "tune"), "/pull/7", "Merge the pull request")
}

func TestTune(t *testing.T) {
	t.Parallel()
	w, dir := connected(t)
	has(t, w.fedor(ExitOK, "tune", "--max-slots", "4"), "are written")
	has(t, w.fedor(ExitOK, "tune", "--max-slots", "5", "--dry-run"), "Would change")
	has(t, w.fedor(ExitUsage, "tune", "--max-slots", "many"), "above zero")
	has(t, w.answer("\nm1\n2\nui\nnone\n", ExitOK, "tune"), "are written")
	has(t, w.fedor(ExitOK, "status"), "0 of 2 places", "cursor-cli m1")
	has(t, w.answer("q\n", ExitOK, "tune"), "Cancelled")
	has(t, w.fedor(ExitUsage, "tune", "--instance", "none"), dir.Name)
	must(t, os.WriteFile(dir.Setup(), []byte("{"), 0o644))
	w.fedor(ExitFail, "tune")
}

func TestServiceCommands(t *testing.T) {
	t.Parallel()
	w, dir := connected(t)
	has(t, w.fedor(ExitOK, "pause"), "running, paused")
	has(t, w.fedor(ExitOK, "resume", "--dry-run"), "Would resume", "paused")
	has(t, w.fedor(ExitOK, "resume"), "running, claiming")
	has(t, w.fedor(ExitOK, "disable"), "stopped", "does not start at login")
	has(t, w.fedor(ExitFail, "resume"), "fedor start --instance "+dir.Name)
	has(t, w.fedor(ExitOK, "start"), "running", "does not start at login")
	has(t, w.fedor(ExitOK, "enable"), "starts at login")
	has(t, w.fedor(ExitOK, "stop"), "stopped")

	w.stuck = true
	has(t, w.fedor(ExitFail, "start"), "did not change its state")
	w.stuck = false
	delete(w.loaded, dir.Name)
	for _, item := range [][2]string{{"start", " bootstrap "}, {"enable", " enable "}} {
		w.fail[item[1]] = true
		has(t, w.fedor(ExitFail, item[0]), dir.Name+": ", "refused")
		w.fail[item[1]] = false
	}
	w.fedor(ExitOK, "start")
	w.fail["bootout"] = true
	for _, name := range []string{"stop", "disable"} {
		has(t, w.fedor(ExitFail, name), "refused")
	}
	must(t, os.WriteFile(dir.ServiceState(), []byte("{"), 0o644))
	w.fedor(ExitFail, "start")
	must(t, os.Remove(w.opt.Services.UnitPath(dir.Name)))
	for _, name := range []string{"start", "stop", "enable"} {
		has(t, w.fedor(ExitFail, name), "has no service")
	}
}

func TestAllInstances(t *testing.T) {
	t.Parallel()
	w, first := connected(t)
	w.remote = "git@github.com:owner/other.git"
	w.fedor(ExitOK, "init", "--config", "minimal")
	w.opt.Cwd = t.TempDir()
	has(t, w.fedor(ExitUsage, "pause"), "--instance", first.Name)
	has(t, w.fedor(ExitPerson, "pause", "--all"), "--yes")
	has(t, w.fedor(ExitOK, "pause", "--all", "--dry-run"), "Would pause")
	has(t, w.answer("no\n", ExitOK, "pause", "--all"), "Cancelled")
	if text := w.answer("yes\n", ExitOK, "pause", "--all"); strings.Count(text, "paused") != 2 {
		t.Fatal(text)
	}
	if text := w.fedor(ExitOK, "resume", "--all", "--yes"); strings.Count(text, "claiming") != 2 {
		t.Fatal(text)
	}
	has(t, w.answer("q\n", ExitOK, "pause"), "Which instance?", "Cancelled")
	has(t, w.answer("2\n", ExitOK, "pause"), "paused")
	has(t, w.fedor(ExitOK, "status", "--instance", first.Name), first.Name)
	w.fedor(ExitUsage, "status", "--instance", "none")

	must(t, os.WriteFile(first.InstanceJSON(), []byte("{"), 0o644))
	for _, args := range []string{"pause --all", "status", "pause"} {
		w.fedor(ExitFail, strings.Fields(args)...)
	}
}

func TestRemove(t *testing.T) {
	t.Parallel()
	w, dir := connected(t)
	must(t, registry.SaveSlots(dir.Slots(), registry.File{Slots: map[string]registry.Slot{"12": {Issue: 12, Phase: "implement"}}}))
	has(t, w.fedor(ExitFail, "remove"), "still has 1 tasks")
	must(t, os.WriteFile(dir.Slots(), []byte("{"), 0o644))
	w.fedor(ExitFail, "remove")
	must(t, os.Remove(dir.Slots()))
	has(t, w.fedor(ExitOK, "remove", "--dry-run"), "Would remove")
	has(t, w.fedor(ExitPerson, "remove"), "--yes")
	w.fail["bootout"] = true
	w.fedor(ExitFail, "remove", "--yes")
	w.fail["bootout"] = false
	unit := w.opt.Services.UnitPath(dir.Name)
	must(t, os.Remove(unit))
	has(t, w.fedor(ExitFail, "remove", "--yes"), "in the foreground")
	must(t, os.MkdirAll(filepath.Join(unit, "x"), 0o755))
	w.fedor(ExitFail, "remove", "--yes")
	must(t, os.RemoveAll(unit))
	places := filepath.Join(w.home.Machine(), "agents.lock")
	must(t, os.RemoveAll(places))
	must(t, os.MkdirAll(places, 0o755))
	has(t, w.fedor(ExitFail, "remove", "--yes"), "lock")
	must(t, os.Remove(places))
	aside := filepath.Join(w.home.Machine(), "removed")
	must(t, os.MkdirAll(w.home.Machine(), 0o755))
	must(t, os.WriteFile(aside, nil, 0o644))
	w.fedor(ExitFail, "remove", "--yes")
	must(t, os.Remove(aside))
	must(t, os.MkdirAll(filepath.Join(aside, dir.Name, "x"), 0o755))
	w.fedor(ExitFail, "remove", "--yes")
	must(t, os.RemoveAll(aside))
	has(t, w.fedor(ExitOK, "remove", "--yes"), "Its files are at "+aside)
	has(t, strings.Join(w.log, "\n"), "git worktree remove --force "+filepath.Join(dir.Worktrees(), "merge-queue"))
	if _, err := os.Stat(filepath.Join(aside, dir.Name, "instance.json")); err != nil {
		t.Fatal(err)
	}
	has(t, w.fedor(ExitFail, "remove"), "no instance exists")
}

func TestTasksInStatusAndWhy(t *testing.T) {
	t.Parallel()
	w, dir := connected(t)
	slots := registry.File{Slots: map[string]registry.Slot{}}
	waits := []retry.Wait{retry.WaitRunning, retry.WaitRetry, retry.WaitPerson, retry.WaitCI, retry.WaitBaseBroken, retry.WaitChat, retry.WaitLanding, "other"}
	for i, wait := range waits {
		slots.Slots[registry.Key(i+1)] = registry.Slot{Issue: i + 1, Phase: "implement", Wait: wait}
	}
	slots.Slots["9"] = registry.Slot{Issue: 9, Phase: "review", Wait: retry.WaitPerson, PR: 30, Reason: "ready\nfor review"}
	must(t, registry.SaveSlots(dir.Slots(), slots))
	must(t, registry.SaveHeartbeat(dir.Heartbeat(), registry.Heartbeat{At: time.Now(), Error: "labels are missing"}))
	must(t, os.WriteFile(dir.BranchRules(), []byte(`{"baseBranch":"main","rules":[{"name":"approvals","state":"absent"}]}`), 0o644))
	w.answers["api user"] = "operator\n"
	w.answers["rate_limit"] = `{"resources":{"core":{"limit":5000,"remaining":12,"reset":4000000000},"graphql":{"limit":5000,"remaining":4000,"reset":4000000000}}}`
	has(t, w.fedor(ExitOK, "status"), "problem: labels are missing", "branch main has no rule for approvals", "GitHub budget of operator, rest: 12 of 5000", "#1 implement: the agent works", "waits for the next try",
		"#3 implement: waits for a person", "waits for CI", "base branch passes", "a chat holds it", "waits for the merge", "#8 implement: other", "#9 review: the pull request waits for a person, pull request 30")
	has(t, w.fedor(ExitOK, "why", "9"), "ready\n    for review")
	has(t, w.fedor(ExitFail, "why", "77"), "no task for issue 77")
	w.fail["rate_limit"] = true
	must(t, os.WriteFile(dir.Claiming(), []byte("{"), 0o644))
	// The last known budget stays visible.
	has(t, w.fedor(ExitOK, "status"), "12 of 5000", "problem: ")
}

func TestRetry(t *testing.T) {
	t.Parallel()
	w, dir := connected(t)
	args := []string{"retry", "#12", "--reason", "The runner is back"}
	has(t, w.fedor(ExitOK, append(args, "--dry-run")...), "Would reset")
	has(t, w.fedor(ExitOK, args...), "next heartbeat")
	w.fedor(ExitOK, "stop")
	has(t, w.fedor(ExitOK, args...), "continues after it starts")
	tasks, err := retry.Load(dir.Retries())
	if err != nil || !tasks.Tasks["12"].Resume {
		t.Fatalf("%+v %v", tasks, err)
	}
	must(t, os.WriteFile(dir.Retries(), []byte("{"), 0o644))
	w.fedor(ExitFail, args...)
	must(t, os.Remove(dir.StateLock()))
	must(t, os.Mkdir(dir.StateLock(), 0o755))
	w.fedor(ExitFail, args...)
}

func TestHandoffAndRelease(t *testing.T) {
	t.Parallel()
	w, dir := connected(t)
	worktree := filepath.Join(dir.Worktrees(), "12-fix")
	must(t, os.MkdirAll(filepath.Join(worktree, ".dispatch"), 0o755))
	must(t, registry.SaveSlots(dir.Slots(), registry.File{Slots: map[string]registry.Slot{"12": {Issue: 12, Phase: "implement", Worktree: worktree, Owner: slot.OwnerHarness}}}))
	w.fedor(ExitFail, "handoff")
	w.opt.Cwd = worktree
	has(t, w.fedor(ExitOK, "handoff", "--dry-run", "--instance", dir.Name), "Would handoff")
	has(t, w.fedor(ExitOK, "handoff", "--instance", dir.Name), "in this chat now")
	has(t, w.fedor(ExitOK, "release", "--instance", dir.Name), "back with the agent")
}

func TestCommandsNeedAnInstance(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for _, args := range []string{"tune", "remove", "retry 12 --reason x", "why 12", "handoff", "daemon run", "pause", "status --instance x"} {
		has(t, w.fedor(ExitFail, strings.Fields(args)...), "no instance exists")
	}
	has(t, w.fedor(ExitOK, "pause", "--all"), "")
	has(t, w.fedor(ExitFail, "tune", "check"), "required item is missing")
}

func TestTuneCheckPasses(t *testing.T) {
	t.Parallel()
	w, _ := connected(t)
	has(t, w.fedor(ExitOK, "tune", "check"), "required items passed")
}

func TestDaemonRun(t *testing.T) {
	w, dir := connected(t)
	old := runLoop
	t.Cleanup(func() { runLoop = old })
	var result error
	runLoop = func(_ context.Context, svc *loop.Service) error {
		if svc.Record.Name != dir.Name {
			t.Fatal(svc.Record.Name)
		}
		return result
	}
	has(t, w.fedor(ExitOK, "daemon", "run"), "dispatcher loop running for "+dir.Name, "ended")
	result = &setup.Stop{Reason: setup.ReasonFailed, Message: "the lock is held"}
	has(t, w.fedor(ExitFail, "daemon", "run"), "the lock is held")
	result = nil
	oldCollectors := runCollectors
	t.Cleanup(func() { runCollectors = oldCollectors })
	runCollectors = runLoop
	has(t, w.fedor(ExitOK, "daemon", "run", "--collectors"), "collectors loop running for "+dir.Name)
	runCollectors = oldCollectors
	must(t, os.Mkdir(dir.IngressLock(), 0o755))
	w.fedor(ExitFail, "daemon", "run", "--collectors")
	runLoop = old
	must(t, os.Remove(dir.Lock()))
	must(t, os.Mkdir(dir.Lock(), 0o755))
	w.fedor(ExitFail, "daemon", "run")
	rec, _, err := instance.Load(w.home, dir.Name)
	must(t, err)
	rec.Repository = "example-app"
	must(t, durable.WriteJSON(dir.InstanceJSON(), rec))
	has(t, w.fedor(ExitFail, "daemon", "run"), "owner/name")
}

func TestProcessDefaults(t *testing.T) {
	root, home, wd, program := defaultRoot, userHome, getwd, executable
	restore := func() { defaultRoot, userHome, getwd, executable = root, home, wd, program }
	t.Cleanup(restore)
	dir := t.TempDir()
	broken := func() (string, error) { return "", os.ErrPermission }
	for _, breakIt := range []func(){func() { defaultRoot = broken }, func() { getwd = broken }, func() { userHome = broken }, func() { executable = broken }} {
		restore()
		defaultRoot = func() (string, error) { return dir, nil }
		breakIt()
		if code := RunWith([]string{"why", "12"}, io.Discard, io.Discard, Options{}); code != ExitFail {
			t.Fatal(code)
		}
		for _, entry := range [][]string{{installEntry}, {update.Entry, update.ModeAbout}} {
			if code := RunWith(entry, io.Discard, io.Discard, Options{}); code != ExitFail {
				t.Fatal(entry, code)
			}
		}
	}
	restore()
	defaultRoot = func() (string, error) { return dir, nil }
	var out bytes.Buffer
	if code := Run([]string{"why", "12"}, &out, &out); code != ExitFail || !strings.Contains(out.String(), "no instance") {
		t.Fatal(code, out.String())
	}
}

func TestTerminal(t *testing.T) {
	t.Parallel()
	null, err := os.Open(os.DevNull)
	must(t, err)
	defer func() { _ = null.Close() }()
	file, err := os.Create(filepath.Join(t.TempDir(), "file"))
	must(t, err)
	if isTerminal(null) || isTerminal(file) {
		t.Fatal("nobody can answer there")
	}
	must(t, file.Close())
	if isTerminal(file) {
		t.Fatal("closed file")
	}
}

func TestReadyPlanNamesItsOwnCI(t *testing.T) {
	t.Parallel()
	has(t, planText(false, setup.Offer{}, setup.Plan{Config: setup.ConfigReady, CI: true}), "CI that .fedor/process.json names")
}

func TestTuneUndo(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	has(t, w.fedor(ExitOK, "init", "--config", "minimal"), "is ready")
	has(t, w.fedor(ExitOK, "tune", "--undo"), "no change to take back")
	has(t, w.fedor(ExitOK, "tune", "--max-slots", "2"), "are written")
	has(t, w.fedor(ExitUsage, "tune", "--undo", "--max-slots", "3"), "--undo goes without --max-slots")
	has(t, w.fedor(ExitOK, "tune", "--undo", "--dry-run"), "Would take back maxSlots", "made by person")
	has(t, w.fedor(ExitOK, "status"), "of 2 places")
	made, err := instance.List(w.home)
	must(t, err)
	dir := instance.Dir{Home: w.home, Name: made[0].Name}
	must(t, registry.SaveHeal(dir.Heal(), registry.HealFile{Result: "changed model"}))
	must(t, os.WriteFile(dir.Recovery(), []byte(`{"pid":1,"result":"continued #12"}`), 0o644))
	has(t, w.fedor(ExitOK, "status"), "last self-heal: changed model", "recovery of stopped tasks: runs now")
	has(t, w.fedor(ExitOK, "tune", "--undo"), "Took back maxSlots")
	has(t, w.fedor(ExitOK, "status"), "of 5 places")
	has(t, w.fedor(ExitOK, "tune", "--max-slots", "2"), "are written")
	must(t, os.Remove(dir.Notes()))
	must(t, os.MkdirAll(filepath.Join(dir.Notes(), "x"), 0o755))
	has(t, w.fedor(ExitFail, "tune", "--undo"), "copy settings")
}

func TestLand(t *testing.T) {
	t.Parallel()
	w, dir := connected(t)
	must(t, registry.SaveSlots(dir.Slots(), registry.File{Slots: map[string]registry.Slot{"12": {Issue: 12, PR: 30, Phase: "review"}, "13": {Issue: 13}}}))
	w.fedor(ExitUsage, "land")
	has(t, w.fedor(ExitFail, "land", "5"), "5 is not a task")
	has(t, w.fedor(ExitFail, "land", "12"), "CI is off in this repository")
	policy, err := registry.LoadPolicy(dir.Policy())
	must(t, err)
	policy.Active.ID = "a"
	policy.Process.CI.Enabled = true
	policy.Process.Labels.Land = "land"
	must(t, registry.SavePolicy(dir.Policy(), policy))
	has(t, w.fedor(ExitOK, "land", "12", "--dry-run"), "Would ask to merge issue 12")
	has(t, w.fedor(ExitOK, "land", "30"), "Issue 12 merges when")
	land := func() bool {
		slots, err := registry.LoadSlots(dir.Slots())
		must(t, err)
		return slots.Slots["12"].Land
	}
	if !land() {
		t.Fatal("no request")
	}
	has(t, w.fedor(ExitOK, "land", "12", "--cancel", "--dry-run"), "Would take back")
	w.fail["labels/land"] = true
	w.fedor(ExitFail, "land", "12", "--cancel")
	if !land() {
		t.Fatal("the label would ask again")
	}
	w.fail["labels/land"] = false
	w.fedor(ExitOK, "stop")
	has(t, w.fedor(ExitOK, "land", "12", "--cancel"), "is taken back", "does not run")
	w.fedor(ExitOK, "land", "13", "--cancel")
	if land() || !strings.Contains(strings.Join(w.log, "\n"), "issues/30/labels/land -X DELETE") {
		t.Fatal("the request is still there")
	}
}

func TestLandThatCannotGoOn(t *testing.T) {
	t.Parallel()
	w, dir := connected(t)
	must(t, registry.SaveSlots(dir.Slots(), registry.File{Slots: map[string]registry.Slot{"12": {Issue: 12}}}))
	args := []string{"land", "12", "--cancel"}
	w.answers["gh api repos/owner/example-app"] = `{"permissions":{"push":false}}`
	has(t, w.fedor(ExitFail, args...), "no write access")
	w.fail["gh api repos/owner/example-app"] = true
	w.fedor(ExitFail, args...)
	w.fail["gh api repos/owner/example-app"] = false
	w.answers["gh api repos/owner/example-app"] = `{"permissions":{"push":true}}`
	_ = os.Remove(dir.StateLock())
	must(t, os.Mkdir(dir.StateLock(), 0o755))
	w.fedor(ExitFail, args...)
	for _, path := range []string{dir.Policy(), dir.ServiceJSON(), dir.Slots()} {
		must(t, os.WriteFile(path, []byte("{"), 0o644))
		w.fedor(ExitFail, args...)
	}
	w.opt.Cwd = t.TempDir()
	has(t, w.fedor(ExitUsage, "land", "12"), "the instances are")
}
