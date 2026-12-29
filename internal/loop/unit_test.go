package loop

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/diagnose"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/github"
	"github.com/hemantic/fedor-the-developer/internal/harness"
	"github.com/hemantic/fedor-the-developer/internal/home"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/proc"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/internal/safety"
	"github.com/hemantic/fedor-the-developer/internal/sdlc"
	"github.com/hemantic/fedor-the-developer/internal/slot"
)

var bg = context.Background()

// script answers a call by the first needle found in it. An answer that starts
// with "!" is a refusal. Everything else succeeds with no output.
type script [][2]string

func (s script) LookPath(name string) (string, error) { return name, nil }

func (s script) Run(_ context.Context, _, name string, args ...string) (proc.Result, error) {
	call := name + " " + strings.Join(args, " ")
	for _, item := range s {
		if !strings.Contains(call, item[0]) {
			continue
		}
		if text, refused := strings.CutPrefix(item[1], "!"); refused {
			return proc.Result{Stderr: text}, ferr.New(ferr.KindProcess, "refused: "+text)
		}
		return proc.Result{Stdout: item[1]}, nil
	}
	return proc.Result{}, nil
}

// bare is a service without a repository behind it, for one function at a time.
func bare(t *testing.T, answers ...[2]string) (*Service, stepInput, registry.Slot) {
	t.Helper()
	paths := home.New(filepath.Join(t.TempDir(), "home"))
	dir, err := instance.Create(paths, instance.Record{Name: "example-app-abc123", Repository: "owner/example-app", Checkout: t.TempDir()})
	noError(t, err)
	svc, err := Open(paths, dir.Name, "", script(answers))
	noError(t, err)
	t.Cleanup(svc.jobs.wait.Wait)
	layers, err := config.Load(config.Source{Instance: dir})
	noError(t, err)
	layers.Process.CI = config.CI{Enabled: true, Workflow: "Tests", Job: "check"}
	retries, err := retry.Load(dir.Retries())
	noError(t, err)
	in := stepInput{layers: layers, client: svc.gh(layers), githubOK: true, retries: &retries}
	worktree := filepath.Join(dir.Worktrees(), branch12)
	noError(t, os.MkdirAll(worktree, 0o755))
	item := registry.Slot{Issue: 12, Attempt: 1, Phase: phaseImplement, Owner: slot.OwnerHarness, Wait: retry.WaitRunning, Slug: "fix-login", Branch: branch12, Worktree: worktree, PR: 30, HeadSHA: "head", Provisioned: true}
	return svc, in, item
}

func noError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (s *Service) logged(t *testing.T, want string) {
	t.Helper()
	if text := read(filepath.Join(s.Dir.Logs(), "dispatcher.log")); !strings.Contains(text, want) {
		t.Fatalf("no %q in the log:\n%s", want, text)
	}
}

// inTheWay puts a directory where a file has to be written.
func inTheWay(t *testing.T, path string) {
	t.Helper()
	noError(t, os.RemoveAll(path))
	noError(t, os.MkdirAll(filepath.Join(path, "x"), 0o755))
}

func TestOpenErrors(t *testing.T) {
	t.Parallel()
	paths := home.New(t.TempDir())
	if _, err := Open(paths, "none", "", script{}); err == nil {
		t.Fatal("no instance")
	}
	dir, err := instance.Create(paths, instance.Record{Name: "example-app-abc123", Repository: "example-app"})
	noError(t, err)
	if _, err := Open(paths, dir.Name, "", script{}); err == nil {
		t.Fatal("no owner")
	}
}

func TestTickNamesUnreadableState(t *testing.T) {
	t.Parallel()
	for name, path := range map[string]func(instance.Dir) string{
		"policy": instance.Dir.Policy, "slots": instance.Dir.Slots, "retries": instance.Dir.Retries, "queue": instance.Dir.Queue,
		"settings": instance.Dir.ServiceJSON, "lock": instance.Dir.StateLock,
	} {
		svc, _, _ := bare(t)
		inTheWay(t, path(svc.Dir))
		if err := svc.Tick(bg); err == nil {
			t.Fatal(name)
		}
	}
	svc, _, _ := bare(t, [2]string{"show origin/main:.fedor/project.json", "{"}, [2]string{"gh api repos/owner/example-app", `{"default_branch":"main"}`})
	if err := svc.Tick(bg); err == nil {
		t.Fatal("broken project.json")
	}
}

// One write in the way ends the tick with its name.
func TestTickNamesUnwritableState(t *testing.T) {
	t.Parallel()
	pair := script{{"show origin/", "!missing"}, {"rules", "[]"}, {"gh api repos/owner/example-app/labels", "[]"}, {"issues?state=open", "[]"}, {"gh api repos/owner/example-app", `{"default_branch":"main"}`}, {"pr list", "[]"}}
	for name, blocked := range map[string]func(instance.Dir) string{
		"live-process": instance.Dir.LiveProcess, "slots.json": instance.Dir.Slots, "retries.json": instance.Dir.Retries, "sdlc-policy.json": instance.Dir.Policy, "claiming.json": instance.Dir.Claiming,
	} {
		svc, _, item := bare(t, pair...)
		svc.Record.Declined = []string{instance.DeclinedLabels}
		if name == "live-process" {
			put(t, svc.Dir.LiveProcess(), "")
		}
		if name == "retries.json" {
			noError(t, registry.SaveSlots(svc.Dir.Slots(), registry.File{Slots: map[string]registry.Slot{"12": item}}))
		}
		svc.Runner = blocker{pair, func(call string) {
			if name != "live-process" && (strings.Contains(call, "issues?state=open") || strings.Contains(call, "issue comment")) {
				inTheWay(t, blocked(svc.Dir))
			}
		}}
		if name == "claiming.json" {
			inTheWay(t, svc.Dir.Claiming())
		}
		if err := svc.Tick(bg); err == nil {
			t.Fatal(name)
		}
	}
}

