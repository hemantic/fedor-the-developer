package check

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/home"
	"github.com/hemantic/fedor-the-developer/internal/ingress"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/proc"
	"github.com/hemantic/fedor-the-developer/internal/rules"
)

type mixCheck struct{ fakeRunner }

func (m mixCheck) LookPath(name string) (string, error) {
	if name == "git" {
		return "git", nil
	}
	return m.fakeRunner.LookPath(name)
}

func (m mixCheck) Run(ctx context.Context, dir, name string, args ...string) (proc.Result, error) {
	if name == "git" {
		return proc.OS{}.Run(ctx, dir, name, args...)
	}
	return m.fakeRunner.Run(ctx, dir, name, args...)
}

func initCheckRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	origin := filepath.Join(root, "origin.git")
	checkout := filepath.Join(root, "checkout")
	run := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	if err := os.MkdirAll(origin, 0o755); err != nil {
		t.Fatal(err)
	}
	run(origin, "init", "--bare")
	if err := os.MkdirAll(checkout, 0o755); err != nil {
		t.Fatal(err)
	}
	run(checkout, "init")
	run(checkout, "checkout", "-b", "main")
	run(checkout, "config", "user.name", "t")
	run(checkout, "config", "user.email", "t@t")
	layers, err := config.Load(config.Source{})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(checkout, "SDLC.md"), []byte(layers.SDLC), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(checkout, ".fedor"), 0o755); err != nil {
		t.Fatal(err)
	}
	process, err := os.ReadFile(filepath.Join("..", "..", "defaults", "process.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(checkout, ".fedor", "process.json"), process, 0o644); err != nil {
		t.Fatal(err)
	}
	run(checkout, "add", ".")
	run(checkout, "commit", "-m", "init")
	run(checkout, "remote", "add", "origin", origin)
	run(checkout, "push", "-u", "origin", "main")
	return checkout
}

type fakeRunner struct {
	present map[string]bool
	fail    map[string]bool
	api     map[string]string
	// base holds the files of the base branch. Without it the branch is unknown.
	base map[string]string
}

func (f fakeRunner) LookPath(name string) (string, error) {
	if f.present[name] {
		return name, nil
	}
	return "", ferr.New(ferr.KindNotFound, name)
}

func (f fakeRunner) Run(_ context.Context, _, name string, args ...string) (proc.Result, error) {
	if f.fail[name] {
		return proc.Result{ExitCode: 1, Stderr: "failed"}, ferr.New(ferr.KindProcess, name)
	}
	if name == "git" && len(args) > 0 {
		return f.git(args)
	}
	if name == "gh" && len(args) >= 2 && args[0] == "api" {
		body, ok := f.api[args[1]]
		if !ok {
			return proc.Result{Stdout: "[]"}, nil
		}
		return proc.Result{Stdout: body}, nil
	}
	return proc.Result{Stdout: "ok"}, nil
}

// git reads files of the base branch only when the test gives some.
func (f fakeRunner) git(args []string) (proc.Result, error) {
	refused := ferr.New(ferr.KindProcess, "git")
	switch args[0] {
	case "show":
		_, path, _ := strings.Cut(args[len(args)-1], ":")
		if text, ok := f.base[path]; ok {
			return proc.Result{Stdout: text}, nil
		}
		return proc.Result{ExitCode: 1, Stderr: "missing"}, refused
	case "rev-parse":
		if f.base != nil {
			return proc.Result{}, nil
		}
		return proc.Result{ExitCode: 1, Stderr: "missing"}, refused
	case "config":
		return proc.Result{ExitCode: 1, Stderr: "missing"}, refused
	}
	return proc.Result{Stdout: "ok"}, nil
}

