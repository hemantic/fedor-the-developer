package instance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/home"
)

func TestNewNameAndPaths(t *testing.T) {
	t.Parallel()

	name, err := NewName("Owner/Example-App.git")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(name, "example-app-") {
		t.Fatalf("name %q", name)
	}
	if _, err := NewName("   "); !ferr.IsKind(err, ferr.KindConfig) {
		t.Fatalf("empty repo: %v", err)
	}

	dir := Dir{Home: home.New("/fedor"), Name: "example-app-7f3a2c"}
	want := map[string]string{
		dir.Root():              "/fedor/example-app-7f3a2c",
		dir.InstanceJSON():      "instance.json",
		dir.ServiceJSON():       filepath.Join("settings", "service.json"),
		dir.HarnessJSON():       "harness.json",
		dir.IngressJSON():       "ingress.json",
		dir.Agents():            "AGENTS.md",
		dir.Notes():             "notes.md",
		dir.Secrets():           "secrets.env",
		dir.History():           "history",
		dir.State():             "state",
		dir.Logs():              "logs",
		dir.Worktrees():         "worktrees",
		dir.Metrics():           "current.prom",
		dir.BranchRules():       "branch-rules.json",
		dir.SDLCCheck():         "sdlc-check.json",
		dir.Retries():           "retries.json",
		dir.Lock():              "lock.json",
		dir.Queue():             "queue.json",
		dir.Slots():             "slots.json",
		dir.Policy():            "policy.json",
		dir.Halt():              "halt.json",
		dir.Heartbeat():         "heartbeat.json",
		dir.Claiming():          "claiming.json",
		dir.HarnessPause():      "harness-pause.json",
		dir.LiveProcess():       "live-process",
		dir.StateLock():         "state.lock",
		dir.Repair():            "sdlc-repair.json",
		dir.Heal():              "self-heal.json",
		dir.Compare():           "sdlc-compare.json",
		dir.Skipped():           "skipped.json",
		dir.Recovery():          "recovery.json",
		dir.Inventory():         "inventory.json",
		dir.Ingress():           "ingress.json",
		dir.IngressHold():       "ingress.hold",
		dir.SourceDir("sentry"): "ingress/sentry",
		dir.IngressLock():       "ingress-lock.json",
		dir.Process():           "process.json",
		dir.Counters():          "metrics.json",
		dir.LockHold():          "lock.hold",
	}
	if dir.Root() != want[dir.Root()] {
		t.Fatalf("root %q", dir.Root())
	}
	for path, suffix := range want {
		if path == dir.Root() {
			continue
		}
		if !strings.HasSuffix(path, suffix) {
			t.Fatalf("%q missing suffix %q", path, suffix)
		}
	}
}