// blocker changes the disk in the middle of a tick.
type blocker struct {
	script
	before func(call string)
}

func (b blocker) Run(ctx context.Context, dir, name string, args ...string) (proc.Result, error) {
	b.before(strings.Join(args, " "))
	return b.script.Run(ctx, dir, name, args...)
}

func TestRunHoldsTheLockUntilTheEnd(t *testing.T) {
	t.Parallel()
	svc, _, _ := bare(t, [2]string{"gh api", "!down"})
	put(t, svc.Dir.ServiceJSON(), `{"tickIntervalMs":5}`)
	inTheWay(t, svc.Dir.Slots())
	ctx, cancel := context.WithCancel(bg)
	ended := make(chan error)
	go func() { ended <- svc.Run(ctx) }()
	beats := 0
	var last time.Time
	for ; beats < 5; time.Sleep(time.Millisecond) {
		beat, _ := registry.LoadHeartbeat(svc.Dir.Heartbeat())
		if beat.At.After(last) && beat.Error != "" {
			last = beat.At
			beats++
			if beats == 1 {
				svc.wakeUp()
				svc.wakeUp()
			}
		}
	}
	cancel()
	noError(t, <-ended)
	inTheWay(t, svc.Dir.Lock())
	if err := svc.Run(bg); err == nil {
		t.Fatal("no lock")
	}
	put(t, svc.Dir.ServiceJSON(), "{")
	if svc.interval(func(service config.Service) int { return service.TickIntervalMs }) != time.Minute {
		t.Fatal("broken settings use one minute")
	}
}

func TestFinishSetupTurnsClaimingOn(t *testing.T) {
	t.Parallel()
	pull := func(number int, state string) string {
		return fmt.Sprintf(`[{"number":%d,"headRefName":"fedor-setup-example-app-abc123","state":%q}]`, number, state)
	}
	for answer, want := range map[string]bool{"!down": true, pull(7, "OPEN"): true, pull(6, "MERGED"): true, pull(7, "MERGED"): false} {
		svc, in, _ := bare(t, [2]string{"pr list", answer})
		noError(t, registry.SaveSetup(svc.Dir.Setup(), registry.Setup{Config: "base", PR: 7}))
		noError(t, registry.SaveClaiming(svc.Dir.Claiming(), registry.Claiming{Paused: true, Setup: true}))
		svc.finishSetup(bg, in)
		if claiming, _ := registry.LoadClaiming(svc.Dir.Claiming()); !claiming.Paused {
			t.Fatal("the merged process is not active yet")
		}
		in.policy.Validation = sdlc.StatusPending
		in.baseRead = true
		svc.finishSetup(bg, in)
		in.policy.Validation = sdlc.StatusValid
		if saved, _ := registry.LoadSetup(svc.Dir.Setup()); saved.Merged && saved.Done {
			t.Fatal("claiming started during the comparison")
		}
		svc.finishSetup(bg, in)
		claiming, err := registry.LoadClaiming(svc.Dir.Claiming())
		noError(t, err)
		if claiming.Paused != want {
			t.Fatalf("%s: %+v", answer, claiming)
		}
	}
}

func TestHeartbeatNamesTheProblem(t *testing.T) {
	t.Parallel()
	svc, in, _ := bare(t)
	active := registry.PolicyFile{Active: sdlc.Version{ID: "a"}}
	mismatch := active
	mismatch.Mismatch = "CI is on in one place"
	halted := in
	halted.halt = sdlc.Halt{Halted: true, Missing: []string{"go"}}
	noError(t, svc.saveBeat(in, mismatch, false))
	want := func(text string) {
		t.Helper()
		beat, err := registry.LoadHeartbeat(svc.Dir.Heartbeat())
		noError(t, err)
		if !strings.Contains(beat.Error, text) || text == "" && beat.Error != "" {
			t.Fatalf("%q, want %q", beat.Error, text)
		}
	}
	want("CI is on")
	noError(t, svc.saveBeat(halted, active, false))
	want("missing labels: go")
	noError(t, svc.saveBeat(in, active, true))
	want("merge queue was damaged")
	noError(t, svc.saveBeat(in, active, false))
	want("")
}

func TestLogNeedsAPlace(t *testing.T) {
	t.Parallel()
	svc, _, _ := bare(t)
	inTheWay(t, filepath.Join(svc.Dir.Logs(), "dispatcher.log"))
	svc.writeLog("lost")
}

