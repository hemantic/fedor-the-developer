package proc

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
)

func TestOSRunSuccessAndFailure(t *testing.T) {
	t.Parallel()

	runner := OS{}
	ok, err := runner.Run(context.Background(), "", "echo", "hello")
	if err != nil {
		t.Fatal(err)
	}
	if ok.Stdout != "hello\n" || ok.ExitCode != 0 {
		t.Fatalf("success %#v", ok)
	}

	fail, err := runner.Run(context.Background(), "", "sh", "-c", "echo err >&2; exit 7")
	if !ferr.IsKind(err, ferr.KindProcess) {
		t.Fatalf("failure kind %v", err)
	}
	if fail.ExitCode != 7 {
		t.Fatalf("exit %d", fail.ExitCode)
	}
	if fail.Stderr != "err\n" {
		t.Fatalf("stderr %q", fail.Stderr)
	}
}

func TestOSRunMissingAndLookPath(t *testing.T) {
	t.Parallel()

	runner := OS{}
	_, err := runner.Run(context.Background(), "", "fedor-missing-program-xyz")
	if !ferr.IsKind(err, ferr.KindNotFound) {
		t.Fatalf("missing run: %v", err)
	}
	if _, err := runner.LookPath("fedor-missing-program-xyz"); !ferr.IsKind(err, ferr.KindNotFound) {
		t.Fatalf("missing lookpath: %v", err)
	}
	path, err := runner.LookPath("echo")
	if err != nil || path == "" {
		t.Fatalf("echo path %q %v", path, err)
	}
	if !Available(runner, "echo") {
		t.Fatal("echo should be available")
	}
	if Available(runner, "fedor-missing-program-xyz") {
		t.Fatal("missing program reported available")
	}
}

func TestCombinedAndDirExists(t *testing.T) {
	t.Parallel()

	if Combined(Result{Stdout: "out"}) != "out" {
		t.Fatal("stdout only")
	}
	if Combined(Result{Stderr: "err"}) != "err" {
		t.Fatal("stderr only")
	}
	if Combined(Result{Stdout: "out", Stderr: "err"}) != "outerr" {
		t.Fatal("both")
	}

	dir := t.TempDir()
	if !DirExists(dir) {
		t.Fatal("temp dir")
	}
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if DirExists(file) || DirExists(filepath.Join(dir, "missing")) {
		t.Fatal("file or missing reported as dir")
	}
}

func TestReasonIsTheLastLine(t *testing.T) {
	t.Parallel()
	if reason(" \n") != "" || reason("one\ntwo\n") != " (two)" || len(reason(strings.Repeat("x", 900))) != 303 {
		t.Fatal("reason")
	}
}