func readyRunner() fakeRunner {
	return fakeRunner{
		present: map[string]bool{"git": true, "gh": true, "agent": true},
		api: map[string]string{
			"repos/owner/example-app":                          `{"default_branch":"main","allow_squash_merge":true,"permissions":{"admin":true,"push":true}}`,
			"repos/owner/example-app/branches/main":            `{"protected":false}`,
			"repos/owner/example-app/rules/branches/main":      `[]`,
			"repos/owner/example-app/branches/main/protection": `{"message":"Branch not protected"}`,
			"repos/owner/example-app/labels":                   `[{"name":"go"},{"name":"plan-required"},{"name":"approved"},{"name":"land"},{"name":"1. claimed"},{"name":"2. plan"},{"name":"3. review"},{"name":"needs-input"},{"name":"blocked"}]`,
			"repos/owner/example-app/actions/workflows":        `{"workflows":[]}`,
		},
	}
}

func TestRunRequiredAndReport(t *testing.T) {
	t.Parallel()

	homeDir := t.TempDir()
	checkout := t.TempDir()
	if err := os.Mkdir(filepath.Join(checkout, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	paths := home.New(homeDir)
	dir, err := instance.Create(paths, instance.Record{
		Name:       "example-app-abc123",
		Repository: "owner/example-app",
		Checkout:   checkout,
	})
	if err != nil {
		t.Fatal(err)
	}

	report := Run(context.Background(), Input{Home: paths, Cwd: checkout, Runner: readyRunner()})
	if !report.OK {
		t.Fatalf("report %#v", report)
	}
	if report.Instance != dir.Name {
		t.Fatalf("instance %q", report.Instance)
	}
	text := Text(report)
	if !strings.Contains(text, "required items passed") {
		t.Fatalf("text %q", text)
	}
	data := JSON(report)
	if !strings.Contains(string(data), `"ok": true`) {
		t.Fatalf("json %s", data)
	}
	if _, err := os.Stat(dir.BranchRules()); err != nil {
		t.Fatal(err)
	}
}

func TestRunMissingRequired(t *testing.T) {
	t.Parallel()

	report := Run(context.Background(), Input{
		Home:   home.New(t.TempDir()),
		Cwd:    t.TempDir(),
		Runner: fakeRunner{present: map[string]bool{}},
	})
	if report.OK {
		t.Fatal("expected required failure")
	}
	text := Text(report)
	if !strings.Contains(text, "required item is missing") {
		t.Fatalf("text %q", text)
	}
	if !strings.Contains(text, "Install git") {
		t.Fatalf("fix missing: %q", text)
	}
}

func TestRunUnwritableHomeAndGHLogin(t *testing.T) {
	t.Parallel()

	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	runner := fakeRunner{present: map[string]bool{"git": true, "gh": true, "agent": true}, fail: map[string]bool{"gh": true}}
	report := Run(context.Background(), Input{Home: home.New(file), Cwd: t.TempDir(), Runner: runner})
	if report.OK {
		t.Fatal("expected failure")
	}
}

func TestRunSeveralHarnessesAndInvalidConfig(t *testing.T) {
	t.Parallel()

	checkout := t.TempDir()
	if err := os.MkdirAll(filepath.Join(checkout, ".fedor"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(checkout, ".fedor", "process.json"), []byte(`{"unknown":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	runner := fakeRunner{present: map[string]bool{"git": true, "gh": true, "agent": true, "bb": true}}
	report := Run(context.Background(), Input{Home: home.New(t.TempDir()), Cwd: checkout, Runner: runner})
	if report.OK {
		t.Fatal("invalid config should fail repository")
	}
	found := false
	for _, item := range report.Items {
		if item.Name == "harness" && strings.Contains(item.Detail, "cursor-cli, bb") {
			found = true
		}
	}
	if !found {
		t.Fatalf("harness %#v", report.Items)
	}
}

func TestRunHarnessWithoutLoginAndNoCheckout(t *testing.T) {
	t.Parallel()

	runner := fakeRunner{
		present: map[string]bool{"git": true, "gh": true, "agent": true},
		fail:    map[string]bool{"agent": true},
	}
	report := Run(context.Background(), Input{Home: home.New(t.TempDir()), Cwd: t.TempDir(), Runner: runner})
	if report.OK {
		t.Fatal("expected failure")
	}
}

func TestRunMismatchAndCIOn(t *testing.T) {
	t.Parallel()

	checkout := t.TempDir()
	if err := os.Mkdir(filepath.Join(checkout, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(checkout, "SDLC.md"), []byte("branch from develop\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(checkout, ".fedor"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := `{"baseBranch":"develop","ci":{"enabled":true,"workflow":"Tests","job":"test"}}`
	if err := os.WriteFile(filepath.Join(checkout, ".fedor", "process.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	runner := readyRunner()
	runner.base = map[string]string{"SDLC.md": "branch from develop\n", ".fedor/process.json": body}
	report := Run(context.Background(), Input{Home: home.New(t.TempDir()), Cwd: checkout, Runner: runner})
	text := Text(report)
	if !strings.Contains(text, "CI block is on") {
		t.Fatalf("text %q", text)
	}
	if !strings.Contains(text, "does not mention") {
		t.Fatalf("agree %q", text)
	}
}

func TestRunInstanceLoadFailureAndUnknownRepo(t *testing.T) {
	t.Parallel()

	paths := home.New(t.TempDir())
	checkout := t.TempDir()
	dir, err := instance.Create(paths, instance.Record{Name: "example-app-zzz999", Repository: "noneslash", Checkout: checkout})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir.HarnessJSON(), []byte(`{"kind":"nope"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	report := Run(context.Background(), Input{Home: paths, Cwd: checkout, Instance: dir.Name, Runner: readyRunner()})
	if report.OK {
		t.Fatal("bad harness")
	}
}

// The check looks at the harness of the instance, not at any that is ready.
func TestRunChecksTheHarnessOfTheInstance(t *testing.T) {
	t.Parallel()
	for settings, want := range map[string]string{
		`{"kind":"cursor-cli"}`:                      "",
		`{"kind":"codex"}`:                           "codex is not installed or not logged in",
		`{"kind":"cursor-cli","reviewKind":"codex"}`: "codex is not installed or not logged in",
	} {
		paths, checkout := home.New(t.TempDir()), t.TempDir()
		dir, err := instance.Create(paths, instance.Record{Name: "example-app-abc123", Repository: "owner/example-app", Checkout: checkout})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dir.HarnessJSON(), []byte(settings), 0o644); err != nil {
			t.Fatal(err)
		}
		report := Run(context.Background(), Input{Home: paths, Cwd: checkout, Runner: readyRunner()})
		if report.OK != (want == "") || !strings.Contains(Text(report), want) {
			t.Fatalf("%s: %s", settings, Text(report))
		}
	}
}

func TestRunRulesReadFailure(t *testing.T) {
	t.Parallel()

	paths := home.New(t.TempDir())
	checkout := t.TempDir()
	if _, err := instance.Create(paths, instance.Record{Name: "example-app-rrr111", Repository: "owner/example-app", Checkout: checkout}); err != nil {
		t.Fatal(err)
	}
	runner := readyRunner()
	runner.api = map[string]string{}
	runner.fail = map[string]bool{}
	// gh api fails because api map is empty and fake returns [] which is absent, not a process error.
	// Force repository read failure by failing gh after auth: use a runner that fails api only.
	report := Run(context.Background(), Input{Home: paths, Cwd: checkout, Runner: apiFailRunner{readyRunner()}})
	found := false
	for _, item := range report.Items {
		if item.Name == "branch-rules" && !item.OK {
			found = true
		}
	}
	if !found {
		t.Fatalf("rules %#v", report.Items)
	}
}

type apiFailRunner struct{ fakeRunner }

func (f apiFailRunner) Run(ctx context.Context, dir, name string, args ...string) (proc.Result, error) {
	if name == "gh" && len(args) > 0 && args[0] == "api" {
		return proc.Result{ExitCode: 1, Stderr: "HTTP 403"}, ferr.New(ferr.KindProcess, "gh")
	}
	return f.fakeRunner.Run(ctx, dir, name, args...)
}

func TestDirectCheckHelpers(t *testing.T) {
	t.Parallel()

	empty := checkSDLC(config.Layers{}, true)
	if empty.OK {
		t.Fatal("empty sdlc")
	}
	skipped := checkFedor("", config.Layers{}, false)
	if skipped.OK {
		t.Fatal("skipped fedor")
	}
	renamed := checkFedor("", config.Layers{Process: config.Process{BaseBranch: "main"}, Outdated: []string{"trunk is called baseBranch now"}}, true)
	if renamed.OK || renamed.Fix == "" {
		t.Fatalf("%+v", renamed)
	}
	invalid := checkFedor("", config.Layers{Process: config.Process{}}, true)
	if invalid.OK {
		t.Fatal("invalid fedor")
	}
	item := ruleItem(rules.Rule{Name: "requiredApprovals", Mismatch: "GitHub has 1"})
	if item.OK || item.Fix == "" {
		t.Fatalf("mismatch %#v", item)
	}
	unknown := ruleItem(rules.Rule{Name: "nativeMergeQueue", State: rules.StateUnknown})
	if unknown.OK || unknown.Fix == "" {
		t.Fatalf("unknown %#v", unknown)
	}
	if ruleOK(rules.Rule{Mismatch: "x"}) {
		t.Fatal("mismatch ok")
	}
	saveRules(instance.Dir{Name: "example-app-sv1111", Home: home.New(t.TempDir())}, "main", "digest", []rules.Rule{{Name: "protected", Value: make(chan int)}})
	text := Text(Report{OK: true, SDLCCompared: true, Items: []Item{{OK: true, Name: "git", Level: LevelRequired, Detail: "ok"}}})
	if !strings.Contains(text, "comparison by an agent is current") {
		t.Fatalf("text %q", text)
	}
}

func TestRunEmptyGHCommandAndUnknownRepo(t *testing.T) {
	t.Parallel()

	paths := home.New(t.TempDir())
	checkout := t.TempDir()
	dir, err := instance.Create(paths, instance.Record{Name: "example-app-gh0001", Repository: "owner/example-app", Checkout: checkout})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir.HarnessJSON(), []byte(`{"ghCommand":""}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(checkout, "SDLC.md"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	report := Run(context.Background(), Input{Home: paths, Cwd: checkout, Instance: dir.Name, Runner: readyRunner()})
	if report.Instance != dir.Name {
		t.Fatalf("instance %q", report.Instance)
	}

	badRepo := home.New(t.TempDir())
	other := t.TempDir()
	created, err := instance.Create(badRepo, instance.Record{Name: "example-app-nr0001", Repository: "noneslash", Checkout: other})
	if err != nil {
		t.Fatal(err)
	}
	report = Run(context.Background(), Input{Home: badRepo, Cwd: other, Instance: created.Name, Runner: readyRunner()})
	found := false
	for _, item := range report.Items {
		if item.Name == "branch-rules" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected unknown repo %#v", report.Items)
	}
}

func TestComparisonCurrent(t *testing.T) {
	t.Parallel()

	paths := home.New(t.TempDir())
	checkout := initCheckRepo(t)
	dir, err := instance.Create(paths, instance.Record{Name: "example-app-cmp111", Repository: "owner/example-app", Checkout: checkout})
	if err != nil {
		t.Fatal(err)
	}
	layers, err := config.Load(config.Source{Checkout: checkout, Instance: dir})
	if err != nil {
		t.Fatal(err)
	}
	in := Input{Home: paths, Cwd: checkout, Instance: dir.Name, Runner: mixCheck{readyRunner()}}
	digest := pairDigest(context.Background(), in, instance.Record{Checkout: checkout}, layers)
	if digest == "" {
		t.Fatal("base digest")
	}
	if err := os.WriteFile(dir.SDLCCheck(), []byte(`{"digest":"`+digest+`","status":"valid"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	report := Run(context.Background(), in)
	if !report.SDLCCompared {
		t.Fatalf("expected current comparison %#v", report)
	}
	if err := os.WriteFile(filepath.Join(checkout, "SDLC.md"), []byte("# local edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	report = Run(context.Background(), in)
	if !report.SDLCCompared {
		t.Fatal("local edit changed the live digest")
	}
	if comparisonCurrent(context.Background(), in, instance.Record{Checkout: checkout}, instance.Dir{}, layers) {
		t.Fatal("no instance")
	}
	if err := os.WriteFile(dir.SDLCCheck(), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if comparisonCurrent(context.Background(), in, instance.Record{Checkout: checkout}, dir, layers) {
		t.Fatal("bad json")
	}
}

func TestGitHubLabelsMissingAndUnknownRepo(t *testing.T) {
	t.Parallel()

	paths := home.New(t.TempDir())
	checkout := t.TempDir()
	if err := os.Mkdir(filepath.Join(checkout, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	dir, err := instance.Create(paths, instance.Record{Name: "example-app-lbl111", Repository: "owner/example-app", Checkout: checkout})
	if err != nil {
		t.Fatal(err)
	}
	runner := readyRunner()
	runner.api["repos/owner/example-app/labels"] = `[{"name":"bug"}]`
	report := Run(context.Background(), Input{Home: paths, Cwd: checkout, Instance: dir.Name, Runner: runner})
	found := false
	for _, item := range report.Items {
		if item.Name == "github-labels" && !item.OK && strings.Contains(item.Detail, "missing labels") {
			found = true
		}
	}
	if !found {
		t.Fatalf("labels %#v", report.Items)
	}

	item := checkGitHubLabels(context.Background(), Input{Runner: runner, Cwd: checkout}, config.Layers{})
	if item.OK {
		t.Fatal("unknown repo")
	}
	fail := checkGitHubLabels(context.Background(), Input{Home: paths, Cwd: checkout, Instance: dir.Name, Runner: apiFailRunner{readyRunner()}}, config.Layers{})
	if fail.OK {
		t.Fatal("label read")
	}
	emptyGH := checkGitHubLabels(context.Background(), Input{Home: paths, Cwd: checkout, Instance: dir.Name, Runner: readyRunner()}, config.Layers{})
	if emptyGH.Name != "github-labels" {
		t.Fatal(emptyGH)
	}
}

func TestRemoteRepository(t *testing.T) {
	t.Parallel()

	if _, _, ok := remoteRepository(context.Background(), Input{}); ok {
		t.Fatal("empty remote")
	}
	if _, _, ok := remoteRepository(context.Background(), Input{Cwd: t.TempDir(), Runner: remoteRunner{readyRunner()}}); !ok {
		t.Fatal("origin remote")
	}
}

type remoteRunner struct{ fakeRunner }

func (r remoteRunner) Run(ctx context.Context, dir, name string, args ...string) (proc.Result, error) {
	if name == "git" && len(args) > 0 && args[0] == "config" {
		return proc.Result{Stdout: "https://github.com/owner/example-app.git\n"}, nil
	}
	return r.fakeRunner.Run(ctx, dir, name, args...)
}

func checkFixture(t *testing.T, name string) (Input, config.Layers) {
	t.Helper()
	paths := home.New(t.TempDir())
	checkout := t.TempDir()
	dir, err := instance.Create(paths, instance.Record{Name: name, Repository: "owner/example-app", Checkout: checkout})
	if err != nil {
		t.Fatal(err)
	}
	return Input{Home: paths, Cwd: checkout, Instance: dir.Name, Runner: readyRunner()}, config.Layers{Process: config.Process{BaseBranch: "main"}}
}

func TestGitHubWriteAndBranch(t *testing.T) {
	t.Parallel()

	in, layers := checkFixture(t, "example-app-wr1111")
	if !checkGitHubWrite(context.Background(), in, layers).OK {
		t.Fatal("write")
	}
	denied := readyRunner()
	denied.api["repos/owner/example-app"] = `{"permissions":{"admin":false,"push":false}}`
	if checkGitHubWrite(context.Background(), Input{Home: in.Home, Cwd: in.Cwd, Instance: in.Instance, Runner: denied}, layers).OK {
		t.Fatal("denied write")
	}
	if checkGitHubWrite(context.Background(), Input{Runner: readyRunner(), Cwd: in.Cwd}, layers).OK {
		t.Fatal("unknown write repo")
	}
	if checkGitHubWrite(context.Background(), Input{Home: in.Home, Cwd: in.Cwd, Instance: in.Instance, Runner: apiFailRunner{readyRunner()}}, layers).OK {
		t.Fatal("write read")
	}
	if !checkBaseBranch(context.Background(), in, layers).OK {
		t.Fatal("branch")
	}
	if checkBaseBranch(context.Background(), Input{Runner: readyRunner(), Cwd: in.Cwd}, layers).OK {
		t.Fatal("unknown branch repo")
	}
	if checkBaseBranch(context.Background(), Input{Home: in.Home, Cwd: in.Cwd, Instance: in.Instance, Runner: apiFailRunner{readyRunner()}}, layers).OK {
		t.Fatal("missing branch")
	}
}

func TestGitHubCIOffAndOn(t *testing.T) {
	t.Parallel()

	in, layers := checkFixture(t, "example-app-ci1111")
	off := checkGitHubCI(context.Background(), in, layers)
	if !off.OK || !strings.Contains(off.Detail, "no workflow") {
		t.Fatalf("ci off %#v", off)
	}
	hasFlow := readyRunner()
	hasFlow.api["repos/owner/example-app/actions/workflows"] = `{"workflows":[{"name":"CI","path":".github/workflows/ci.yml"}]}`
	reported := checkGitHubCI(context.Background(), Input{Home: in.Home, Cwd: in.Cwd, Instance: in.Instance, Runner: hasFlow}, layers)
	if !reported.OK || !strings.Contains(reported.Detail, "workflow CI") {
		t.Fatalf("ci present %#v", reported)
	}
	if checkGitHubCI(context.Background(), Input{Runner: readyRunner(), Cwd: in.Cwd}, layers).OK {
		t.Fatal("unknown ci repo")
	}
	if checkGitHubCI(context.Background(), Input{Home: in.Home, Cwd: in.Cwd, Instance: in.Instance, Runner: apiFailRunner{readyRunner()}}, layers).OK {
		t.Fatal("ci read")
	}

	on := config.Layers{Process: config.Process{BaseBranch: "main", CI: config.CI{Enabled: true, Workflow: "CI", Job: "check"}}}
	if checkGitHubCI(context.Background(), in, on).OK {
		t.Fatal("missing workflow")
	}
	ran := readyRunner()
	ran.api["repos/owner/example-app/actions/workflows"] = `{"workflows":[{"name":"CI","path":".github/workflows/ci.yml"}]}`
	assertCIOn(t, in, on, ran)
}

func assertCIOn(t *testing.T, in Input, on config.Layers, ran fakeRunner) {
	t.Helper()
	cases := []struct {
		runner proc.Runner
		ok     bool
	}{
		{ciRunRunner{fakeRunner: ran, runs: `[]`, jobs: `{"jobs":[{"name":"check"}]}`}, false},
		{ciRunRunner{fakeRunner: ran, failList: true}, false},
		{ciRunRunner{fakeRunner: ran, runs: `[{"databaseId":4}]`, jobs: `{"jobs":[{"name":"lint"}]}`}, false},
		{ciRunRunner{fakeRunner: ran, runs: `[{"databaseId":4}]`, failJobs: true}, false},
		{ciRunRunner{fakeRunner: ran, runs: `[{"databaseId":4}]`, jobs: `{"jobs":[{"name":"check"}]}`}, true},
	}
	for _, item := range cases {
		got := checkGitHubCI(context.Background(), Input{Home: in.Home, Cwd: in.Cwd, Instance: in.Instance, Runner: item.runner}, on)
		if got.OK != item.ok {
			t.Fatalf("ci on %#v", got)
		}
	}
}

type ciRunRunner struct {
	fakeRunner
	runs     string
	jobs     string
	failList bool
	failJobs bool
}

func (c ciRunRunner) Run(ctx context.Context, dir, name string, args ...string) (proc.Result, error) {
	if name == "gh" && len(args) > 0 && args[0] == "run" && len(args) > 1 && args[1] == "list" {
		if c.failList {
			return proc.Result{ExitCode: 1}, ferr.New(ferr.KindProcess, "gh")
		}
		return proc.Result{Stdout: c.runs}, nil
	}
	if name == "gh" && len(args) > 0 && args[0] == "run" && len(args) > 1 && args[1] == "view" {
		if c.failJobs {
			return proc.Result{ExitCode: 1}, ferr.New(ferr.KindProcess, "gh")
		}
		return proc.Result{Stdout: c.jobs}, nil
	}
	return c.fakeRunner.Run(ctx, dir, name, args...)
}

func TestLiveLayersAndComparisonGaps(t *testing.T) {
	t.Parallel()

	layers := config.Layers{SDLC: "local", Process: config.Process{BaseBranch: "main"}}
	if liveLayers(context.Background(), Input{}, instance.Record{}, layers, false).SDLC != "local" {
		t.Fatal("skipped")
	}
	checkout := initCheckRepo(t)
	in := Input{Cwd: checkout, Runner: mixCheck{readyRunner()}}
	live := liveLayers(context.Background(), in, instance.Record{}, layers, true)
	if live.SDLC == "local" || live.Process.BaseBranch != "main" {
		t.Fatalf("live %#v", live)
	}
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = checkout
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(checkout, ".fedor", "process.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".fedor/process.json")
	run("commit", "-m", "bad-process")
	run("push", "origin", "main")
	if liveLayers(context.Background(), in, instance.Record{Checkout: checkout}, layers, true).SDLC != "local" {
		t.Fatal("invalid process")
	}

	paths := home.New(t.TempDir())
	dir, err := instance.Create(paths, instance.Record{Name: "example-app-gap111", Repository: "owner/example-app", Checkout: checkout})
	if err != nil {
		t.Fatal(err)
	}
	if comparisonCurrent(context.Background(), in, instance.Record{Checkout: checkout}, dir, layers) {
		t.Fatal("missing check file")
	}
	if err := os.WriteFile(dir.SDLCCheck(), []byte(`{"digest":"abc","status":"valid"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if comparisonCurrent(context.Background(), Input{Cwd: t.TempDir(), Runner: readyRunner()}, instance.Record{}, dir, layers) {
		t.Fatal("empty digest")
	}
	if checkoutPath(Input{Cwd: "/cwd"}, instance.Record{}) != "/cwd" {
		t.Fatal("cwd")
	}
}

func TestJSONEmptyReport(t *testing.T) {
	t.Parallel()

	if len(JSON(Report{})) == 0 {
		t.Fatal("empty json")
	}
	bad := JSON(Report{Rules: []rules.Rule{{Value: make(chan int)}}})
	if string(bad) != `{"ok":false}` {
		t.Fatalf("bad json %s", bad)
	}
}

func TestCheckLanding(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	in, layers := checkFixture(t, "example-app-land")
	layers.Process.CI = config.CI{Enabled: true, Workflow: "ci.yml", Job: "test"}
	layers.Process.Landing.Method = "queue"
	runner := readyRunner()
	runner.api["repos/owner/example-app/actions/workflows"] = `{"workflows":[{"name":"Tests","path":".github/workflows/ci.yml"}]}`
	runner.base = map[string]string{".github/workflows/ci.yml": "on:\n  push:\n    branches: [main]\n"}
	in.Runner = runner
	absent := []rules.Rule{{Name: "nativeMergeQueue", State: rules.StateAbsent}}
	rec := instance.Record{Checkout: in.Cwd}
	items := checkLanding(ctx, in, rec, layers, absent)
	if len(items) != 1 || items[0].Name != "landing:queue-ci" || items[0].OK {
		t.Fatalf("%+v", items)
	}
	runner.base[".github/workflows/ci.yml"] = "on: push\n"
	if items = checkLanding(ctx, in, rec, layers, absent); len(items) != 1 || !items[0].OK {
		t.Fatalf("%+v", items)
	}
	if checkLanding(ctx, in, rec, layers, nil) != nil {
		t.Fatal("unread rules give no finding")
	}
}

// recordRunner answers with shared records and open issues.
type recordRunner struct {
	fakeRunner
	records [][2]string
	issues  string
	fails   string
}

func (r recordRunner) Run(ctx context.Context, dir, name string, args ...string) (proc.Result, error) {
	call := strings.Join(args, " ")
	if r.fails != "" && strings.Contains(call, r.fails) {
		return proc.Result{ExitCode: 1}, ferr.New(ferr.KindProcess, "refused")
	}
	text := ""
	switch args[0] {
	case "ls-remote":
		for _, item := range r.records {
			text += strings.ReplaceAll(item[0], "/", "-") + "\trefs/fedor/" + item[0] + "\n"
		}
	case "log":
		for _, item := range r.records {
			text += strings.ReplaceAll(item[0], "/", "-") + " " + item[1] + "\x00"
		}
	default:
		if strings.Contains(strings.Join(args, " "), "issues?state=open") {
			return proc.Result{Stdout: r.issues}, nil
		}
		return r.fakeRunner.Run(ctx, dir, name, args...)
	}
	return proc.Result{Stdout: text}, nil
}

func TestCheckInstances(t *testing.T) {
	t.Parallel()
	in, layers := checkFixture(t, "example-app-abc123")
	rec, _, err := instance.Load(in.Home, in.Instance)
	if err != nil {
		t.Fatal(err)
	}
	layers.Process.Labels.Claimed = "1. claimed"
	healthy := [][2]string{
		{"instances/a", `{"labels":["go"]}`},
		{"roles/general", `{"holder":"a"}`},
		{"roles/landing", `{"holder":"a"}`},
		{"roles/ingress", `{"holder":"a"}`},
		{"claims/12", `{"owner":"a"}`},
	}
	claimed := `[{"number":12,"state":"OPEN","labels":[{"name":"1. claimed"}]},{"number":13,"state":"OPEN","labels":[]}]`
	for _, item := range []struct {
		runner recordRunner
		bad    string
		detail string
	}{
		{recordRunner{issues: "[]"}, "", ""},
		{recordRunner{records: healthy, issues: claimed}, "", ""},
		{recordRunner{records: healthy[:3], issues: "[]"}, "instances", "ingress"},
		{recordRunner{records: append(healthy[1:4:4], [2]string{"instances/a", `{"labels":["ui"]}`}), issues: "[]"}, "instance-labels", "ui of a"},
		{recordRunner{records: healthy[:4], issues: claimed}, "claimed-issues", "#12"},
		{recordRunner{fails: "ls-remote"}, "instances", "could not be read"},
		{recordRunner{issues: "[]", fails: "/labels"}, "instance-labels", "could not be read"},
		{recordRunner{fails: "issues?state=open"}, "claimed-issues", "could not be read"},
	} {
		item.runner.fakeRunner = readyRunner()
		in.Runner = item.runner
		var bad []string
		for _, got := range checkInstances(context.Background(), in, rec, layers) {
			if !got.OK {
				bad = append(bad, got.Name+": "+got.Detail)
			}
		}
		text := strings.Join(bad, "\n")
		if (item.bad == "") != (text == "") || !strings.HasPrefix(text, item.bad) || !strings.Contains(text, item.detail) || len(bad) > 1 {
			t.Fatalf("%s: %s", item.bad, text)
		}
	}
}

func TestCheckSources(t *testing.T) {
	t.Parallel()
	dir, err := instance.Create(home.New(t.TempDir()), instance.Record{Name: "example-app-a", Repository: "owner/example-app"})
	if err != nil {
		t.Fatal(err)
	}
	var layers config.Layers
	if checkSources(dir, layers, true) != nil || checkSources(dir, layers, false) != nil {
		t.Fatal("no source is on")
	}
	layers.InstanceIngress.Sentry.Enabled, layers.InstanceIngress.Aikido.Enabled = true, true
	layers.RepoIngress.Aikido.RepoName = "example-app"
	state := ingress.State{Sources: map[string]ingress.Source{"aikido": {Problem: "no login"}}}
	if err := ingress.Save(dir.Ingress(), state); err != nil {
		t.Fatal(err)
	}
	items := checkSources(dir, layers, true)
	if len(items) != 2 || items[0].OK || !strings.Contains(items[0].Detail, "sentry.org") || items[1].OK || !strings.Contains(items[1].Fix, "MCP server of Aikido") {
		t.Fatal(items)
	}
	if err := os.WriteFile(dir.Ingress(), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if items := checkSources(dir, layers, true); len(items) != 1 || items[0].OK {
		t.Fatal(items)
	}
}
