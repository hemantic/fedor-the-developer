//go:build e2e

package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestHelpRunsBuiltArtifact(t *testing.T) {
	bin := artifactPath(t)

	cases := [][]string{
		nil,
		{"--help"},
		{"-h"},
		{"help"},
		{"help", "help"},
		{"help", "--help"},
		{"help", "-h"},
		{"tune", "--help"},
		{"tune", "check", "--help"},
		{"help", "tune"},
		{"help", "tune", "check"},
		{"retry", "--help"},
		{"help", "retry"},
		{"land", "--help"},
		{"daemon", "run", "--help"},
		{"pause", "--help"},
		{"resume", "--help"},
		{"handoff", "--help"},
		{"release", "--help"},
	}

	for _, args := range cases {
		cmd := exec.Command(bin, args...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("args %v: %v\n%s", args, err, out)
		}
		if !strings.Contains(string(out), "Usage:") {
			t.Fatalf("args %v: output %q", args, out)
		}
	}
}

func TestTuneCheckRunsBuiltArtifact(t *testing.T) {
	bin := artifactPath(t)
	home := t.TempDir()
	checkout := t.TempDir()
	if err := os.Mkdir(filepath.Join(checkout, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	writeFake(t, binDir, "git", "#!/bin/sh\nif [ \"$1\" = config ]; then echo https://github.com/owner/example-app.git; exit 0; fi\nexit 0\n")
	writeFake(t, binDir, "gh", "#!/bin/sh\nif [ \"$1\" = auth ]; then exit 0; fi\nif [ \"$1\" = api ]; then echo '{\"default_branch\":\"main\",\"permissions\":{\"admin\":false,\"push\":true}}'; exit 0; fi\nexit 0\n")
	writeFake(t, binDir, "agent", "#!/bin/sh\nexit 0\n")

	cmd := exec.Command(bin, "tune", "check")
	cmd.Dir = checkout
	cmd.Env = append(os.Environ(), "HOME="+home, "PATH="+binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("tune check: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "tune check:") {
		t.Fatalf("output %q", out)
	}
}

func writeFake(t *testing.T, dir, name, body string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestRetryRunsBuiltArtifact(t *testing.T) {
	bin := artifactPath(t)
	home := t.TempDir()
	checkout := t.TempDir()
	instanceDir := filepath.Join(home, ".fedor", "example-app-e2e111")
	for _, dir := range []string{
		instanceDir,
		filepath.Join(instanceDir, "settings"),
		filepath.Join(instanceDir, "state"),
		filepath.Join(instanceDir, "history"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	record := `{"name":"example-app-e2e111","repository":"owner/example-app","checkout":"` + checkout + `","dispatcherVersion":"","declined":[]}` + "\n"
	if err := os.WriteFile(filepath.Join(instanceDir, "instance.json"), []byte(record), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(bin, "retry", "12", "--reason", "fixed", "--instance", "example-app-e2e111")
	cmd.Dir = checkout
	cmd.Env = append(os.Environ(), "HOME="+home)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("retry: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "retries of issue 12 are reset") {
		t.Fatalf("output %q", out)
	}
}

func TestUnknownCommandExitsUsage(t *testing.T) {
	bin := artifactPath(t)
	cmd := exec.Command(bin, "stats")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("expected usage error, output %q", out)
	}
	exit, ok := err.(*exec.ExitError)
	if !ok {
		t.Fatalf("error %v", err)
	}
	if exit.ExitCode() != 2 {
		t.Fatalf("exit %d, output %q", exit.ExitCode(), out)
	}
}

func artifactPath(t *testing.T) string {
	t.Helper()
	if bin := os.Getenv("FEDOR_BIN"); bin != "" {
		return bin
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(wd, "..", "dist", "fedor")
	if _, err := os.Stat(bin); err != nil {
		t.Fatalf("built artifact %s: %v", bin, err)
	}
	return bin
}
