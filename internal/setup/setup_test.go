package setup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/home"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/sdlc"
	"github.com/hemantic/fedor-the-developer/internal/service"
	"github.com/hemantic/fedor-the-developer/internal/settings"
)

var bg = context.Background()

func stopOf(t *testing.T, err error) *Stop {
	t.Helper()
	var stop *Stop
	if !errors.As(err, &stop) || stop.Error() == "" {
		t.Fatalf("not a stop: %v", err)
	}
	return stop
}

func TestRepositoryAddresses(t *testing.T) {
	t.Parallel()
	w, _ := newWorld(t)
	for address, want := range map[string]bool{
		"https://github.com/owner/example-app.git": true, "https://user@github.com/owner/example-app": true, "ssh://git@github.com/owner/example-app.git": true,
		"git@github.com:owner/example-app": true, "https://example.com/owner/example-app": false, "": false,
	} {
		w.remote = address
		owner, repo, ok := Repository(bg, w, w.checkout)
		if ok != want || ok && owner+"/"+repo != "owner/example-app" {
			t.Fatalf("%s: %s %s %v", address, owner, repo, ok)
		}
	}
}

func TestProbeStops(t *testing.T) {
	t.Parallel()
	for name, item := range map[string]struct {
		change func(*world)
		reason Reason
	}{
		"git is not installed": {func(w *world) { w.missing["git"] = true }, ReasonFailed},
		"not a local copy":     {func(w *world) { w.fail["rev-parse"] = true }, ReasonFailed},
		"linked worktree":      {func(w *world) { w.common = "/work/main/.git" }, ReasonFailed},
		"no GitHub remote":     {func(w *world) { w.remote = "" }, ReasonFailed},
		"gh is not installed":  {func(w *world) { w.missing["gh"] = true }, ReasonFailed},
		"gh is not logged in":  {func(w *world) { w.fail["gh auth"] = true }, ReasonPerson},
		"did not say":          {func(w *world) { w.fail["gh api"] = true }, ReasonFailed},
		"no write access":      {func(w *world) { w.answers["gh api"] = `{"permissions":{"pull":true}}` }, ReasonFailed},
		"no supported harness": {func(w *world) { w.fail["agent status"], w.missing["codex"] = true, true }, ReasonPerson},
	} {
		w, m := newWorld(t)
		item.change(w)
		_, err := m.Probe(bg, w.checkout)
		stop := stopOf(t, err)
		if stop.Reason != item.reason || !strings.Contains(stop.Message, name) {
			t.Fatalf("%s: %#v", name, stop)
		}
	}
}

func TestProbeOffers(t *testing.T) {
	t.Parallel()
	w, m := newWorld(t)
	offer, err := m.Probe(bg, w.checkout)
	must(t, err)
	if offer.Config != ConfigBase || offer.CI != nil || !slices.Equal(offer.Harnesses, []string{"cursor-cli"}) || len(offer.Found) != 0 {
		t.Fatalf("%+v", offer)
	}

	w, m = newWorld(t)
	w.branch, w.labels = "trunk", []string{"Go", "bug"}
	w.files["AGENTS.md"] = "x"
	w.withCI("lint", "test")
	offer, err = m.Probe(bg, w.checkout)
	must(t, err)
	if offer.Config != ConfigFromRepository || offer.CI.Workflow != "Tests" || offer.CI.Job != "test" || strings.Join(offer.Found, ", ") != "AGENTS.md, the workflow Tests, the label Go, the base branch trunk" {
		t.Fatalf("%+v %+v", offer, offer.CI)
	}
}

func readyPair(w *world) {
	process := defaultProcess()
	w.files["SDLC.md"] = Machine{Runner: w}.sdlcText(bg, Offer{remote: &remoteBase{}}, process, process)
	w.files[".fedor/process.json"] = processText(process, process)
	w.labels = slices.Clone(nineLabels)
}