func TestPolicyKeepsTheLastMatchedPair(t *testing.T) {
	t.Parallel()
	active := registry.PolicyFile{Active: sdlc.Version{ID: "old", SDLC: "old"}, Process: config.Process{BaseBranch: "main"}, Reported: true}
	for process, want := range map[string]string{"{": "process.json is invalid", `{"baseBranch":"develop"}`: "develop"} {
		svc, in, _ := bare(t, [2]string{"origin/main:SDLC.md", "# Ours"}, [2]string{"process.json", process}, [2]string{"fetch", "!no branch"})
		layers, policy, err := svc.refreshPolicy(bg, in.layers, active)
		noError(t, err)
		if layers.SDLC != "old" || policy.Reported || !strings.Contains(policy.Mismatch, want) {
			t.Fatalf("%s: %+v", process, policy)
		}
		if policy = svc.finishMismatch(bg, stepInput{layers: layers}, policy); !policy.Reported {
			t.Fatal("not reported")
		}
		svc.logged(t, want)
	}
	svc, in, _ := bare(t, [2]string{"rev-parse", "!no branch"})
	if layers, _, err := svc.refreshPolicy(bg, in.layers, active); err != nil || layers.SDLC != "old" {
		t.Fatal(err)
	}
	if applyActive(in.layers, registry.PolicyFile{}).SDLC != in.layers.SDLC || processFor(active, "gone", in.layers.Process).BaseBranch != in.layers.Process.BaseBranch {
		t.Fatal("no active pair")
	}
}

func TestPairOnAnotherBaseBranch(t *testing.T) {
	t.Parallel()
	svc, _, _ := bare(t, [2]string{"origin/develop:SDLC.md", "on develop"}, [2]string{"SDLC.md", "on main"}, [2]string{"process.json", `{"baseBranch":"develop"}`})
	if text, _, ok := svc.readProcessPair(bg, "main"); !ok || text != "on develop" {
		t.Fatal(text)
	}
}

func TestMismatchNotice(t *testing.T) {
	t.Parallel()
	for want, in := range map[string][2]string{"a b": {"a b", "b"}, "a": {"a", ""}, "b": {"", "b"}, "a (b)": {"a", "b"}} {
		if got := mismatchNotice(in[0], in[1]); got != want {
			t.Fatal(got)
		}
	}
}

func TestUnusedSnapshotsAreReleased(t *testing.T) {
	t.Parallel()
	policy := registry.PolicyFile{Active: sdlc.Version{ID: "a"}, Snapshots: map[string]sdlc.Version{"a": {}, "b": {}, "c": {}}, Processes: map[string]config.Process{"c": {}}}
	policy = releaseSnapshots(policy, registry.File{Slots: map[string]registry.Slot{"12": {Policy: "b"}}})
	if len(policy.Snapshots) != 2 || len(policy.Processes) != 0 {
		t.Fatalf("%+v", policy)
	}
}

func TestComparisonThatCannotStart(t *testing.T) {
	t.Parallel()
	svc, in, _ := bare(t)
	put(t, svc.compareDir(), "")
	svc.startCompare(in.layers, "d", "a", "{}")
	svc.logged(t, "live process")
	noError(t, os.Remove(svc.compareDir()))
	put(t, svc.Dir.HarnessJSON(), "")
	in.layers.Harness.Command = "/missing/harness"
	svc.startCompare(in.layers, "d", "a", "{}")
	if svc.compareTry != 0 || !svc.launchesPaused() {
		t.Fatal("launches pause when the harness does not start")
	}
	svc.startCompare(in.layers, "d", "a", "{}")
	if text, err := readOptional(filepath.Join(svc.Dir.Root(), "none")); err != nil || text != "" {
		t.Fatal("a missing file is empty")
	}
	svc.Runner = script{{"gh api", "!down"}}
	svc.refreshRules(bg, in.layers, "new")
	if _, err := os.Stat(svc.Dir.BranchRules()); err == nil {
		t.Fatal("unread rules were saved")
	}
	inTheWay(t, svc.Dir.BranchRules())
	svc.Runner = script{{"gh api", "{}"}}
	svc.refreshRules(bg, in.layers, "new")
	svc.logged(t, "branch-rules.json")
}

func TestClaimingThatCannotGoOn(t *testing.T) {
	t.Parallel()
	ready := func(answers ...[2]string) (*Service, stepInput, *registry.File) {
		svc, in, _ := bare(t, answers...)
		in.policy.Active.ID = "a"
		return svc, in, &registry.File{Slots: map[string]registry.Slot{}, Attempts: map[string]int{}, StartSeen: map[string]int{}}
	}
	issues := [2]string{"issues?state=open", `[{"number":12,"title":"Fix login","labels":[{"name":"go"}],"state":"OPEN"}]`}
	labeled := [2]string{"issues/12/events", `[{"event":"labeled","actor":{"login":"writer"},"label":{"name":"go"}}]`}
	writer := [2]string{"permission", `{"permission":"write"}`}

	svc, in, slots := ready([2]string{"issues?state=open", "!down"})
	noError(t, svc.claimReady(bg, in, slots))
	svc.logged(t, "issues were not read")
	in.layers.Service.InstructionsFile = svc.Dir.Root()
	noError(t, svc.claimReady(bg, in, slots))
	svc.logged(t, "instructions cannot be read")
	if _, err := svc.sessionPrompt(bg, in.layers, registry.Slot{}, registry.Session{}, false); err == nil {
		t.Fatal("no instructions")
	}
	put(t, svc.Dir.Claiming(), "{")
	if err := svc.claimReady(bg, in, slots); err == nil {
		t.Fatal("unreadable claiming")
	}
	for name, answer := range map[string][2]string{
		"events": {"issues/12/events", "!down"}, "comments": {"issues/12/comments", "!down"}, "pulls": {"pr list", "!down"},
	} {
		svc, in, slots := ready(answer, issues, labeled, writer, [2]string{"comments", "[]"}, [2]string{"pr list", "[]"}, [2]string{"graphql", "{}"})
		noError(t, svc.claimReady(bg, in, slots))
		if len(slots.Slots) != 0 {
			t.Fatal(name)
		}
	}
	// The next look finds the issue again when the slot was not saved.
	svc, in, slots = ready(issues, labeled, writer, [2]string{"comments", "[]"}, [2]string{"pr list", "[]"}, [2]string{"graphql", "{}"})
	noError(t, svc.pool(in.layers).Settle(false))
	inTheWay(t, svc.Dir.Slots())
	noError(t, svc.claimReady(bg, in, slots))
	svc.jobs.wait.Wait()
	svc.logged(t, "slots.json")
}

