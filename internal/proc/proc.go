package proc

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
)

// Result is the captured output of one external program.
type Result struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// Runner starts gh, git, and a harness as outside programs.
type Runner interface {
	Run(ctx context.Context, dir, name string, args ...string) (Result, error)
	LookPath(name string) (string, error)
}

// callLimit ends a call that never answers, so that it cannot stop a tick.
const callLimit = 10 * time.Minute

// OS starts programs with the process PATH. It does not read dispatcher
// settings from the environment.
type OS struct{}

// Run starts name with args in dir and captures stdout and stderr.
func (OS) Run(ctx context.Context, dir, name string, args ...string) (Result, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, callLimit)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.WaitDelay = 5 * time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	result := Result{Stdout: stdout.String(), Stderr: stderr.String()}
	if err == nil {
		return result, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		result.ExitCode = exit.ExitCode()
		return result, ferr.Wrap(ferr.KindProcess, name+" failed"+reason(result.Stderr), err)
	}
	return result, ferr.Wrap(ferr.KindNotFound, name+" is not available", err)
}

// reason keeps the last line a program wrote to stderr, so that an error says
// more than an exit code.
func reason(stderr string) string {
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	if last == "" {
		return ""
	}
	if len(last) > 300 {
		last = last[:300]
	}
	return " (" + last + ")"
}

// LookPath finds name on PATH.
func (OS) LookPath(name string) (string, error) {
	path, err := exec.LookPath(name)
	if err != nil {
		return "", ferr.Wrap(ferr.KindNotFound, name+" is not installed", err)
	}
	return path, nil
}

// Available reports whether name can be found.
func Available(r Runner, name string) bool {
	_, err := r.LookPath(name)
	return err == nil
}

// Combined returns stdout and stderr together.
func Combined(result Result) string {
	if result.Stderr == "" {
		return result.Stdout
	}
	if result.Stdout == "" {
		return result.Stderr
	}
	return result.Stdout + result.Stderr
}

// DirExists reports whether path is a directory.
func DirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