func TestProbeReady(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*world){
		"":                     func(*world) {},
		"GitHub has no label":  func(w *world) { w.labels = w.labels[1:] },
		"requireShipAutoLabel": func(w *world) { w.files[".fedor/process.json"] = `{"ship":{"requireShipAutoLabel":true}}` },
		"does not mention":     func(w *world) { w.files["SDLC.md"] = "# Process\n" },
		"there is no SDLC.md":  func(w *world) { delete(w.files, "SDLC.md") },
	} {
		w, m := newWorld(t)
		readyPair(w)
		change(w)
		offer, err := m.Probe(bg, w.checkout)
		must(t, err)
		if (offer.Config == ConfigReady) != (name == "") {
			t.Fatalf("%s: %s", name, offer.Config)
		}
		plan, err := m.Decide(bg, offer, Choice{})
		if (err == nil) != (name == "") || name == "" && len(plan.Files) != 0 {
			t.Fatalf("%s: %+v %v", name, plan, err)
		}
		if name != "" {
			if stop := stopOf(t, err); stop.Flag != "--config" || !strings.Contains(stop.Message, name) {
				t.Fatal(err)
			}
			_, err = m.Decide(bg, offer, Choice{Config: ConfigReady})
			if !strings.Contains(stopOf(t, err).Message, name) {
				t.Fatal(err)
			}
		}
	}
}

func TestReadyWithCINeedsTheWorkflow(t *testing.T) {
	t.Parallel()
	w, m := newWorld(t)
	readyPair(w)
	process := defaultProcess()
	process.CI.Enabled, process.CI.Workflow, process.CI.Job = true, "Tests", "test"
	w.files[".fedor/process.json"] = encode(process)
	w.files["SDLC.md"] = m.sdlcText(bg, Offer{remote: &remoteBase{}}, process, defaultProcess())
	offer, err := m.Probe(bg, w.checkout)
	must(t, err)
	if offer.NotReady != "GitHub has no workflow Tests" {
		t.Fatal("the workflow does not exist")
	}
	w.withCI("test")
	offer, err = m.Probe(bg, w.checkout)
	must(t, err)
	if offer.Config != ConfigReady {
		t.Fatalf("%+v", offer)
	}
	leave := false
	plan, err := m.Decide(bg, offer, Choice{CI: &leave})
	if err != nil || !plan.CI || len(plan.Warnings) != 1 {
		t.Fatalf("the configuration of the repository decides: %+v %v", plan, err)
	}
}

func TestDecide(t *testing.T) {
	t.Parallel()
	w, m := newWorld(t)
	offer, err := m.Probe(bg, w.checkout)
	must(t, err)
	take, leave := true, false
	several, never, ran := offer, offer, offer
	several.Harnesses = []string{"codex", "bb"}
	never.CI = &CI{Workflow: "Tests"}
	ran.CI = &CI{Workflow: "Tests", Job: "test", OtherJobs: []string{"lint"}}
	for name, item := range map[string]struct {
		offer  Offer
		choice Choice
		flag   string
		ci     bool
	}{
		"several harnesses": {several, Choice{Config: ConfigBase}, "--harness", false},
		"unready harness":   {offer, Choice{Harness: "bb", Config: ConfigBase}, "--harness", false},
		"no config":         {offer, Choice{}, "--config", false},
		"no CI to take":     {offer, Choice{Config: ConfigBase, CI: &take}, "--no-ci", false},
		"CI never ran":      {never, Choice{Config: ConfigBase}, "--no-ci", false},
		"CI left":           {ran, Choice{Config: ConfigBase, CI: &leave}, "", false},
		"CI taken":          {ran, Choice{Config: ConfigFromRepository}, "", true},
		"minimal":           {ran, Choice{Config: ConfigMinimal}, "", false},
		"refuse":            {offer, Choice{Config: ConfigRefuse}, "", false},
	} {
		plan, err := m.Decide(bg, item.offer, item.choice)
		if item.flag != "" {
			if stopOf(t, err).Flag != item.flag {
				t.Fatalf("%s: %v", name, err)
			}
			continue
		}
		if err != nil || plan.CI != item.ci || item.ci && len(plan.Warnings) != 1 {
			t.Fatalf("%s: %+v %v", name, plan, err)
		}
	}
}