func TestStartCommandNeedsAnAnswerFromGitHub(t *testing.T) {
	t.Parallel()
	comments := [2]string{"issues/12/comments", `[{"id":1,"body":"/go","user":{"login":"writer"}}]`}
	for _, answers := range [][][2]string{{{"issues/12/comments", "!down"}}, {comments, {"permission", "!down"}}} {
		svc, in, _ := bare(t, answers...)
		in.layers.Process.StartCommand = "/go"
		if _, ready := svc.readyToClaim(bg, in, github.Issue{Number: 12}, 0); ready || len(svc.scanned) != 0 {
			t.Fatal("an unknown answer starts nothing and is asked again")
		}
	}
	svc, in, _ := bare(t)
	if _, ready := svc.readyToClaim(bg, in, github.Issue{Number: 12, Labels: []string{in.layers.Process.Labels.Claimed}}, 0); ready {
		t.Fatal("somebody else claimed it")
	}
	if svc.writer(bg, in, "") != safety.VerdictWait || ttl(config.Layers{}) != time.Minute {
		t.Fatal("no author")
	}
}

func TestFirstAttemptAfterAnEndedPull(t *testing.T) {
	t.Parallel()
	svc, in, item := bare(t, [2]string{"ls-remote", "!down"}, [2]string{"pr list", `[{"number":3,"headRefName":"12-fix-login","state":"CLOSED"}]`})
	item, err := svc.nameAttempt(bg, in, item)
	if err != nil || item.Attempt != 2 || item.Branch != branch12+"-2" {
		t.Fatalf("%+v %v", item, err)
	}
}

func TestCIThatCannotBeRead(t *testing.T) {
	t.Parallel()
	run := `[{"databaseId":3,"headSha":"head","status":"completed","conclusion":%q}]`
	failed := [2]string{"--commit head", fmt.Sprintf(run, "failure")}
	jobs := [2]string{"run view 3", `{"jobs":[{"name":"check","conclusion":"failure"}]}`}
	for name, answers := range map[string][][2]string{
		"runs":        {{"run list", "!down"}},
		"jobs":        {failed, {"run view", "!down"}},
		"base runs":   {failed, jobs, {"--commit base", "!down"}},
		"base jobs":   {failed, jobs, {"--commit base", `[{"databaseId":2,"status":"in_progress"},{"databaseId":4,"status":"completed","conclusion":"failure"}]`}, {"run view 4", "!down"}},
		"base commit": {failed, jobs, {"merge-base", "!down"}},
	} {
		svc, in, item := bare(t, answers...)
		if name != "base commit" {
			item.BaseSHA = "base"
		}
		if view := svc.observeCI(bg, in, item, "head"); view.diagnosis != diagnose.DiagnosisUnknown {
			t.Fatalf("%s: %+v", name, view)
		}
		if after := svc.watchCI(bg, in, item); after.Wait != item.Wait {
			t.Fatal(name)
		}
		svc.watchBase(bg, in, item)
	}
	svc, in, item := bare(t, [2]string{"run list", fmt.Sprintf(run, "startup_failure")})
	item.BaseSHA = "base"
	if view := svc.observeCI(bg, in, item, "head"); !view.run.InfraEvidence {
		t.Fatalf("%+v", view)
	}
	in.githubOK = false
	if svc.observeCI(bg, in, item, "head").diagnosis != diagnose.DiagnosisUnknown || svc.watchBase(bg, in, item).Wait != item.Wait {
		t.Fatal("GitHub is down")
	}
	in.githubOK = true
	svc.Runner = script{{"run list", "!down"}}
	in.client = svc.gh(in.layers)
	if svc.watchBase(bg, in, item).Wait != item.Wait {
		t.Fatal("unknown runs")
	}
	svc.Runner = script{{"run list", `[{"databaseId":3,"status":"in_progress"}]`}}
	in.client = svc.gh(in.layers)
	if svc.watchBase(bg, in, item).Wait != item.Wait {
		t.Fatal("the base run has not ended")
	}
	if short("abc") != "abc" {
		t.Fatal("short")
	}
}