func TestCreateAndLoad(t *testing.T) {
	t.Parallel()

	paths := home.New(t.TempDir())
	checkout := t.TempDir()
	if _, err := Create(paths, Record{}); !ferr.IsKind(err, ferr.KindConfig) {
		t.Fatalf("empty name: %v", err)
	}
	if _, err := Create(paths, Record{Name: "machine"}); !ferr.IsKind(err, ferr.KindConfig) {
		t.Fatalf("reserved: %v", err)
	}

	rec := Record{Name: "example-app-aaaaaa", Repository: "owner/example-app", Checkout: checkout, DispatcherVersion: "dev"}
	dir, err := Create(paths, rec)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir.Secrets())
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("secrets mode %o", info.Mode().Perm())
	}
	if _, err := Create(paths, rec); !ferr.IsKind(err, ferr.KindConflict) {
		t.Fatalf("duplicate: %v", err)
	}
	loaded, _, err := Load(paths, rec.Name)
	if err != nil || loaded.Repository != rec.Repository {
		t.Fatalf("loaded %#v %v", loaded, err)
	}
	if _, _, err := Load(paths, "missing"); !ferr.IsKind(err, ferr.KindNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

func TestListAndSelect(t *testing.T) {
	t.Parallel()

	paths := home.New(t.TempDir())
	checkout := t.TempDir()
	other := t.TempDir()
	first := Record{Name: "example-app-aaaaaa", Repository: "owner/example-app", Checkout: checkout}
	second := Record{Name: "example-app-bbbbbb", Repository: "other/example-app", Checkout: other}
	dir, err := Create(paths, first)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Create(paths, second); err != nil {
		t.Fatal(err)
	}
	list, err := List(paths)
	if err != nil || len(list) != 2 {
		t.Fatalf("list %#v %v", list, err)
	}

	got, _, err := Select(paths, first.Name, checkout)
	if err != nil || got.Name != first.Name {
		t.Fatalf("select name %#v %v", got, err)
	}
	if _, _, err := Select(paths, "nope", checkout); !ferr.IsKind(err, ferr.KindNotFound) {
		t.Fatalf("unknown instance: %v", err)
	}
	got, _, err = Select(paths, "", checkout)
	if err != nil || got.Name != first.Name {
		t.Fatalf("select checkout %#v %v", got, err)
	}
	worktree := filepath.Join(dir.Worktrees(), "12-fix")
	if err := os.MkdirAll(worktree, 0o755); err != nil {
		t.Fatal(err)
	}
	got, _, err = Select(paths, "", worktree)
	if err != nil || got.Name != first.Name {
		t.Fatalf("select worktree %#v %v", got, err)
	}
	if _, _, err := Select(paths, "", t.TempDir()); !ferr.IsKind(err, ferr.KindNotFound) {
		t.Fatalf("no match: %v", err)
	}
}

func TestSelectAmbiguousCheckout(t *testing.T) {
	t.Parallel()

	paths := home.New(t.TempDir())
	checkout := t.TempDir()
	for _, name := range []string{"example-app-111111", "example-app-222222"} {
		if _, err := Create(paths, Record{Name: name, Checkout: checkout, Repository: "owner/example-app"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := Select(paths, "", checkout); !ferr.IsKind(err, ferr.KindConflict) {
		t.Fatalf("ambiguous: %v", err)
	}
}

func TestListMissingHomeAndBadJSON(t *testing.T) {
	t.Parallel()

	missing := home.New(filepath.Join(t.TempDir(), "absent"))
	list, err := List(missing)
	if err != nil || len(list) != 0 {
		t.Fatalf("missing home %#v %v", list, err)
	}

	paths := home.New(t.TempDir())
	if err := os.MkdirAll(filepath.Join(paths.Root, "broken"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(paths.Root, "broken", "instance.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := List(paths); !ferr.IsKind(err, ferr.KindConfig) {
		t.Fatalf("bad json: %v", err)
	}

	fileHome := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(fileHome, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := List(home.New(fileHome)); !ferr.IsKind(err, ferr.KindIO) {
		t.Fatalf("file home: %v", err)
	}
}

func TestLoadUnreadableAndEmptyName(t *testing.T) {
	t.Parallel()

	paths := home.New(t.TempDir())
	dir := Dir{Home: paths, Name: "example-app-cccccc"}
	if err := os.MkdirAll(dir.Root(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir.InstanceJSON(), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(paths, dir.Name); !ferr.IsKind(err, ferr.KindIO) {
		t.Fatalf("unreadable: %v", err)
	}

	ok := Dir{Home: paths, Name: "example-app-dddddd"}
	if err := os.MkdirAll(ok.Root(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ok.InstanceJSON(), []byte(`{"repository":"owner/example-app"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	rec, _, err := Load(paths, ok.Name)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Name != ok.Name {
		t.Fatalf("filled name %q", rec.Name)
	}
}

func TestListSkipsNonInstances(t *testing.T) {
	t.Parallel()

	paths := home.New(t.TempDir())
	if err := os.MkdirAll(paths.LegacyWorktrees(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(paths.Root, "notes-only"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(paths.Root, "readme.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	list, err := List(paths)
	if err != nil || len(list) != 0 {
		t.Fatalf("list %#v %v", list, err)
	}
}

func TestNewNameRandAndSlug(t *testing.T) {
	old := randRead
	t.Cleanup(func() { randRead = old })
	randRead = func([]byte) (int, error) { return 0, os.ErrPermission }
	if _, err := NewName("example-app"); !ferr.IsKind(err, ferr.KindIO) {
		t.Fatalf("rand: %v", err)
	}
	randRead = old
	name, err := NewName("Owner/Ex ample_App.git")
	if err != nil || !strings.HasPrefix(name, "ex-ample-app-") {
		t.Fatalf("slug %q %v", name, err)
	}
}

func TestCreateBlockedPath(t *testing.T) {
	t.Parallel()

	paths, dir := preparedDir(t, "example-app-blk111")
	if err := os.WriteFile(dir.Settings(), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Create(paths, Record{Name: dir.Name, Declined: []string{"ci"}}); !ferr.IsKind(err, ferr.KindIO) {
		t.Fatalf("mkdir: %v", err)
	}
}

func TestCreateFileConflicts(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		path func(Dir) string
	}{
		{"example-app-ag1111", func(d Dir) string { return d.Agents() }},
		{"example-app-nt1111", func(d Dir) string { return d.Notes() }},
		{"example-app-sc1111", func(d Dir) string { return d.Secrets() }},
	} {
		paths, dir := preparedDir(t, tc.name)
		if err := os.Mkdir(tc.path(dir), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := Create(paths, Record{Name: dir.Name}); !ferr.IsKind(err, ferr.KindIO) {
			t.Fatalf("%s: %v", tc.name, err)
		}
	}
}

func TestWriteHelpersFail(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	if err := writeJSONFile(filepath.Join(dir, "bad.json"), make(chan int)); !ferr.IsKind(err, ferr.KindIO) {
		t.Fatalf("marshal: %v", err)
	}
	asDir := filepath.Join(dir, "as-dir.json")
	if err := os.Mkdir(asDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeJSONFile(asDir, Record{Name: "x"}); !ferr.IsKind(err, ferr.KindIO) {
		t.Fatalf("write json: %v", err)
	}
	if err := writeEmpty(asDir); !ferr.IsKind(err, ferr.KindIO) {
		t.Fatalf("write empty: %v", err)
	}
}

func preparedDir(t *testing.T, name string) (home.Paths, Dir) {
	t.Helper()
	paths := home.New(t.TempDir())
	if err := paths.EnsureRoot(); err != nil {
		t.Fatal(err)
	}
	dir := Dir{Home: paths, Name: name}
	if err := os.MkdirAll(dir.Root(), 0o755); err != nil {
		t.Fatal(err)
	}
	return paths, dir
}

func TestSelectListError(t *testing.T) {
	t.Parallel()

	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Select(home.New(file), "", t.TempDir()); !ferr.IsKind(err, ferr.KindIO) {
		t.Fatalf("select list: %v", err)
	}
}

func TestCreateJSONWriteFailure(t *testing.T) {
	old := writeJSON
	t.Cleanup(func() { writeJSON = old })
	writeJSON = func(string, any) error { return ferr.New(ferr.KindIO, "write failed") }
	if _, err := Create(home.New(t.TempDir()), Record{Name: "example-app-wj1111"}); !ferr.IsKind(err, ferr.KindIO) {
		t.Fatalf("json write: %v", err)
	}
}

func TestCreateHomeFailure(t *testing.T) {
	t.Parallel()

	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Create(home.New(file), Record{Name: "example-app-eeeeee"}); !ferr.IsKind(err, ferr.KindIO) {
		t.Fatalf("home failure: %v", err)
	}
}

func TestSaveKeepsDeclinedLabels(t *testing.T) {
	t.Parallel()
	dir := Dir{Home: home.Paths{Root: t.TempDir()}, Name: "example-app-aaa111"}
	if filepath.Dir(dir.Setup()) != dir.State() || filepath.Dir(dir.ServiceState()) != dir.State() {
		t.Fatal("state files")
	}
	if err := os.MkdirAll(filepath.Dir(dir.InstanceJSON()), 0o755); err != nil {
		t.Fatal(err)
	}
	rec := Record{Name: dir.Name, Declined: []string{DeclinedLabels}}
	if err := Save(dir, rec); err != nil || !rec.NoLabels() {
		t.Fatal(err)
	}
}