func TestFilesKeepTheNamesOfTheRepository(t *testing.T) {
	t.Parallel()
	w, m := newWorld(t)
	w.branch, w.labels = "trunk", []string{"Go", "Blocked"}
	w.files["CLAUDE.md"], w.files["CONTRIBUTING.md"] = "x", "x"
	w.withCI("test")
	offer, err := m.Probe(bg, w.checkout)
	must(t, err)
	plan, err := m.Decide(bg, offer, Choice{Config: ConfigFromRepository})
	must(t, err)
	if names(plan) != ".fedor/process.json .fedor/project.json SDLC.md" || len(plan.Labels) != 7 || len(plan.Warnings) != 0 {
		t.Fatalf("%s %v %v", names(plan), plan.Labels, plan.Warnings)
	}
	for _, want := range []string{"`trunk`", "`Go`", "workflow `Tests`", "`CONTRIBUTING.md`"} {
		if !strings.Contains(plan.Files["SDLC.md"], want) {
			t.Fatalf("no %s in\n%s", want, plan.Files["SDLC.md"])
		}
	}
	if !strings.Contains(plan.Files[".fedor/project.json"], "CLAUDE.md") {
		t.Fatal(plan.Files[".fedor/project.json"])
	}

	// The repository's own files stay, and a disagreement is a warning.
	w.files[".fedor/process.json"], w.files["SDLC.md"], w.files[".fedor/project.json"] = plan.Files[".fedor/process.json"], "# Ours\n", "{}"
	plan, err = m.Decide(bg, offer, Choice{Config: ConfigFromRepository})
	must(t, err)
	if len(plan.Files) != 0 || len(plan.Warnings) != 1 {
		t.Fatalf("%s %v", names(plan), plan.Warnings)
	}
}

// planned looks again when the first look was interrupted.
func planned(t *testing.T, w *world, m Machine) (Offer, Plan) {
	t.Helper()
	var plan Plan
	offer, err := m.Probe(bg, w.checkout)
	if err == nil {
		plan, err = m.Decide(bg, offer, Choice{Config: ConfigBase})
	}
	if err == nil && len(plan.Files) == 3 && offer.CI != nil {
		return offer, plan
	}
	offer, err = m.Probe(bg, w.checkout)
	must(t, err)
	plan, err = m.Decide(bg, offer, Choice{Config: ConfigBase})
	must(t, err)
	return offer, plan
}

// connect runs a whole setup, and continues it when a step was interrupted.
func connect(t *testing.T, failAt int) *world {
	w, m := newWorld(t)
	w.withCI("test")
	w.failAt = failAt
	offer, plan := planned(t, w, m)
	dir, err := m.Create(offer, plan)
	must(t, err)
	result, _, _, err := m.Continue(bg, dir)
	if err != nil {
		result, _, _, err = m.Continue(bg, dir)
	}
	if err != nil || result.PR != 7 || !result.Running || result.Claiming || w.pulls != 1 {
		t.Fatalf("call %d (%s): %+v %v, %d pulls", failAt, w.failed, result, err, w.pulls)
	}
	if len(w.labels) != 9 {
		t.Fatalf("call %d (%s): labels %v", failAt, w.failed, w.labels)
	}
	claiming, err := registry.LoadClaiming(dir.Claiming())
	if err != nil || !claiming.Paused || !claiming.Setup {
		t.Fatalf("claiming waits for the merge: %+v %v", claiming, err)
	}
	return w
}

func TestAnyInterruptedSetupContinues(t *testing.T) {
	t.Parallel()
	w := connect(t, 0)
	if !w.wrote("git push --quiet --no-verify --force origin HEAD:refs/heads/fedor-setup-example-app-") {
		t.Fatal(strings.Join(w.log, "\n"))
	}
	for call := 1; call <= w.calls; call++ {
		connect(t, call)
	}
}

func prepared(t *testing.T, choice Choice, change func(*world)) (*world, Machine, instance.Dir) {
	t.Helper()
	w, m := newWorld(t)
	change(w)
	offer, err := m.Probe(bg, w.checkout)
	must(t, err)
	plan, err := m.Decide(bg, offer, choice)
	must(t, err)
	dir, err := m.Create(offer, plan)
	must(t, err)
	return w, m, dir
}

func TestMinimalStartsAtOnce(t *testing.T) {
	t.Parallel()
	w, m, dir := prepared(t, Choice{Config: ConfigMinimal}, func(w *world) { w.beat = "labels are missing" })
	result, changed, warnings, err := m.Continue(bg, dir)
	if err != nil || !result.Claiming || !slices.Equal(changed, []string{"service"}) || len(warnings) != 1 {
		t.Fatalf("%+v %v %v %v", result, changed, warnings, err)
	}
	if m.Authorization("42") == sdlc.AuthAbsent || m.Authorization("43") != sdlc.AuthAbsent || w.wrote("gh label create") || w.wrote("gh pr create") {
		t.Fatal("minimal writes nothing to GitHub and is remembered")
	}
	rec, _, err := instance.Load(m.Home, dir.Name)
	if err != nil || !rec.NoLabels() || !strings.HasPrefix(rec.DispatcherVersion, "dev-") {
		t.Fatalf("%+v %v", rec, err)
	}
}