func TestCIWithoutLogsAndRerun(t *testing.T) {
	t.Parallel()
	svc, in, item := bare(t, [2]string{"--log-failed", "!gone"}, [2]string{"workflow run", "!no trigger"}, [2]string{"push", "!no push"}, [2]string{"fetch", "!no fetch"}, [2]string{"run list --repo owner/example-app --branch", `[{"databaseId":1,"status":"in_progress"},{"databaseId":3,"status":"completed","conclusion":"success"}]`}, [2]string{"run view", `{"jobs":[]}`})
	if text := svc.ciEvidence(bg, in, diagnose.Run{RunID: 3}); !strings.Contains(text, "gh run view 3 --log-failed") {
		t.Fatal(text)
	}
	if after := svc.retriggerCI(bg, in, item); after.Wait != retry.WaitCI {
		t.Fatal("the next look counts")
	}
	svc.logged(t, "CI was not started again")
	item.Wait = retry.WaitBaseBroken
	if after := svc.watchBase(bg, in, item); after.Wait != retry.WaitBaseBroken {
		t.Fatal("the update was not pushed")
	}
	svc.logged(t, "updated branch was not pushed")
	in.layers.Process.CI.Enabled = false
	if !strings.Contains(svc.watchCI(bg, in, item).Phase, phaseReview) {
		t.Fatal("CI was turned off")
	}
	in.layers.Process.CI.Enabled, in.halt.Halted = true, true
	svc.Runner = script{{"run list", `[{"databaseId":3,"headSha":"head","status":"completed","conclusion":"success"}]`}, {"run view", `{"jobs":[]}`}}
	in.client = svc.gh(in.layers)
	if svc.watchCI(bg, in, item).Phase == phaseReview {
		t.Fatal("no label can be set while labels are missing")
	}
	if svc.watchBase(bg, in, item).Wait != retry.WaitCI {
		t.Fatal("the base branch passes")
	}
}

func TestClosedTaskIsKeptUntilItIsSaved(t *testing.T) {
	t.Parallel()
	svc, in, item := bare(t, [2]string{"pr list", "!down"})
	item.Closed = true
	if after := svc.finishClosed(bg, in, item); after.Phase == "" || !strings.Contains(after.Reason, "refused") {
		t.Fatalf("%+v", after)
	}
	in.githubOK = false
	if after := svc.finishClosed(bg, in, item); after.Phase == "" || !strings.Contains(after.Reason, "unreachable") {
		t.Fatalf("%+v", after)
	}
	noError(t, os.RemoveAll(item.Worktree))
	if after := svc.finishClosed(bg, in, item); after.Phase == "" {
		t.Fatal("GitHub is down")
	}
	in.githubOK = true
	svc.Runner = script{{"issue edit", "!down"}}
	in.client = svc.gh(in.layers)
	if after := svc.finishClosed(bg, in, item); after.Phase == "" {
		t.Fatal("the labels are still there")
	}
}

func TestChatNoticeNeedsEvidence(t *testing.T) {
	t.Parallel()
	open := [2]string{"pr list", `[{"number":30,"headRefName":"12-fix-login","headRefOid":"head","state":"OPEN"}]`}
	run := func(conclusion string) [2]string {
		return [2]string{"run list", fmt.Sprintf(`[{"databaseId":3,"headSha":"head","status":"completed","conclusion":%q}]`, conclusion)}
	}
	for name, answers := range map[string][][2]string{"down": {{"pr list", "!down"}}, "no pull": {{"pr list", "[]"}}, "no run": {open, {"run list", "!down"}}, "green": {open, run("success"), {"run view", `{"jobs":[]}`}}} {
		svc, in, item := bare(t, answers...)
		if after := svc.chatProblem(bg, in, item); (after.ChatNotice != "") != (name == "green") {
			t.Fatalf("%s: %+v", name, after)
		}
	}
	svc, in, item := bare(t, open, run("startup_failure"))
	item.BaseSHA = "base"
	noError(t, os.RemoveAll(item.Worktree))
	put(t, item.Worktree, "")
	svc.chatProblem(bg, in, item)
	svc.logged(t, "dispatch directory")
	in.layers.Process.CI.Enabled = false
	if svc.chatProblem(bg, in, item).ChatNotice != "" {
		t.Fatal("CI is off")
	}
}

func TestChatCommandErrors(t *testing.T) {
	t.Parallel()
	svc, _, item := bare(t)
	dir := svc.Dir
	commands := map[string]func(StatePaths, string) error{"handoff": Handoff, "release": Release}
	for name, command := range commands {
		if command(dir, item.Worktree) == nil {
			t.Fatal(name + " without a slot")
		}
	}
	save := func(item registry.Slot) {
		noError(t, registry.SaveSlots(dir.Slots(), registry.File{Slots: map[string]registry.Slot{"12": item}}))
	}
	item.Job = registry.JobPublish
	save(item)
	if Handoff(dir, item.Worktree) == nil {
		t.Fatal("a job runs")
	}
	item.Job, item.Inbox = registry.JobNone, "Rename it."
	save(item)
	noError(t, Handoff(dir, item.Worktree))
	if text := read(filepath.Join(item.Worktree, ".dispatch", "briefing.md")); !strings.Contains(text, "Rename it.") {
		t.Fatal(text)
	}
	task := retry.NewTask()
	task.Wait = retry.WaitPerson
	noError(t, retry.Save(dir.Retries(), retry.File{Tasks: map[string]retry.Task{"12": task}}))
	noError(t, Release(dir, item.Worktree))
	if slots, _ := registry.LoadSlots(dir.Slots()); slots.Slots["12"].Wait != retry.WaitPerson {
		t.Fatal("spent retries still wait for a person")
	}
	for _, path := range []string{dir.Slots(), dir.StateLock()} {
		inTheWay(t, path)
		for name, command := range commands {
			if command(dir, item.Worktree) == nil {
				t.Fatal(name + " " + path)
			}
		}
	}
}

