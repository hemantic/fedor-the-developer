package config

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/home"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/proc"
)

func TestCatalogOwners(t *testing.T) {
	t.Parallel()

	seen := map[string]Owner{}
	for _, setting := range Catalog() {
		if setting.Key == "" || setting.Owner == "" || setting.File == "" {
			t.Fatalf("setting has no owner: %#v", setting)
		}
		if prev, ok := seen[setting.Key]; ok {
			t.Fatalf("setting %q has two owners: %s and %s", setting.Key, prev, setting.Owner)
		}
		seen[setting.Key] = setting.Owner
		owner, ok := OwnerOf(setting.Key)
		if !ok || owner != setting.Owner {
			t.Fatalf("OwnerOf(%q) = %q %v", setting.Key, owner, ok)
		}
	}
	if _, ok := OwnerOf("missing"); ok {
		t.Fatal("unknown key")
	}
}

func TestLoadDefaults(t *testing.T) {
	t.Parallel()

	layers, err := Load(Source{})
	if err != nil {
		t.Fatal(err)
	}
	if layers.Process.BaseBranch != "main" {
		t.Fatalf("base %q", layers.Process.BaseBranch)
	}
	if layers.Process.CI.Enabled {
		t.Fatal("CI should default off")
	}
	if layers.Process.Labels.Go != "go" {
		t.Fatalf("go label %q", layers.Process.Labels.Go)
	}
	if layers.Harness.Kind != "cursor-cli" {
		t.Fatalf("kind %q", layers.Harness.Kind)
	}
	if layers.Service.Retries.AgentRun.Count == nil || *layers.Service.Retries.AgentRun.Count != 10 {
		t.Fatalf("filled retries %#v", layers.Service.Retries.AgentRun)
	}
	missing := NamesInSDLC(layers.SDLC, layers.Process)
	if len(missing) != 0 {
		t.Fatalf("default pair missing names %v", missing)
	}
}