func TestProbeSeesExistingInstances(t *testing.T) {
	t.Parallel()
	w, m, dir := prepared(t, Choice{Config: ConfigMinimal}, func(*world) {})
	again, err := m.Probe(bg, w.checkout)
	if err != nil || again.Existing != dir.Name {
		t.Fatalf("%+v %v", again, err)
	}
	// The dispatcher of another repository is named as running.
	lockOf := durable.Lock{PID: os.Getpid(), StartedAt: startOfThis(t)}
	must(t, durable.WriteJSON(dir.Lock(), lockOf))
	w.remote = "git@github.com:owner/other.git"
	other, err := m.Probe(bg, w.checkout)
	if err != nil || other.Existing != "" || !slices.Equal(other.Running, []string{dir.Name}) {
		t.Fatalf("%+v %v", other, err)
	}
}

func TestDeployProblems(t *testing.T) {
	t.Parallel()
	w, m, dir := prepared(t, Choice{Config: ConfigMinimal}, func(w *world) { w.silent = true })
	m.Wait = time.Millisecond
	if _, _, _, err := m.Continue(bg, dir); err == nil || !strings.Contains(err.Error(), "heartbeat") {
		t.Fatal(err)
	}
	w.missing["launchctl"] = true
	result, _, warnings, err := m.Continue(bg, dir)
	if err != nil || result.Running || len(warnings) != 1 || !strings.Contains(warnings[0], "daemon run --instance "+dir.Name) {
		t.Fatalf("%+v %v %v", result, warnings, err)
	}
	w.missing["launchctl"] = false
	must(t, os.WriteFile(dir.ServiceState(), []byte("{"), 0o644))
	if _, _, _, err := m.Continue(bg, dir); err == nil {
		t.Fatal("unreadable service state")
	}
	m.Program += "-none"
	if _, _, _, err := m.Continue(bg, dir); err == nil {
		t.Fatal("no program")
	}
	must(t, os.WriteFile(dir.Setup(), []byte("{"), 0o644))
	if _, _, _, err := m.Continue(bg, dir); err == nil {
		t.Fatal("unreadable setup")
	}
	if _, _, _, err := m.Continue(bg, instance.Dir{Home: m.Home, Name: "none"}); err == nil {
		t.Fatal("no instance")
	}
}

func TestRefuseIsRemembered(t *testing.T) {
	t.Parallel()
	_, m := newWorld(t)
	must(t, m.Refuse(Offer{Repository: "owner/example-app"}))
	must(t, m.Refuse(Offer{Repository: "owner/other"}))
	data, err := os.ReadFile(filepath.Join(m.Home.Machine(), "refusals.json"))
	if err != nil || strings.Count(string(data), "owner/") != 2 {
		t.Fatalf("%s %v", data, err)
	}
}

func TestTune(t *testing.T) {
	t.Parallel()
	w, m, dir := prepared(t, Choice{Config: ConfigMinimal}, func(*world) {})
	changed, err := m.Tune(bg, dir, Settings{Harness: "cursor-cli", Model: "m1", Permissions: "full", MaxSlots: "3"})
	if err != nil || strings.Join(changed, " ") != "kind model permissions maxSlots" {
		t.Fatal(changed, err)
	}
	changed, err = m.Tune(bg, dir, Settings{Model: DefaultModel})
	if err != nil || !slices.Equal(changed, []string{"model"}) {
		t.Fatal(changed, err)
	}
	values := map[string]any{}
	data, _ := os.ReadFile(dir.HarnessJSON())
	must(t, json.Unmarshal(data, &values))
	if fmt.Sprint(values) != "map[kind:cursor-cli model: permissions:full]" {
		t.Fatal(values)
	}
	for flag, bad := range map[string]Settings{"--harness": {Harness: "codex"}, "--max-slots": {MaxSlots: "0"}} {
		_, err := m.Tune(bg, dir, bad)
		if stopOf(t, err).Flag != flag {
			t.Fatal(err)
		}
	}
	// A value the settings refuse leaves the file as it was.
	if _, err := m.Tune(bg, dir, Settings{Permissions: "root"}); err == nil {
		t.Fatal("permissions")
	}
	if after, _ := os.ReadFile(dir.HarnessJSON()); string(after) != string(data) {
		t.Fatalf("%s", after)
	}
	must(t, os.Remove(dir.HarnessJSON()))
	if _, err := m.Tune(bg, dir, Settings{Permissions: "root"}); err == nil {
		t.Fatal("permissions")
	}
	if _, err := os.Stat(dir.HarnessJSON()); err == nil {
		t.Fatal("a refused value left a file")
	}
	must(t, os.WriteFile(dir.HarnessJSON(), []byte("{"), 0o644))
	if _, err := m.Tune(bg, dir, Settings{Model: DefaultModel}); err == nil {
		t.Fatal("broken file")
	}
	must(t, os.Remove(dir.HarnessJSON()))
	must(t, os.Mkdir(dir.HarnessJSON(), 0o755))
	if _, err := m.Tune(bg, dir, Settings{Model: "m1"}); err == nil {
		t.Fatal("the file is a directory")
	}
	_ = w
}

