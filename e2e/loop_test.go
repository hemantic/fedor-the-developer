//go:build e2e

package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestServiceCommandHelp(t *testing.T) {
	bin := artifactPath(t)
	cases := [][]string{
		{"daemon"},
		{"daemon", "--help"},
		{"daemon", "run", "--help"},
		{"help", "daemon"},
		{"help", "daemon", "run"},
		{"pause", "--help"},
		{"resume", "--help"},
		{"handoff", "--help"},
		{"release", "--help"},
		{"help", "pause"},
		{"help", "resume"},
		{"help", "handoff"},
		{"help", "release"},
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

func TestPauseResumeHandoffReleaseAndRetry(t *testing.T) {
	bin := artifactPath(t)
	home, checkout, instanceDir := writeInstance(t)
	worktree := filepath.Join(instanceDir, "worktrees", "12-fix")
	if err := os.MkdirAll(filepath.Join(worktree, ".dispatch"), 0o755); err != nil {
		t.Fatal(err)
	}
	slots := `{"slots":{"12":{"issue":12,"phase":"implement","owner":"harness","wait":"running","worktree":"` + worktree + `"}},"attempts":{"12":1},"needStart":{}}` + "\n"
	if err := os.WriteFile(filepath.Join(instanceDir, "state", "slots.json"), []byte(slots), 0o644); err != nil {
		t.Fatal(err)
	}

	run := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "HOME="+home)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	if !strings.Contains(run(checkout, "pause", "--instance", "example-app-e2e222"), "paused") {
		t.Fatal("pause")
	}
	if !strings.Contains(run(worktree, "handoff", "--instance", "example-app-e2e222"), "in this chat") {
		t.Fatal("handoff")
	}
	if !strings.Contains(run(worktree, "release", "--instance", "example-app-e2e222"), "back with the agent") {
		t.Fatal("release")
	}
	out := run(checkout, "retry", "12", "--reason", "fixed", "--instance", "example-app-e2e222")
	if !strings.Contains(out, "retries of issue 12 are reset") {
		t.Fatalf("retry %q", out)
	}
	if strings.Contains(out, "continues on the next heartbeat") {
		t.Fatal("retry claimed the loop was running")
	}
}

func TestDaemonRunWritesHeartbeat(t *testing.T) {
	bin := artifactPath(t)
	home, checkout, instanceDir := writeInstance(t)
	binDir := t.TempDir()
	labels := `[{"name":"go"},{"name":"plan-required"},{"name":"approved"},{"name":"land"},{"name":"1. claimed"},{"name":"2. plan"},{"name":"3. review"},{"name":"needs-input"},{"name":"blocked"}]`
	writeFake(t, binDir, "gh", "#!/bin/sh\nif [ \"$1\" = api ]; then\n  case \"$*\" in\n    *labels*) echo '"+labels+"' ;;\n    *) echo '{\"ok\":true}' ;;\n  esac\n  exit 0\nfi\nif [ \"$1\" = issue ]; then echo '[]'; exit 0; fi\nexit 0\n")
	writeFake(t, binDir, "agent", "#!/bin/sh\nexit 0\n")
	if err := os.WriteFile(filepath.Join(instanceDir, "settings", "service.json"), []byte(`{"maxSlots":1,"tickIntervalMs":50,"retries":{"default":{"count":10,"firstPauseMin":5,"maxPauseMin":1440}}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(instanceDir, "settings", "harness.json"), []byte(`{"kind":"cursor-cli","command":"agent","extraArgs":[],"model":"","reviewModel":"","strongerModel":"","ghCommand":"gh","permissions":"narrow"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(bin, "daemon", "run", "--instance", "example-app-e2e222")
	cmd.Dir = checkout
	cmd.Env = append(os.Environ(), "HOME="+home, "PATH="+binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		_, _ = cmd.Process.Wait()
	})
	deadline := time.Now().Add(5 * time.Second)
	heartbeat := filepath.Join(instanceDir, "state", "heartbeat.json")
	for time.Now().Before(deadline) {
		if _, err := os.Stat(heartbeat); err == nil {
			retry := exec.Command(bin, "retry", "12", "--reason", "fixed", "--instance", "example-app-e2e222")
			retry.Dir = checkout
			retry.Env = append(os.Environ(), "HOME="+home)
			out, err := retry.CombinedOutput()
			if err != nil {
				t.Fatalf("retry: %v\n%s", err, out)
			}
			if !strings.Contains(string(out), "continues on the next heartbeat") {
				t.Fatalf("retry while running %q", out)
			}
			_ = cmd.Process.Signal(syscall.SIGTERM)
			_ = cmd.Wait()
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("heartbeat")
}

func writeInstance(t *testing.T) (string, string, string) {
	t.Helper()
	home := t.TempDir()
	checkout := t.TempDir()
	instanceDir := filepath.Join(home, ".fedor", "example-app-e2e222")
	for _, dir := range []string{
		instanceDir,
		filepath.Join(instanceDir, "settings"),
		filepath.Join(instanceDir, "state"),
		filepath.Join(instanceDir, "history"),
		filepath.Join(instanceDir, "worktrees"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	record := `{"name":"example-app-e2e222","repository":"owner/example-app","checkout":"` + checkout + `","dispatcherVersion":"","declined":[]}` + "\n"
	if err := os.WriteFile(filepath.Join(instanceDir, "instance.json"), []byte(record), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(instanceDir, "AGENTS.md"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	return home, checkout, instanceDir
}