func TestHandoffStopsOnlyADeadSession(t *testing.T) {
	old := stopSession
	t.Cleanup(func() { stopSession = old })
	stopSession = func(*harness.Session) error { return ferr.New(ferr.KindProcess, "still runs") }
	svc, in, item := bare(t)
	noError(t, registry.SaveSlots(svc.Dir.Slots(), registry.File{Slots: map[string]registry.Slot{"12": item}}))
	if Handoff(svc.Dir, item.Worktree) == nil {
		t.Fatal("the session still runs")
	}
	svc.Sessions[12] = harness.Attach(os.Getpid(), time.Time{}, item.Worktree)
	item.SessionSince = svc.now().Add(-1000 * time.Hour)
	if after := svc.stepRunning(bg, in, item); after.Job != registry.JobNone {
		t.Fatal("the session still runs")
	}
	if after := svc.finishClosed(bg, in, item); after.Phase == "" {
		t.Fatal("the session still runs")
	}
	svc.logged(t, "still runs")
	if after := svc.holdChat(item); after.Wait == retry.WaitChat || svc.Sessions[12] == nil {
		t.Fatal("a session that still writes was forgotten")
	}
	noError(t, os.WriteFile(filepath.Join(item.Worktree, ".git"), nil, 0o644))
	svc.Runner = script{{"--show-toplevel", "/elsewhere"}}
	if after := svc.repairWorktree(bg, in, item); !after.Provisioned || !proc.DirExists(item.Worktree) {
		t.Fatal("the worktree of a live session was moved")
	}
}

func TestGitHelpers(t *testing.T) {
	t.Parallel()
	if got := slugify(strings.Repeat("long title ", 9)); len(got) > 40 || strings.HasSuffix(got, "-") {
		t.Fatal(got)
	}
	if slugify("Ошибка") != "task" {
		t.Fatal(slugify("Ошибка"))
	}
	file := filepath.Join(t.TempDir(), "file")
	put(t, file, "")
	if writeLive(file, "x", "") == nil || addWorktree(bg, script{}, "", filepath.Join(file, "x", "y"), "b", "main") == nil {
		t.Fatal("a file is not a directory")
	}
	for name, answers := range map[string]script{
		"nobody knows the branch": {{"rev-parse", "!no"}, {"ls-remote", "!down"}},
		"the branch is not read":  {{"rev-parse", "!no"}, {"ls-remote", "head\tx"}, {"fetch", "!down"}},
	} {
		if addWorktree(bg, answers, "", filepath.Join(t.TempDir(), "tree"), "b", "main") == nil {
			t.Fatal(name + ": the work would start from the base branch")
		}
	}
	push := [2]string{"push", "!rejected"}
	for name, answers := range map[string]script{"merge": {push, {"merge --no-edit", "!conflict"}}, "second push": {push}} {
		if _, err := pushBranch(bg, answers, "", branch12, true); err == nil {
			t.Fatal(name)
		}
	}
	for name, answers := range map[string]script{"add": {{"status", " M a"}, {"add -A", "!no"}}, "commit": {{"status", " M a"}, {"commit", "!hook says no"}}} {
		if err := commitAll(bg, answers, "", "x", true); err == nil {
			t.Fatal(name)
		}
	}
	if len(tail(strings.Repeat("x", outputLimit*2))) != outputLimit {
		t.Fatal("tail")
	}
}

func TestIssueThatCannotBeRead(t *testing.T) {
	t.Parallel()
	issue := [2]string{"issue view", `{"number":12,"title":"Fix login","body":"new","state":"OPEN","labels":[{"name":"go"},{"name":"approved"}]}`}
	merged := [2]string{"pr list", `[{"number":30,"headRefName":"12-fix-login","state":"MERGED"}]`}
	comments := [2]string{"issues/12/comments", `[{"id":1,"body":"hello","user":{"login":"writer"}}]`}
	for name, answers := range map[string][][2]string{
		"pulls":  {issue, {"pr list", "!down"}},
		"close":  {issue, merged, {"issue close", "!down"}},
		"events": {issue, {"pr list", "[]"}, {"graphql", "!down"}, {"events", "!down"}, {"comments", "[]"}},
		"author": {issue, {"pr list", "[]"}, {"graphql", "!down"}, {"events", "!down"}, comments, {"permission", "!down"}},
	} {
		svc, in, item := bare(t, answers...)
		after := svc.syncIssue(bg, in, item)
		if after.Closed || after.Inbox != "" || len(after.SeenComments) != 0 || after.Stored.Body != "" {
			t.Fatalf("%s: %+v", name, after)
		}
	}
	svc, in, item := bare(t, [2]string{"graphql", `{"data":{}}`})
	if after := svc.applyEdits(bg, in, item, github.Issue{Body: "new"}); after.Stored.Body != "" {
		t.Fatal("no author, no change")
	}
	if after := svc.applyWriterComment(bg, in, item, github.Comment{Body: "  "}); after.Inbox != "" {
		t.Fatal("an empty comment says nothing")
	}
	if after := continueNow(registry.Slot{Phase: phaseReview, Wait: retry.WaitPerson}); after.Wait != retry.WaitPerson {
		t.Fatal("a finished pull request waits for a person")
	}
	in.noLabels = true
	if svc.approvedByLabel(bg, in, item) {
		t.Fatal("no labels")
	}
	item.Wait, item.Next = retry.WaitRetry, registry.NextCI
	if after := direct(item, "Rename it."); after.Wait != retry.WaitRetry || after.Inbox == "" {
		t.Fatalf("%+v", after)
	}
}