// Another harness does not get the program and the models of the earlier one,
// and nothing is written before it completes a trial run.
func TestTuneTriesAnotherHarness(t *testing.T) {
	t.Parallel()
	w, m, dir := prepared(t, Choice{Config: ConfigMinimal}, func(*world) {})
	first := `{"kind":"cursor-cli","command":"/bin/agent","extraArgs":["--x"],"model":"m1","strongerModel":"m2","reviewModel":"m3"}`
	must(t, os.WriteFile(dir.HarnessJSON(), []byte(first), 0o644))
	delete(w.fail, "codex login")
	w.fail["trial"] = true
	if _, err := m.Tune(bg, dir, Settings{Harness: "codex"}); stopOf(t, err).Flag != "--harness" {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(dir.HarnessJSON()); string(data) != first {
		t.Fatalf("%s", data)
	}
	delete(w.fail, "trial")
	w.tried = nil
	if _, err := m.Tune(bg, dir, Settings{Harness: "codex", Permissions: "full"}); err != nil {
		t.Fatal(err)
	}
	if len(w.tried) != 1 || w.tried[0].Kind != "codex" || w.tried[0].Command != "" || w.tried[0].Model != "" || w.tried[0].Permissions != "full" {
		t.Fatalf("%+v", w.tried)
	}
	values := map[string]any{}
	data, _ := os.ReadFile(dir.HarnessJSON())
	must(t, json.Unmarshal(data, &values))
	if fmt.Sprint(values) != "map[command: extraArgs:[] kind:codex model: permissions:full reviewModel: strongerModel:]" {
		t.Fatal(values)
	}
	w.tried = nil
	if _, err := m.Tune(bg, dir, Settings{MaxSlots: "2"}); err != nil || len(w.tried) != 0 {
		t.Fatal(w.tried, err)
	}
}

func TestSetupNamesItsSteps(t *testing.T) {
	t.Parallel()
	w, m := newWorld(t)
	var steps []string
	m.Step = func(text string) { steps = append(steps, text) }
	if _, err := m.Probe(bg, w.checkout); err != nil {
		t.Fatal(err)
	}
	if len(steps) < 4 || !strings.Contains(steps[0], "your access to owner/example-app") || !slices.Contains(steps, StepHarnesses) {
		t.Fatal(steps)
	}
}

func TestTryHarnessRunsTheRealTrial(t *testing.T) {
	w, m := newWorld(t)
	m.Trial = nil
	w.missing["agent"] = true
	if err := m.TryHarness(bg, config.Harness{Kind: "cursor-cli"}); stopOf(t, err).Flag != "--harness" {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "missing"))
	if err := m.TryHarness(bg, config.Harness{Kind: "cursor-cli"}); err == nil {
		t.Fatal("no directory")
	}
}

