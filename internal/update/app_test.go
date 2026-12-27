package update

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hemantic/fedor-the-developer/internal/home"
)

func TestVersions(t *testing.T) {
	t.Parallel()
	for _, item := range []struct {
		a, b  string
		older bool
	}{{"1.4.0", "1.4.1", true}, {"1.4.9", "1.4.10", true}, {"1.4.1", "1.4.1", false}, {"2.0.0", "1.9.9", false}, {"dev", "1.0.0", false}, {"1.0.0", "", false}} {
		if Older(item.a, item.b) != item.older {
			t.Fatal(item)
		}
	}
	for _, bad := range []string{"", "1.4", "1.4.x", "1.4.-1", "01.4.0", "dev-abc"} {
		if IsRelease(bad) {
			t.Fatal(bad)
		}
	}
}

func runsStarter(t *testing.T, paths home.Paths) {
	t.Helper()
	out, err := exec.Command(Starter(paths), "status").CombinedOutput()
	if err != nil || string(out) != "one status\n" {
		t.Fatal(string(out), err)
	}
}

func TestAdopt(t *testing.T) {
	t.Parallel()
	paths := home.New(filepath.Join(t.TempDir(), "it's home"))
	source := filepath.Join(t.TempDir(), "fedor")
	must(t, os.WriteFile(source, []byte("#!/bin/sh\necho one \"$@\"\n"), 0o755))
	if Running(paths, source) != "" {
		t.Fatal("nothing is installed")
	}
	first, err := Adopt(paths, source, "dev")
	must(t, err)
	if !strings.HasPrefix(first, "dev-") || Current(paths) != first || Previous(paths) != "" {
		t.Fatal(first, Current(paths))
	}
	if Running(paths, Program(paths, first)) != first || Running(paths, source) != "" {
		t.Fatal("the running version")
	}
	runsStarter(t, paths)
	// A build of a developer replaces another one. The installed file of the
	// first one does not change.
	must(t, os.WriteFile(source, []byte("#!/bin/sh\necho two\n"), 0o755))
	second, err := Adopt(paths, source, "dev")
	must(t, err)
	if second == first || Current(paths) != second || Previous(paths) != first {
		t.Fatal(second, Current(paths))
	}
	if again, err := Adopt(paths, source, "dev"); err != nil || again != second || Previous(paths) != first {
		t.Fatal(again, err)
	}
	if version, err := Adopt(paths, Program(paths, first), "dev"); err != nil || version != second {
		t.Fatal(version, err)
	}
}

// A release stays when a build of a developer connects a repository.
func TestAdoptKeepsARelease(t *testing.T) {
	t.Parallel()
	paths := home.New(t.TempDir())
	source := filepath.Join(t.TempDir(), "fedor")
	must(t, os.WriteFile(source, []byte("x"), 0o755))
	if version, err := Adopt(paths, source, "1.4.0"); err != nil || version != "1.4.0" {
		t.Fatal(version, err)
	}
	if version, err := Adopt(paths, source, "dev"); err != nil || version != "1.4.0" {
		t.Fatal(version, err)
	}
}

func TestStarterRecovers(t *testing.T) {
	t.Parallel()
	r := newRig(t, "")
	must(t, writeStarter(r.paths))
	if out, err := exec.Command(Starter(r.paths)).CombinedOutput(); err == nil || !strings.Contains(string(out), "No version of Fedor is installed") {
		t.Fatal(string(out))
	}
	mark := filepath.Join(t.TempDir(), "mark")
	must(t, os.MkdirAll(filepath.Dir(Program(r.paths, "1.0.0")), 0o755))
	must(t, os.WriteFile(Program(r.paths, "1.0.0"), []byte("#!/bin/sh\necho \"$@\" > "+mark+".part\nmv "+mark+".part "+mark+"\n"), 0o755))
	must(t, os.MkdirAll(filepath.Dir(Program(r.paths, "1.1.0")), 0o755))
	must(t, os.WriteFile(Program(r.paths, "1.1.0"), []byte("#!/bin/sh\nexit 3\n"), 0o755))
	must(t, writeName(currentFile(r.paths), "1.1.0"))
	must(t, writeName(recoverFile(r.paths), "1.0.0"))
	if err := exec.Command(Starter(r.paths), "status").Run(); err == nil {
		t.Fatal("the new version is broken")
	}
	if starts := readName(startsFile(r.paths)); starts != "1.1.0 status" {
		t.Fatal(starts)
	}
	eventually(t, func() bool { return readName(mark) == Entry+" "+ModeResume })
}

func TestAdoptFails(t *testing.T) {
	t.Parallel()
	source := filepath.Join(t.TempDir(), "fedor")
	must(t, os.WriteFile(source, []byte("x"), 0o755))
	if _, err := Adopt(home.New(t.TempDir()), source+"-none", "dev"); err == nil {
		t.Fatal("no source")
	}
	if _, err := Adopt(home.New(t.TempDir()), source+"-none", "1.0.0"); err == nil {
		t.Fatal("no source of a release")
	}
	if _, err := Adopt(home.New(source), source, "1.0.0"); err == nil {
		t.Fatal("no place")
	}
	for _, blocked := range []func(home.Paths) string{
		func(paths home.Paths) string { return currentFile(paths) + ".tmp" },
		func(paths home.Paths) string { return Starter(paths) },
	} {
		paths := home.New(t.TempDir())
		must(t, os.MkdirAll(filepath.Join(blocked(paths), "x"), 0o755))
		if _, err := Adopt(paths, source, "1.0.0"); err == nil {
			t.Fatal("blocked", blocked(paths))
		}
	}
	paths := home.New(t.TempDir())
	_, err := Adopt(paths, source, "dev")
	must(t, err)
	must(t, os.MkdirAll(filepath.Join(previousFile(paths)+".tmp", "x"), 0o755))
	must(t, os.WriteFile(source, []byte("y"), 0o755))
	if _, err := Adopt(paths, source, "dev"); err == nil {
		t.Fatal("the previous version was not kept")
	}
}

func TestPutFails(t *testing.T) {
	r := newRig(t, "")
	source := filepath.Join(t.TempDir(), "fedor")
	must(t, os.WriteFile(source, []byte("x"), 0o755))
	defer func() { renameFile, changeMode = os.Rename, os.Chmod }()
	renameFile = func(string, string) error { return os.ErrPermission }
	if put(r.paths, source, "1.0.0") == nil {
		t.Fatal("not moved")
	}
	changeMode = func(string, os.FileMode) error { return os.ErrPermission }
	if put(r.paths, source, "1.0.0") == nil || writeStarter(r.paths) == nil {
		t.Fatal("not executable")
	}
}