func TestPromptSources(t *testing.T) {
	t.Parallel()
	svc, in, item := bare(t)
	in.layers.Service.InstructionsFile = filepath.Join(t.TempDir(), "rules.md")
	put(t, in.layers.Service.InstructionsFile, "Instance rule.")
	in.layers.Project.AgentsFiles = []string{"AGENTS.md", "missing.md"}
	put(t, filepath.Join(item.Worktree, "AGENTS.md"), "Repository rule.")
	item.Attempt = 2
	prompt, err := svc.sessionPrompt(bg, in.layers, item, registry.Session{}, false)
	noError(t, err)
	for _, want := range []string{"Instance rule.", "Repository rule.", "attempt 2"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("no %s in %s", want, prompt)
		}
	}
	file := filepath.Join(t.TempDir(), "file")
	put(t, file, "")
	if writeSlotFile(file, "x", "") == nil {
		t.Fatal("no worktree")
	}
}

func TestLaunchThatCannotStart(t *testing.T) {
	t.Parallel()
	svc, in, item := bare(t, [2]string{"issue comment", "!down"})
	put(t, svc.Dir.Secrets(), "KEY=value\n")
	in.layers.Harness.Command = "/missing/harness"
	if after := svc.launch(bg, in, item); after.SessionPID != 0 || !svc.launchesPaused() {
		t.Fatalf("%+v", after)
	}
	noError(t, os.Remove(svc.Dir.HarnessPause()))
	inTheWay(t, svc.Dir.Secrets())
	if after := svc.launch(bg, in, item); after.SessionPID != 0 || svc.launchesPaused() {
		t.Fatal("unreadable secrets are not a harness problem")
	}
	in.layers.Service.InstructionsFile = svc.Dir.Root()
	svc.launch(bg, in, item)
	svc.logged(t, "no session started")
	svc.comment(bg, in, 12, "hello")
	svc.logged(t, "no comment written")
	in.githubOK = false
	svc.comment(bg, in, 12, "hello")
	in.halt.Halted = true
	if after := svc.launch(bg, in, item); after.SessionPID != 0 {
		t.Fatal("halted")
	}
}

func TestLabelsThatGitHubRefuses(t *testing.T) {
	t.Parallel()
	svc, in, item := bare(t, [2]string{"issue edit", "!down"})
	item.PhaseLabels = []string{"old"}
	if after := svc.setPhaseLabel(bg, in, item, "new"); fmt.Sprint(after.PhaseLabels) != "[old]" || after.WantLabel != "new" {
		t.Fatalf("%+v", after)
	}
	svc.logged(t, "label new was not set")
	svc.logged(t, "label old was not removed")
}

func TestNoChangeAsksAPerson(t *testing.T) {
	t.Parallel()
	svc, in, item := bare(t)
	if after := svc.askAgentQuestion(bg, in, item, &safety.Outcome{Status: "no_change", Summary: "Already fixed"}); after.Reason != "The agent found nothing to change: Already fixed" {
		t.Fatal(after.Reason)
	}
	if after := svc.applyPublish(bg, in, item, jobResult{outcome: &safety.Outcome{Status: "done", Valid: true}}); after.Wait != retry.WaitPerson || !strings.Contains(after.Reason, "without a change") {
		t.Fatalf("%+v", after)
	}
	item.Wait, item.Land = retry.WaitLanding, true
	if after := svc.stepSlot(bg, in, item); after.Wait != retry.WaitLanding {
		t.Fatal("landing waits")
	}
}

func TestPublishingErrors(t *testing.T) {
	t.Parallel()
	svc, in, item := bare(t, [2]string{"status", " M a"}, [2]string{"commit", "!hook says no"})
	if result := svc.publish(bg, in, item); result.err == nil {
		t.Fatal("not committed")
	}
	put(t, filepath.Join(item.Worktree, ".dispatch", "outcome.json"), `{"status":"done"}`)
	if command, output := svc.projectChecks(bg, in, item); command != "git commit" || !strings.Contains(output, "refused") {
		t.Fatal(command, output)
	}
	svc.Runner = proc.OS{}
	if output, err := svc.shell(bg, item.Worktree, "sleep 5", 20*time.Millisecond); err == nil || !strings.Contains(output, "longer than the limit") {
		t.Fatal(output, err)
	}
	svc, in, item = bare(t, [2]string{"pr list", "!down"})
	if svc.publishPull(bg, in, item, true, &jobResult{}) == nil {
		t.Fatal("unknown pull requests")
	}
	svc, in, item = bare(t, [2]string{"pr ready", ""}, [2]string{"push", "!rejected"}, [2]string{"fetch", "!down"})
	ready := jobResult{pull: safety.Pull{Number: 30, Open: true}}
	if svc.pushAndPR(bg, in, item, true, &ready) == nil {
		t.Fatal("not pushed")
	}
	svc, in, item = bare(t, [2]string{"pr list", "[]"})
	noError(t, svc.publishPull(bg, in, item, true, &jobResult{}))
}