func TestCreateErrors(t *testing.T) {
	old := writeJSON
	t.Cleanup(func() { writeJSON = old })
	for _, file := range []string{"harness.json", firstRunFile} {
		writeJSON = func(path string, value any) error {
			if filepath.Base(path) == file {
				return os.ErrPermission
			}
			return old(path, value)
		}
		_, m := newWorld(t)
		if _, err := m.Create(Offer{Repository: "owner/example-app", id: "42"}, Plan{Config: ConfigMinimal}); err == nil {
			t.Fatal(file)
		}
	}
	writeJSON = old
	_, m := newWorld(t)
	if _, err := m.Create(Offer{}, Plan{}); err == nil {
		t.Fatal("no name")
	}
	m.Home = home.New(m.Program)
	if _, err := m.Create(Offer{Repository: "owner/example-app"}, Plan{}); err == nil {
		t.Fatal("no home")
	}
	if _, err := m.Probe(bg, t.TempDir()); err == nil {
		t.Fatal("unreadable home")
	}
	if m.Services.OS != "darwin" || (service.Manager{}).Supported() {
		t.Fatal("services")
	}
}

func TestSetupPullIsNotOpenedTwice(t *testing.T) {
	t.Parallel()
	w, m, dir := prepared(t, Choice{Config: ConfigBase}, func(*world) {})
	w.pulls = 1
	result, _, _, err := m.Continue(bg, dir)
	if err != nil || result.PR != 7 || w.wrote("gh pr create") {
		t.Fatalf("%+v %v", result, err)
	}
}

func TestSetupFilesNeedAPlace(t *testing.T) {
	t.Parallel()
	for _, blocked := range []string{".fedor", "SDLC.md/x"} {
		_, m, dir := prepared(t, Choice{Config: ConfigBase}, func(*world) {})
		path := filepath.Join(dir.State(), "setup-worktree", blocked)
		if blocked == ".fedor" {
			must(t, os.MkdirAll(filepath.Dir(path), 0o755))
			must(t, os.WriteFile(path, nil, 0o644))
		} else {
			must(t, os.MkdirAll(path, 0o755))
		}
		if _, _, _, err := m.Continue(bg, dir); err == nil {
			t.Fatal(blocked)
		}
	}
}

func TestStateThatCannotBeSaved(t *testing.T) {
	t.Parallel()
	for during, file := range map[string]func(instance.Dir) string{
		"gh pr create":        instance.Dir.Setup,
		"trial-worktree":      instance.Dir.InstanceJSON,
		"launchctl bootstrap": instance.Dir.Claiming,
	} {
		config := ConfigBase
		if during == "launchctl bootstrap" {
			config = ConfigMinimal
		}
		w, m, dir := prepared(t, Choice{Config: config}, func(*world) {})
		w.onCall = func(call string) {
			if strings.Contains(call, during) {
				must(t, os.RemoveAll(file(dir)))
				must(t, os.MkdirAll(filepath.Join(file(dir), "x"), 0o755))
				w.silent = false
			}
		}
		if _, _, _, err := m.Continue(bg, dir); err == nil {
			t.Fatal(during)
		}
	}
	if preferred([]string{"lint", "deploy"}) != "lint" {
		t.Fatal("the first name")
	}
}

func TestTuneWithoutValuesChangesNothing(t *testing.T) {
	t.Parallel()
	_, m, dir := prepared(t, Choice{Config: ConfigMinimal}, func(*world) {})
	changed, err := m.Tune(bg, dir, Settings{})
	if _, kept := settings.Latest(dir); err != nil || changed != nil || kept {
		t.Fatal(changed, err, kept)
	}
}

func TestDryRunReadsGitHubAndKeepsTheCheckout(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*world){
		"empty": func(*world) {},
		"ready": readyPair,
		"own process": func(w *world) {
			w.branch, w.labels = "trunk", []string{"Go"}
			w.files["AGENTS.md"] = "x"
			w.withCI("lint", "test")
		},
	} {
		w, m := newWorld(t)
		change(w)
		offer, err := m.Probe(bg, w.checkout)
		must(t, err)
		choice := Choice{Config: offer.Config}
		plan, err := m.Decide(bg, offer, choice)
		must(t, err)
		w.log, m.DryRun = nil, true
		dry, err := m.Probe(bg, w.checkout)
		must(t, err)
		dryPlan, err := m.Decide(bg, dry, choice)
		must(t, err)
		offer.remote, dry.remote = nil, nil
		if !reflect.DeepEqual(offer, dry) || !reflect.DeepEqual(plan, dryPlan) {
			t.Fatalf("%s: a dry run offers something else\n%+v\n%+v", name, offer, dry)
		}
		if w.wrote("git fetch") || w.wrote("git show") {
			t.Fatalf("%s: %s", name, strings.Join(w.log, "\n"))
		}
	}
}

