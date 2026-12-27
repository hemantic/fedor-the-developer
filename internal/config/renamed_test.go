package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hemantic/fedor-the-developer/internal/home"
	"github.com/hemantic/fedor-the-developer/internal/instance"
)

// The test brings its own table of renames. It does not run beside the others.
func TestRenamedSettings(t *testing.T) {
	defer func(own []rename) { renamed = own }(renamed)
	renamed = []rename{
		{OwnerService, "limits.places", "maxSlots"},
		{OwnerProcess, "trunk", "baseBranch"},
		{OwnerProcess, "merging.how", "landing.mode"},
		{OwnerProcess, "nowhere.at.all", "startCommand"},
	}
	checkout := t.TempDir()
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	process := filepath.Join(checkout, ".fedor", "process.json")
	write(process, `{"trunk":"develop","merging":{"how":"command"},"minVersion":"1.4.0"}`)
	dir, err := instance.Create(home.New(t.TempDir()), instance.Record{Name: "example-app-aaaaaa", Repository: "owner/example-app", Checkout: checkout})
	if err != nil {
		t.Fatal(err)
	}
	write(dir.ServiceJSON(), `{"limits":{"places":7}}`)
	layers, err := Load(Source{Checkout: checkout, Instance: dir})
	if err != nil {
		t.Fatal(err)
	}
	if layers.Process.BaseBranch != "develop" || layers.Process.Landing.Mode != "command" || layers.Service.MaxSlots != 7 {
		t.Fatalf("%+v", layers.Process)
	}
	if notes := strings.Join(layers.Outdated, "\n"); len(layers.Outdated) != 2 || !strings.Contains(notes, ".fedor/process.json: trunk is called baseBranch now") {
		t.Fatal(notes)
	}
	// The new name wins when a file has both.
	write(process, `{"trunk":"develop","baseBranch":"main"}`)
	if layers, err = Load(Source{Checkout: checkout}); err != nil || layers.Process.BaseBranch != "main" {
		t.Fatal(layers.Process.BaseBranch, err)
	}
	convertService(t, dir)
}

func convertService(t *testing.T, dir instance.Dir) {
	t.Helper()
	// An update converts the files of the instance, not those of the repository.
	if err := Convert(dir); err != nil {
		t.Fatal(err)
	}
	text, _ := os.ReadFile(dir.ServiceJSON())
	if !strings.Contains(string(text), `"maxSlots": 7`) || strings.Contains(string(text), "limits") {
		t.Fatal(string(text))
	}
	if err := os.WriteFile(dir.HarnessJSON(), []byte(`{"kind":"codex"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Convert(dir); err != nil {
		t.Fatal(err)
	}
}

func TestConvertFails(t *testing.T) {
	defer func(own []rename) { renamed = own }(renamed)
	renamed = []rename{{OwnerService, "places", "maxSlots"}}
	dir, err := instance.Create(home.New(t.TempDir()), instance.Record{Name: "example-app-aaaaaa", Repository: "owner/example-app", Checkout: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir.ServiceJSON(), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if Convert(dir) == nil {
		t.Fatal("no JSON")
	}
	if err := os.WriteFile(dir.ServiceJSON(), []byte(`{"places":7}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir.ServiceJSON()+".tmp", 0o755); err != nil {
		t.Fatal(err)
	}
	if Convert(dir) == nil {
		t.Fatal("not written")
	}
	if err := os.Remove(dir.ServiceJSON()); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir.ServiceJSON(), 0o755); err != nil {
		t.Fatal(err)
	}
	if Convert(dir) == nil {
		t.Fatal("not read")
	}
}

func TestMinimumVersionIsARelease(t *testing.T) {
	t.Parallel()
	layers, err := Load(Source{})
	if err != nil {
		t.Fatal(err)
	}
	for value, ok := range map[string]bool{"": true, "1.4.0": true, "1.4": false, "v1.4.0": false, "newest": false} {
		layers.Process.MinVersion = value
		if got := validateProcess(layers.Process) == nil; got != ok {
			t.Fatal(value, got)
		}
	}
}

func TestRetiredSettings(t *testing.T) {
	raw := map[string]any{"notifyHook": "say", "intakeTickIntervalMs": 5}
	notes := strings.Join(modern(OwnerService, raw), "; ")
	if len(raw) != 1 || raw["ingressTickIntervalMs"] != 5 || !strings.Contains(notes, "notifyHook has no effect") {
		t.Fatalf("%v %s", raw, notes)
	}
}
