package registry

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hemantic/fedor-the-developer/internal/home"
	"github.com/hemantic/fedor-the-developer/internal/sdlc"
)

func TestFirstRunIsConsumedOnce(t *testing.T) {
	t.Parallel()
	paths := home.New(t.TempDir())
	if err := os.MkdirAll(paths.Machine(), 0o755); err != nil {
		t.Fatal(err)
	}
	if len(LoadFirstRuns(paths)) != 0 {
		t.Fatal("a choice without a file")
	}
	if err := os.WriteFile(filepath.Join(paths.Machine(), FirstRunFile), []byte(`{"1":"recorded","2":"recorded"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ConsumeFirstRun(paths, "1"); err != nil {
		t.Fatal(err)
	}
	if runs := LoadFirstRuns(paths); runs["1"] != sdlc.AuthConsumed || runs["2"] != sdlc.AuthRecorded {
		t.Fatalf("%v", runs)
	}
}

func TestInventoryRoundTrip(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "inventory.json")
	pass := Inventory{Repository: "1", Issues: map[string]Disposition{}}
	pass.Set("12", PassPending, "")
	pass.Set("13", PassUnchecked, "down")
	pass.Set("14", PassSkipped, "closed")
	if err := SaveInventory(path, pass); err != nil {
		t.Fatal(err)
	}
	got, err := LoadInventory(path)
	if err != nil || !got.Waits("12") || !got.Waits("13") || got.Waits("14") || got.Waits("15") || got.Issues["14"].Reason != "closed" {
		t.Fatalf("%+v %v", got, err)
	}
}