func TestDryRunStopsWhenGitHubDoesNotAnswer(t *testing.T) {
	t.Parallel()
	w, m := newWorld(t)
	m.DryRun = true
	w.fail["contents/SDLC.md"] = true
	if _, err := m.Probe(bg, w.checkout); err == nil || !strings.Contains(err.Error(), "SDLC.md") {
		t.Fatalf("a file that was not read counts as missing: %v", err)
	}
	w.fail["contents/SDLC.md"] = false
	offer, err := m.Probe(bg, w.checkout)
	must(t, err)
	w.fail["contents/.fedor/project.json"] = true
	offer.remote = &remoteBase{files: map[string]*string{}}
	if _, err := m.Decide(bg, offer, Choice{Config: ConfigBase}); err == nil {
		t.Fatal("the plan was made without the project settings")
	}
}

func TestProbeSeesTheEarlierDispatcher(t *testing.T) {
	t.Parallel()
	w, m := newWorld(t)
	agent := func(root string) {
		dir := filepath.Join(m.Services.UserHome, "Library", "LaunchAgents")
		must(t, os.MkdirAll(dir, 0o755))
		must(t, os.WriteFile(filepath.Join(dir, "old.plist"), []byte("<key>Label</key><string>com.app.dispatch</string><key>FEDOR_REPO_ROOT</key><string>"+root+"</string>"), 0o644))
	}
	agent(w.checkout)
	offer, err := m.Probe(bg, w.checkout)
	if err != nil || len(offer.Running) != 0 {
		t.Fatalf("a stopped service does not matter: %+v %v", offer, err)
	}
	w.loaded = true
	for _, root := range []string{w.checkout, "/work/second-copy"} {
		agent(root)
		_, err = m.Probe(bg, w.checkout)
		stop := stopOf(t, err)
		if !strings.Contains(stop.Message, "com.app.dispatch") || !strings.Contains(stop.Next, "launchctl bootout gui/501/com.app.dispatch") {
			t.Fatalf("%+v", stop)
		}
		w.log = nil
	}
	w.remotes = map[string]string{"/work/second-copy": "git@github.com:owner/other.git"}
	offer, err = m.Probe(bg, w.checkout)
	if err != nil || !slices.Equal(offer.Running, []string{"com.app.dispatch"}) {
		t.Fatalf("%+v %v", offer, err)
	}
}

func TestLandingWarnings(t *testing.T) {
	t.Parallel()
	w, m := newWorld(t)
	w.withCI("test")
	w.files[".github/workflows/ci.yml"] = "on:\n  push:\n    branches: [main]\n  pull_request:\n"
	w.answers["/rules/branches/"] = `[{"type":"update"}]`
	offer, err := m.Probe(bg, w.checkout)
	must(t, err)
	plan, err := m.Decide(bg, offer, Choice{Config: offer.Config})
	must(t, err)
	text := strings.Join(plan.Warnings, "\n")
	for _, want := range []string{"main accepts no direct push", "Add merge-queue to on.push.branches"} {
		if !strings.Contains(text, want) {
			t.Fatalf("no %q in %s", want, text)
		}
	}
	w.fail["gh api repos/owner/example-app"] = true
	process := defaultProcess()
	process.CI.Enabled = true
	if m.landingWarnings(bg, offer, process) != nil {
		t.Fatal("unread rules give no warning")
	}
}

func TestTuneMachine(t *testing.T) {
	t.Parallel()
	_, m, _ := prepared(t, Choice{Config: ConfigMinimal}, func(*world) {})
	if changed, err := m.TuneMachine(Shared{}); err != nil || len(changed) != 0 {
		t.Fatal(changed, err)
	}
	changed, err := m.TuneMachine(Shared{MaxSessions: "3", GitHubReserve: "0", SelfImprovement: "on", AutoUpdate: "off"})
	if err != nil || strings.Join(changed, " ") != "maxSessions githubReserve selfImprovement autoupdate" {
		t.Fatal(changed, err)
	}
	for _, bad := range []Shared{{MaxSessions: "0"}, {MaxSessions: "x"}, {GitHubReserve: "101"}} {
		if _, err := m.TuneMachine(bad); err == nil {
			t.Fatal(bad)
		}
	}
	if err := os.WriteFile(filepath.Join(m.Home.Machine(), "settings.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := m.TuneMachine(Shared{}); err == nil {
		t.Fatal("unreadable settings")
	}
}
