package settings

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/home"
	"github.com/hemantic/fedor-the-developer/internal/instance"
)

var day = time.Date(2026, 12, 26, 1, 0, 0, 0, time.UTC)

func newDir(t *testing.T) instance.Dir {
	t.Helper()
	dir, err := instance.Create(home.New(t.TempDir()), instance.Record{Name: "example-app-abc123", Repository: "owner/example-app", Checkout: t.TempDir()})
	must(t, err)
	return dir
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func text(path string) string {
	data, _ := os.ReadFile(path)
	return string(data)
}

func TestApplyAndUndo(t *testing.T) {
	t.Parallel()
	dir := newDir(t)
	must(t, os.WriteFile(dir.ServiceJSON(), []byte(`{"retries":{"agent-run":{"count":4}}}`), 0o644))
	must(t, os.WriteFile(dir.Agents(), []byte("Mine."), 0o644))
	before := text(dir.ServiceJSON())
	if _, ok := Latest(dir); ok {
		t.Fatal("history")
	}
	must(t, Apply(dir, Change{At: day, By: ByPerson, Changed: []string{"retries"}}, func() error {
		return Merge(dir.ServiceJSON(), map[string]any{"retries": map[string]any{"agent-run": map[string]any{"firstPauseMin": 1}}, "maxSlots": 2})
	}))
	if got := strings.Join(strings.Fields(text(dir.ServiceJSON())), ""); got != `{"maxSlots":2,"retries":{"agent-run":{"count":4,"firstPauseMin":1}}}` {
		t.Fatal(got)
	}
	must(t, Apply(dir, Change{At: day.Add(time.Hour), By: BySelfHeal, Changed: []string{"notes", "model"}}, func() error {
		must(t, os.WriteFile(dir.Notes(), []byte("note"), 0o644))
		return Merge(dir.HarnessJSON(), map[string]any{"model": "m"})
	}))
	last, ok := Latest(dir)
	if !ok || last.By != BySelfHeal || len(List(dir)) != 2 {
		t.Fatalf("%+v", last)
	}
	must(t, Undo(dir, last))
	if text(dir.Notes()) != "" || text(dir.HarnessJSON()) != "" {
		t.Fatal("not taken back")
	}
	if kept := text(filepath.Join(root(dir), last.ID, undoneDir, "notes.md")); kept != "note" {
		t.Fatal("the replaced files are not kept")
	}
	last, _ = Latest(dir)
	must(t, Undo(dir, last))
	if text(dir.ServiceJSON()) != before || text(dir.Agents()) != "Mine." {
		t.Fatal(text(dir.ServiceJSON()))
	}
	if _, ok := Latest(dir); ok || !List(dir)[0].Undone {
		t.Fatal("everything is taken back")
	}
}

func TestRefusedChangeLeavesNothing(t *testing.T) {
	t.Parallel()
	dir := newDir(t)
	for name, edit := range map[string]func() error{
		"edit":  func() error { return errors.New("no") },
		"value": func() error { return Merge(dir.ServiceJSON(), map[string]any{"maxSlotz": 1}) },
	} {
		if err := Apply(dir, Change{At: day}, edit); err == nil {
			t.Fatal(name)
		}
		if _, err := os.Stat(dir.ServiceJSON()); err == nil {
			t.Fatal(name + " left a file")
		}
		if entries, _ := os.ReadDir(root(dir)); len(entries) != 0 {
			t.Fatal(name + " left an entry")
		}
	}
	must(t, os.WriteFile(dir.ServiceJSON(), []byte("{"), 0o644))
	if Merge(dir.ServiceJSON(), nil) != nil || Merge(dir.ServiceJSON(), map[string]any{"maxSlots": 1}) == nil {
		t.Fatal("broken file")
	}
}

func TestFilesInTheWay(t *testing.T) {
	t.Parallel()
	noop := func() error { return nil }
	dir := newDir(t)
	must(t, os.Mkdir(dir.ServiceJSON(), 0o755))
	if Apply(dir, Change{At: day}, noop) == nil {
		t.Fatal("a directory instead of a file")
	}

	dir = newDir(t)
	must(t, os.MkdirAll(dir.History(), 0o755))
	must(t, os.WriteFile(root(dir), nil, 0o644))
	if Apply(dir, Change{At: day}, noop) == nil {
		t.Fatal("no place for the history")
	}

	dir = newDir(t)
	// The edit leaves a directory with files, so the old state cannot return.
	if Apply(dir, Change{At: day}, func() error { return os.MkdirAll(filepath.Join(dir.ServiceJSON(), "x"), 0o755) }) == nil {
		t.Fatal("restore")
	}

	dir = newDir(t)
	must(t, Apply(dir, Change{At: day}, noop))
	last, _ := Latest(dir)
	must(t, os.MkdirAll(filepath.Join(dir.HarnessJSON(), "x"), 0o755))
	if Undo(dir, last) == nil {
		t.Fatal("the present files cannot be kept")
	}
	must(t, os.RemoveAll(dir.HarnessJSON()))
	saved := filepath.Join(root(dir), last.ID, "harness.json")
	must(t, os.MkdirAll(saved, 0o755))
	if Undo(dir, last) == nil {
		t.Fatal("the earlier files cannot be read")
	}
}

func TestUndoCoversTheSources(t *testing.T) {
	t.Parallel()
	dir := newDir(t)
	on := func() error {
		return Merge(dir.IngressJSON(), map[string]any{"sentry": map[string]any{"enabled": true}})
	}
	must(t, Apply(dir, Change{At: day, Changed: []string{"sources"}}, on))
	last, _ := Latest(dir)
	must(t, Undo(dir, last))
	if text(dir.IngressJSON()) != "" {
		t.Fatal("the source is still on")
	}
	// An entry of an earlier version says nothing about the sources.
	must(t, Apply(dir, Change{At: day.Add(time.Hour), Changed: []string{"model"}}, on))
	last, _ = Latest(dir)
	last.Kept = nil
	must(t, Undo(dir, last))
	if text(dir.IngressJSON()) == "" {
		t.Fatal("the undo removed settings that it did not keep")
	}
}
