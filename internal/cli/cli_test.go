package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestRunHelp(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		args []string
	}{
		{name: "no args", args: nil},
		{name: "long help", args: []string{"--help"}},
		{name: "short help", args: []string{"-h"}},
		{name: "help command", args: []string{"help"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			stdout, stderr, code := run(tc.args)
			if code != ExitOK {
				t.Fatalf("exit %d, stderr %q", code, stderr)
			}
			if stderr != "" {
				t.Fatalf("stderr %q", stderr)
			}
			if !strings.Contains(stdout, "Usage:") {
				t.Fatalf("stdout %q", stdout)
			}
			if !strings.Contains(stdout, "help") {
				t.Fatalf("stdout %q", stdout)
			}
			if strings.Contains(stdout, "help - show help") {
				t.Fatalf("program help printed command help: %q", stdout)
			}
		})
	}
}

func TestRunHelpForHelpCommand(t *testing.T) {
	t.Parallel()

	cases := [][]string{
		{"help", "help"},
		{"help", "--help"},
		{"help", "-h"},
	}

	for _, args := range cases {
		stdout, stderr, code := run(args)
		if code != ExitOK {
			t.Fatalf("args %v: exit %d, stderr %q", args, code, stderr)
		}
		if !strings.Contains(stdout, "help - show help") {
			t.Fatalf("args %v: stdout %q", args, stdout)
		}
	}
}

func TestRunUnknownCommand(t *testing.T) {
	t.Parallel()

	stdout, stderr, code := run([]string{"status"})
	if code != ExitUsage {
		t.Fatalf("exit %d", code)
	}
	if stdout != "" {
		t.Fatalf("stdout %q", stdout)
	}
	if !strings.Contains(stderr, `unknown command "status"`) {
		t.Fatalf("stderr %q", stderr)
	}
}

func TestRunUnknownFlag(t *testing.T) {
	t.Parallel()

	stdout, stderr, code := run([]string{"--json"})
	if code != ExitUsage {
		t.Fatalf("exit %d", code)
	}
	if stdout != "" {
		t.Fatalf("stdout %q", stdout)
	}
	if !strings.Contains(stderr, `unknown flag "--json"`) {
		t.Fatalf("stderr %q", stderr)
	}
	if !strings.Contains(stderr, `closest known flag is "--help"`) {
		t.Fatalf("stderr %q", stderr)
	}
}

func TestRunHelpUnknownCommand(t *testing.T) {
	t.Parallel()

	_, stderr, code := run([]string{"help", "status"})
	if code != ExitUsage {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(stderr, `unknown command "status"`) {
		t.Fatalf("stderr %q", stderr)
	}
}

func TestRunHelpFlagWithExtraArgument(t *testing.T) {
	t.Parallel()

	_, stderr, code := run([]string{"--help", "extra"})
	if code != ExitUsage {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(stderr, `unknown flag "extra"`) {
		t.Fatalf("stderr %q", stderr)
	}
}

func TestRunHelpUnknownFlag(t *testing.T) {
	t.Parallel()

	_, stderr, code := run([]string{"help", "--json"})
	if code != ExitUsage {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(stderr, `unknown flag "--json" for "help"`) {
		t.Fatalf("stderr %q", stderr)
	}
}

func TestRunHelpShortUnknownFlag(t *testing.T) {
	t.Parallel()

	_, stderr, code := run([]string{"help", "-x"})
	if code != ExitUsage {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(stderr, `closest known flag is "--help"`) {
		t.Fatalf("stderr %q", stderr)
	}
}

func TestRunHelpUnexpectedArgument(t *testing.T) {
	t.Parallel()

	_, stderr, code := run([]string{"help", "help", "extra"})
	if code != ExitUsage {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(stderr, `unexpected argument "extra"`) {
		t.Fatalf("stderr %q", stderr)
	}
}

func TestRunHelpFlagOnHelpWithExtra(t *testing.T) {
	t.Parallel()

	_, stderr, code := run([]string{"help", "--help", "extra"})
	if code != ExitUsage {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(stderr, `unknown flag "extra" for "help"`) {
		t.Fatalf("stderr %q", stderr)
	}
}

func TestClosestShortHelpFlag(t *testing.T) {
	t.Parallel()

	_, stderr, code := run([]string{"-help"})
	if code != ExitUsage {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(stderr, `closest known flag is "-h"`) {
		t.Fatalf("stderr %q", stderr)
	}
}

func TestRunDoesNotReadEnvironment(t *testing.T) {
	t.Setenv("FEDOR_CONFIG_DIR", "/tmp/should-not-be-read")
	stdout, stderr, code := run([]string{"--help"})
	if code != ExitOK {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if strings.Contains(stdout, "should-not-be-read") {
		t.Fatalf("stdout %q", stdout)
	}
}

func run(args []string) (string, string, int) {
	var stdout, stderr bytes.Buffer
	code := Run(args, &stdout, &stderr)
	return stdout.String(), stderr.String(), code
}
