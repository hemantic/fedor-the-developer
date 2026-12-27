package home

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
)

func TestPaths(t *testing.T) {
	t.Parallel()

	root := filepath.Join("tmp", "fedor-home")
	p := New(root)
	if p.Machine() != filepath.Join(root, "machine") {
		t.Fatalf("machine %q", p.Machine())
	}
	if p.MachineMetrics() != filepath.Join(root, "machine", "metrics") {
		t.Fatalf("metrics %q", p.MachineMetrics())
	}
	if p.App() != filepath.Join(root, "app") {
		t.Fatalf("app %q", p.App())
	}
	if p.LegacyWorktrees() != filepath.Join(root, "worktrees") {
		t.Fatalf("worktrees %q", p.LegacyWorktrees())
	}
	if p.Instance("example-app-7f3a2c") != filepath.Join(root, "example-app-7f3a2c") {
		t.Fatalf("instance %q", p.Instance("example-app-7f3a2c"))
	}
}

func TestDefaultRoot(t *testing.T) {
	root, err := DefaultRoot()
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(root) != dirName {
		t.Fatalf("root %q", root)
	}

	old := userHomeDir
	t.Cleanup(func() { userHomeDir = old })
	userHomeDir = func() (string, error) {
		return "", os.ErrNotExist
	}
	if _, err := DefaultRoot(); !ferr.IsKind(err, ferr.KindIO) {
		t.Fatalf("missing home: %v", err)
	}
}

func TestWritableAndReserved(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	p := New(filepath.Join(dir, "home"))
	if err := p.Writable(); err != nil {
		t.Fatal(err)
	}

	empty := New("")
	if err := empty.EnsureRoot(); !ferr.IsKind(err, ferr.KindConfig) {
		t.Fatalf("empty root: %v", err)
	}

	file := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	blocked := New(file)
	if err := blocked.Writable(); !ferr.IsKind(err, ferr.KindIO) {
		t.Fatalf("blocked: %v", err)
	}

	if !Reserved("machine") || !Reserved("app") || !Reserved("worktrees") {
		t.Fatal("reserved names")
	}
	if Reserved("example-app-7f3a2c") {
		t.Fatal("instance is not reserved")
	}
}

func TestWritableProbeWriteFailure(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	p := New(dir)
	if err := os.Mkdir(filepath.Join(dir, ".write-probe"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := p.Writable(); !ferr.IsKind(err, ferr.KindIO) {
		t.Fatalf("probe write: %v", err)
	}
}

func TestWritableRemoveFailure(t *testing.T) {
	old := removeFile
	t.Cleanup(func() { removeFile = old })
	removeFile = func(string) error { return os.ErrPermission }
	if err := New(t.TempDir()).Writable(); !ferr.IsKind(err, ferr.KindIO) {
		t.Fatalf("expected remove failure, got %v", err)
	}
}