func TestProvisionErrors(t *testing.T) {
	t.Parallel()
	svc, in, item := bare(t, [2]string{"worktree add", "!no space"})
	put(t, filepath.Join(item.Worktree, ".dispatch"), "")
	if result := svc.provision(bg, in, item); result.command != "worktree" {
		t.Fatalf("%+v", result)
	}
	noError(t, os.RemoveAll(item.Worktree))
	if result := svc.provision(bg, in, item); result.command != "git worktree add" {
		t.Fatalf("%+v", result)
	}
}

func TestDamagedWorktreeNeedsProof(t *testing.T) {
	t.Parallel()
	svc, in, item := bare(t, [2]string{"--show-toplevel", "!cannot fork"})
	put(t, filepath.Join(item.Worktree, ".git"), "gitdir: elsewhere")
	svc.Sessions[12] = harness.Attach(0, time.Time{}, "")
	for range damagedAfter - 1 {
		if after := svc.repairWorktree(bg, in, item); !after.Provisioned {
			t.Fatal("one failed command is not a proof")
		}
	}
	noError(t, os.RemoveAll(svc.Dir.History()))
	put(t, svc.Dir.History(), "")
	if after := svc.repairWorktree(bg, in, item); !after.Provisioned {
		t.Fatal("the files have no place")
	}
	noError(t, os.Remove(svc.Dir.History()))
	if after := svc.repairWorktree(bg, in, item); after.Provisioned || after.Job != registry.JobProvision {
		t.Fatalf("%+v", after)
	}
}

func TestOrphanWorktrees(t *testing.T) {
	t.Parallel()
	svc, in, item := bare(t, [2]string{"--show-toplevel", "!cannot fork"}, [2]string{"push", "!down"}, [2]string{"merge-base", "!no"})
	put(t, filepath.Join(item.Worktree, ".git"), "gitdir: elsewhere")
	noError(t, os.MkdirAll(filepath.Join(svc.Dir.Worktrees(), "files"), 0o755))
	svc.cleanupOrphans(bg, in, registry.File{})
	svc.logged(t, "stays")
	if _, err := os.Stat(filepath.Join(svc.Dir.History(), "damaged", "files.damaged")); err != nil {
		t.Fatal(err)
	}
	noError(t, os.RemoveAll(svc.Dir.Worktrees()))
	svc.cleanupOrphans(bg, in, registry.File{})
}

func TestRepairThatCannotFinish(t *testing.T) {
	t.Parallel()
	changed := [2]string{"diff", ".fedor/process.json"}
	for want, answers := range map[string][][2]string{
		"commit": {{"status", " M a"}, {"commit", "!commit"}}, "diff": {{"diff", "!diff"}}, "changed nothing": {}, "refused, because the session changed SDLC.md": {{"diff", "SDLC.md"}},
		"push": {changed, {"push", "!push"}}, "list": {changed, {"pr list", "!list"}}, "create": {changed, {"pr list", "[]"}, {"pr create", "!create"}},
	} {
		svc, in, _ := bare(t, answers...)
		if status, _ := svc.publishRepair(bg, in, RepairFile{Branch: repairBranch}); !strings.Contains(status, want) {
			t.Fatalf("%s: %s", want, status)
		}
	}
	svc, in, _ := bare(t, changed, [2]string{"pr list", `[{"number":9,"headRefName":"` + repairBranch + `","state":"OPEN"}]`})
	if status, pr := svc.publishRepair(bg, in, RepairFile{Branch: repairBranch}); status != "opened" || pr != 9 {
		t.Fatal(status, pr)
	}

	policy := registry.PolicyFile{Mismatch: "CI"}
	for _, answers := range [][][2]string{{{"rev-parse", "!no branch"}}, {{"worktree add", "!no space"}}, {}} {
		svc, in, _ := bare(t, answers...)
		svc.saveCheck(sdlc.Check{Digest: "d"})
		in.layers.Harness.Command = "/missing/harness"
		svc.offerRepair(bg, in, policy)
		if svc.loadRepair().Status != "" {
			t.Fatal("no session, no repair")
		}
	}
}

// A commit that is pushed under an unknown name would wait for its CI forever.
func TestUnknownHeadIsNotPushed(t *testing.T) {
	t.Parallel()
	runner := &faults{fail: map[string]bool{}}
	pushes := 0
	runner.before = func(call string) {
		if strings.HasPrefix(call, "git push") {
			pushes++
		}
	}
	// The directory is no repository, so git cannot name a head.
	if head, err := pushBranch(bg, runner, t.TempDir(), branch12, true); err == nil || head != "" || pushes != 0 {
		t.Fatal(head, err, pushes)
	}
	answers := script{{"rev-parse", "head"}}
	if head, err := pushBranch(bg, answers, "", branch12, true); err != nil || head != "head" {
		t.Fatal(head, err)
	}
}
