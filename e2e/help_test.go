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

func TestUnknownCommandExitsUsage(t *testing.T) {
	bin := artifactPath(t)
	cmd := exec.Command(bin, "status")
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