func TestLoadRepositoryAndInstance(t *testing.T) {
	t.Parallel()

	checkout := t.TempDir()
	if err := os.MkdirAll(filepath.Join(checkout, ".fedor"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(checkout, "SDLC.md"), []byte("branch from develop with ready-for-dev\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	process := `{
  "baseBranch": "develop",
  "labels": { "go": "ready-for-dev" }
}`
	if err := os.WriteFile(filepath.Join(checkout, ".fedor", "process.json"), []byte(process), 0o644); err != nil {
		t.Fatal(err)
	}

	paths := home.New(t.TempDir())
	dir, err := instance.Create(paths, instance.Record{Name: "example-app-abc123", Checkout: checkout, Repository: "owner/example-app"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir.ServiceJSON(), []byte(`{"maxSlots": 2}`), 0o644); err != nil {
		t.Fatal(err)
	}

	layers, err := Load(Source{Checkout: checkout, Instance: dir})
	if err != nil {
		t.Fatal(err)
	}
	if layers.Process.BaseBranch != "develop" {
		t.Fatalf("base %q", layers.Process.BaseBranch)
	}
	if layers.Process.Labels.Go != "ready-for-dev" {
		t.Fatalf("label %q", layers.Process.Labels.Go)
	}
	if layers.Process.Labels.Blocked != "blocked" {
		t.Fatalf("default blocked %q", layers.Process.Labels.Blocked)
	}
	if layers.Service.MaxSlots != 2 {
		t.Fatalf("maxSlots %d", layers.Service.MaxSlots)
	}
	if layers.Service.AccessTTLMs != 60000 {
		t.Fatalf("access ttl %d", layers.Service.AccessTTLMs)
	}
	if layers.Service.Retries.Default.Count == nil || *layers.Service.Retries.Default.Count != 10 {
		t.Fatalf("retry default %#v", layers.Service.Retries.Default)
	}
}

func TestLoadRejectsUnknownWrongLayerAndBadValues(t *testing.T) {
	t.Parallel()

	checkout := t.TempDir()
	if err := os.MkdirAll(filepath.Join(checkout, ".fedor"), 0o755); err != nil {
		t.Fatal(err)
	}

	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(checkout, ".fedor", name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write("process.json", `{"unknownThing": true}`)
	if _, err := Load(Source{Checkout: checkout}); !ferr.IsKind(err, ferr.KindConfig) {
		t.Fatalf("unknown: %v", err)
	}

	write("process.json", `{"maxSlots": 3}`)
	if _, err := Load(Source{Checkout: checkout}); !ferr.IsKind(err, ferr.KindConfig) {
		t.Fatalf("wrong layer: %v", err)
	}

	write("process.json", `{"baseBranch": ""}`)
	if _, err := Load(Source{Checkout: checkout}); !ferr.IsKind(err, ferr.KindConfig) {
		t.Fatalf("empty branch: %v", err)
	}

	write("process.json", `{"labels": {"go": ""}}`)
	if _, err := Load(Source{Checkout: checkout}); !ferr.IsKind(err, ferr.KindConfig) {
		t.Fatalf("empty label: %v", err)
	}

	write("process.json", `{"ci": {"enabled": true}}`)
	if _, err := Load(Source{Checkout: checkout}); !ferr.IsKind(err, ferr.KindConfig) {
		t.Fatalf("ci names: %v", err)
	}

	write("process.json", `{"landing": {"method": "native"}}`)
	if _, err := Load(Source{Checkout: checkout}); !ferr.IsKind(err, ferr.KindConfig) {
		t.Fatalf("landing method: %v", err)
	}

	write("process.json", `{"landing": {"mode": "maybe"}}`)
	if _, err := Load(Source{Checkout: checkout}); !ferr.IsKind(err, ferr.KindConfig) {
		t.Fatalf("landing mode: %v", err)
	}

	write("process.json", `{"baseBranch": "main"}{"extra": true}`)
	if _, err := Load(Source{Checkout: checkout}); !ferr.IsKind(err, ferr.KindConfig) {
		t.Fatalf("trailing: %v", err)
	}

	write("process.json", `{`)
	if _, err := Load(Source{Checkout: checkout}); !ferr.IsKind(err, ferr.KindConfig) {
		t.Fatalf("invalid json: %v", err)
	}
}

func TestLoadHarnessKindAndUnreadable(t *testing.T) {
	t.Parallel()

	paths := home.New(t.TempDir())
	dir, err := instance.Create(paths, instance.Record{Name: "example-app-fff111", Checkout: t.TempDir(), Repository: "owner/example-app"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir.HarnessJSON(), []byte(`{"kind": "cursor-sdk"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(Source{Instance: dir}); !ferr.IsKind(err, ferr.KindConfig) {
		t.Fatalf("sdk: %v", err)
	}

	if err := os.Remove(dir.HarnessJSON()); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir.HarnessJSON(), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(Source{Instance: dir}); !ferr.IsKind(err, ferr.KindIO) {
		t.Fatalf("unreadable: %v", err)
	}
}

func TestNamesInSDLCAndFileOwner(t *testing.T) {
	t.Parallel()

	process := Process{BaseBranch: "develop", Labels: Labels{Go: "ready-for-dev"}, CI: CI{Enabled: true, Workflow: "Tests", Job: "test"}}
	missing := NamesInSDLC("no names here", process)
	if len(missing) == 0 {
		t.Fatal("expected missing names")
	}
	if fileOwner("nope", false) != "" {
		t.Fatal("unknown file")
	}
	if fileOwner("ingress.json", true) != OwnerInstanceIngress {
		t.Fatal("instance ingress")
	}
}

func TestLoadDefaultReadErrorsAndOwners(t *testing.T) {
	old := readDefault
	t.Cleanup(func() { readDefault = old })
	readDefault = func(string) ([]byte, error) { return nil, os.ErrNotExist }
	if _, err := Load(Source{}); !ferr.IsKind(err, ferr.KindIO) {
		t.Fatalf("defaults: %v", err)
	}
	for _, fail := range []string{"process.json", "project.json", "ingress.json", "service.json", "harness.json", "instance-ingress.json"} {
		readDefault = func(name string) ([]byte, error) {
			if name == fail {
				return nil, os.ErrNotExist
			}
			return old(name)
		}
		if _, err := Load(Source{}); !ferr.IsKind(err, ferr.KindIO) {
			t.Fatalf("%s default: %v", fail, err)
		}
	}

	if fileOwner("project.json", false) != OwnerProject {
		t.Fatal("project")
	}
	if fileOwner("ingress.json", false) != OwnerRepoIngress {
		t.Fatal("repo ingress")
	}
	if fileOwner("service.json", true) != OwnerService {
		t.Fatal("service")
	}
	if fileOwner("harness.json", true) != OwnerHarness {
		t.Fatal("harness")
	}
}

func TestLoadCIOnAndUnreadableProject(t *testing.T) {
	t.Parallel()

	checkout := t.TempDir()
	if err := os.MkdirAll(filepath.Join(checkout, ".fedor"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := `{"ci":{"enabled":true,"workflow":"Tests","job":"test"}}`
	if err := os.WriteFile(filepath.Join(checkout, ".fedor", "process.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	layers, err := Load(Source{Checkout: checkout})
	if err != nil || !layers.Process.CI.Enabled {
		t.Fatalf("ci on %#v %v", layers.Process.CI, err)
	}
	if err := os.Mkdir(filepath.Join(checkout, ".fedor", "project.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(Source{Checkout: checkout}); !ferr.IsKind(err, ferr.KindIO) {
		t.Fatalf("project dir: %v", err)
	}
}

func TestLoadInstanceServiceUnreadable(t *testing.T) {
	t.Parallel()

	paths := home.New(t.TempDir())
	dir, err := instance.Create(paths, instance.Record{Name: "example-app-svc111", Checkout: t.TempDir(), Repository: "owner/example-app"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir.ServiceJSON(), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(Source{Instance: dir}); !ferr.IsKind(err, ferr.KindIO) {
		t.Fatalf("service dir: %v", err)
	}
}

func TestLoadRetriesOverrideAndRejects(t *testing.T) {
	t.Parallel()

	paths := home.New(t.TempDir())
	dir, err := instance.Create(paths, instance.Record{Name: "example-app-ret111", Checkout: t.TempDir(), Repository: "owner/example-app"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir.ServiceJSON(), []byte(`{"retries":{"ci-missing":{"count":5}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	layers, err := Load(Source{Instance: dir})
	if err != nil {
		t.Fatal(err)
	}
	if layers.Service.Retries.CIMissing.Count == nil || *layers.Service.Retries.CIMissing.Count != 5 {
		t.Fatalf("ci-missing %#v", layers.Service.Retries.CIMissing)
	}
	if layers.Service.Retries.Default.Count == nil || *layers.Service.Retries.Default.Count != 10 {
		t.Fatalf("default kept %#v", layers.Service.Retries.Default)
	}
	if layers.Service.Retries.AgentRun.FirstPauseMin == nil || *layers.Service.Retries.AgentRun.FirstPauseMin != 5 {
		t.Fatalf("inherited %#v", layers.Service.Retries.AgentRun)
	}
}

func TestLoadRetriesRejectsBadValues(t *testing.T) {
	t.Parallel()

	paths := home.New(t.TempDir())
	dir, err := instance.Create(paths, instance.Record{Name: "example-app-ret222", Checkout: t.TempDir(), Repository: "owner/example-app"})
	if err != nil {
		t.Fatal(err)
	}
	reject := func(body, label string) {
		t.Helper()
		if err := os.WriteFile(dir.ServiceJSON(), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(Source{Instance: dir}); !ferr.IsKind(err, ferr.KindConfig) {
			t.Fatalf("%s: %v", label, err)
		}
	}
	reject(`{"retries":{"default":{"count":-1,"firstPauseMin":5,"maxPauseMin":1440}}}`, "negative count")
	reject(`{"accessTtlMs":-1}`, "ttl")
	reject(`{"retries":{"default":{"count":10,"firstPauseMin":0,"maxPauseMin":1440}}}`, "pause")
	reject(`{"retries":{"default":{"count":10,"firstPauseMin":5,"maxPauseMin":0}}}`, "max pause")
	reject(`{"retries":{"agent-run":{"maxPauseMin":1441}}}`, "longer than a day")
	reject(`{"retries":{"default":{"count":10,"firstPauseMin":10,"maxPauseMin":5}}}`, "order")
	reject(`{"retries":{"agent-run":{"count":-2}}}`, "kind count")
	reject(`{"retries":{"unknown-kind":{"count":1}}}`, "unknown kind")
}

func TestValidateRetriesRequiredDefault(t *testing.T) {
	t.Parallel()

	if err := validateRetries(Service{}); err == nil {
		t.Fatal("empty default")
	}
	if cloneInt(nil) != nil {
		t.Fatal("nil clone")
	}
}

func TestLoadSDLCUnreadable(t *testing.T) {
	t.Parallel()

	checkout := t.TempDir()
	if err := os.Mkdir(filepath.Join(checkout, "SDLC.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(Source{Checkout: checkout}); !ferr.IsKind(err, ferr.KindIO) {
		t.Fatalf("sdlc dir: %v", err)
	}
}

type showRunner struct {
	files map[string]string
}

func (s showRunner) LookPath(string) (string, error) { return "git", nil }

func (s showRunner) Run(_ context.Context, _, name string, args ...string) (proc.Result, error) {
	if name == "git" && args[0] == "rev-parse" {
		if strings.HasPrefix(args[len(args)-1], "origin/main^") {
			return proc.Result{}, nil
		}
		return proc.Result{}, ferr.New(ferr.KindNotFound, "branch")
	}
	if args[0] == "ls-tree" {
		// The runner says which file it has and cannot read.
		return proc.Result{Stdout: s.files["ls-tree "+args[len(args)-1]]}, nil
	}
	if name != "git" || len(args) < 2 || args[0] != "show" {
		return proc.Result{}, ferr.New(ferr.KindProcess, "git")
	}
	text, ok := s.files[args[1]]
	if !ok {
		return proc.Result{}, ferr.New(ferr.KindNotFound, args[1])
	}
	return proc.Result{Stdout: text}, nil
}

func TestReadBasePair(t *testing.T) {
	t.Parallel()

	runner := showRunner{files: map[string]string{
		"origin/main:SDLC.md":             "sdlc",
		"origin/main:.fedor/process.json": "{}",
	}}
	sdlcText, processText, ok := ReadBasePair(context.Background(), runner, "/checkout", "main")
	if !ok || sdlcText != "sdlc" || processText != "{}" {
		t.Fatalf("pair %q %q %v", sdlcText, processText, ok)
	}
	if _, _, ok := ReadBasePair(context.Background(), runner, "/checkout", "develop"); ok {
		t.Fatal("missing branch")
	}
	if _, _, ok := ReadBasePair(context.Background(), nil, "/checkout", "main"); ok {
		t.Fatal("no runner")
	}
	defaults, process, ok := ReadBasePair(context.Background(), showRunner{}, "/checkout", "main")
	if !ok || !strings.Contains(defaults, "#") || !strings.Contains(process, "baseBranch") {
		t.Fatalf("missing files are the defaults: %q %q %v", defaults, process, ok)
	}
	if _, ok, _ := ReadBaseFile(context.Background(), nil, "/checkout", "main", "SDLC.md"); ok {
		t.Fatal("nil runner")
	}
	if _, ok, _ := ReadBaseFile(context.Background(), runner, "", "main", "SDLC.md"); ok {
		t.Fatal("empty checkout")
	}
}

func TestParseProcessOverDefaults(t *testing.T) {
	t.Parallel()
	process, err := ParseProcess(`{"baseBranch":"trunk"}`)
	if err != nil || process.BaseBranch != "trunk" || process.Labels.Go == "" {
		t.Fatalf("process %#v %v", process, err)
	}
	for _, text := range []string{"{", `{"baseBranch":7}`, `{"landing":{"method":"never"}}`} {
		if _, err := ParseProcess(text); err == nil {
			t.Fatal(text)
		}
	}
}

func TestLoadFromBaseBranch(t *testing.T) {
	t.Parallel()
	text := `{}`
	source := Source{Base: func(path string) (string, bool, error) { return text, path == ".fedor/project.json", nil }}
	if _, err := Load(source); err != nil {
		t.Fatal(err)
	}
	text = "{"
	if _, err := Load(source); err == nil {
		t.Fatal("bad project.json")
	}
}

func TestDefaultPairNeedsBothFiles(t *testing.T) {
	old := readDefault
	t.Cleanup(func() { readDefault = old })
	for _, missing := range []string{"SDLC.md", "process.json"} {
		readDefault = func(name string) ([]byte, error) {
			if name == missing {
				return nil, os.ErrNotExist
			}
			return old(name)
		}
		if _, _, err := DefaultPair(); err == nil {
			t.Fatal(missing)
		}
		if _, _, ok := ReadBasePair(context.Background(), showRunner{}, "/checkout", "main"); ok {
			t.Fatal(missing)
		}
	}
	if _, err := ParseProcess("{}"); err == nil {
		t.Fatal("no default process")
	}
}

func TestHarnessPermissionsAreChecked(t *testing.T) {
	t.Parallel()
	if validateHarness(Harness{Kind: "codex", Permissions: "root"}) == nil || validateHarness(Harness{Kind: "codex", Permissions: PermissionsFull}) != nil {
		t.Fatal("permissions")
	}
	if validateHarness(Harness{Kind: "codex", ReviewKind: "other"}) == nil || validateHarness(Harness{Kind: "codex", ReviewKind: "bb"}) != nil {
		t.Fatal("reviewKind")
	}
}

func TestReviewer(t *testing.T) {
	t.Parallel()
	own := Harness{Kind: "codex", Command: "/bin/codex", Model: "m1", ExtraArgs: []string{"--x"}}
	if got := own.Reviewer(); got.Command != "/bin/codex" || got.Model != "m1" {
		t.Fatalf("%+v", got)
	}
	own.ReviewKind, own.ReviewModel = "claude-code", "m2"
	if got := own.Reviewer(); got.Kind != "claude-code" || got.Command != "" || got.Model != "m2" || got.ExtraArgs != nil {
		t.Fatalf("%+v", got)
	}
}

// sources is the code of the program without the files under one directory.
func sources(t *testing.T, without string) string {
	t.Helper()
	paths, err := filepath.Glob("../*/*.go")
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") || strings.HasPrefix(path, without) {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		out.Write(data)
	}
	return out.String()
}

func TestAutomaticLandingNeedsItsLimits(t *testing.T) {
	t.Parallel()
	ci := `"ci":{"enabled":true,"workflow":"Tests","job":"check"},`
	for _, item := range []struct{ ci, ship, want string }{
		{"", "", "needs CI"},
		{ci, `"forbiddenPathPrefixes":[],"forbiddenPathExact":[],"forbiddenPathSubstrings":[],"uiPathPrefixes":[]`, "wait for a person"},
		{ci, `"forbiddenPathPrefixes":["config/"]`, "testPathPrefixes"},
		{ci, `"forbiddenPathPrefixes":["config/"],"testPathPrefixes":["tests/"]`, "dependencyFiles"},
		{ci, `"forbiddenPathPrefixes":["config/"],"testPathPrefixes":["tests/"],"dependencyFiles":["go.sum"]`, ""},
	} {
		process, err := ParseProcess(`{` + item.ci + `"landing":{"method":"queue","mode":"auto"},"ship":{` + item.ship + `}}`)
		if err == nil {
			err = validateProcess(process)
		}
		if item.want == "" && err != nil || item.want != "" && (err == nil || !strings.Contains(err.Error(), item.want)) {
			t.Fatalf("%s: %v", item.want, err)
		}
	}
}

// The starter files must stay valid when a setting goes away.
func TestStarterFilesAreValid(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../../templates/.fedor/process.json")
	if err != nil {
		t.Fatal(err)
	}
	if process, err := ParseProcess(string(data)); err != nil || validateProcess(process) != nil {
		t.Fatal(err)
	}
}

func TestReadBaseWithoutAPlace(t *testing.T) {
	t.Parallel()
	if _, ok, _ := ReadBaseFile(context.Background(), showRunner{}, "checkout", "", "SDLC.md"); ok {
		t.Fatal("no base branch")
	}
	if _, _, ok := ReadBasePair(context.Background(), showRunner{}, "checkout", ""); ok {
		t.Fatal("no base branch")
	}
	if _, _, ok := ReadPairAt(context.Background(), showRunner{}, "checkout", ""); ok {
		t.Fatal("no revision")
	}
	runner := showRunner{files: map[string]string{"origin/main:SDLC.md": "sdlc"}}
	if text, ok, _ := ReadBaseFile(context.Background(), runner, "checkout", "main", "SDLC.md"); !ok || text != "sdlc" {
		t.Fatalf("%q %v", text, ok)
	}
}

func TestIngressValues(t *testing.T) {
	t.Parallel()
	base := func(text string) func(string) (string, bool, error) {
		return func(path string) (string, bool, error) { return text, strings.HasSuffix(path, "ingress.json"), nil }
	}
	for _, text := range []string{`{"sentry":{"start":"always"}}`, `{"brokenBase":{"start":""}}`} {
		if _, err := Load(Source{Base: base(text)}); !ferr.IsKind(err, ferr.KindConfig) {
			t.Fatal(text, err)
		}
	}
	dir, err := instance.Create(home.New(t.TempDir()), instance.Record{Name: "example-app-a", Repository: "owner/example-app"})
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{`{"maxOpen":-1}`, `{"checkEveryMin":0}`} {
		if err := os.WriteFile(dir.IngressJSON(), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(Source{Instance: dir}); !ferr.IsKind(err, ferr.KindConfig) {
			t.Fatal(text, err)
		}
	}
}

func TestUnreadableFileIsNotAMissingOne(t *testing.T) {
	t.Parallel()
	runner := showRunner{files: map[string]string{"ls-tree SDLC.md": "SDLC.md\n"}}
	if _, ok, err := ReadBaseFile(context.Background(), runner, "checkout", "main", "SDLC.md"); ok || err == nil {
		t.Fatal("a file that cannot be read is missing")
	}
	if _, _, ok := ReadBasePair(context.Background(), runner, "checkout", "main"); ok {
		t.Fatal("the defaults replaced a file that cannot be read")
	}
	if _, err := Load(Source{Base: func(string) (string, bool, error) { return "", false, os.ErrPermission }}); err == nil {
		t.Fatal("the settings were read")
	}
}
