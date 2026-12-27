package harness

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/proc"
)

// TrialLimit is how long the trial run may take.
const TrialLimit = 3 * time.Minute

const trialPrompt = `This is a short trial run. Do two things in this directory and nothing else:
1. Edit the file edit.txt so that its only word is ok.
2. Run the shell command: echo ok > command.txt`

// LoggedIn reports whether the program of a harness is installed and logged in.
// It costs no model call.
func LoggedIn(ctx context.Context, runner proc.Runner, settings config.Harness) bool {
	if !Available(runner, settings) {
		return false
	}
	adapter := For(settings)
	limited, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	_, err := runner.Run(limited, "", locate(runner, adapter, settings), adapter.Login()...)
	return err == nil
}

// Trial runs one short session in dir with the chosen permissions. It succeeds
// when the session could edit a file and run a command.
func Trial(ctx context.Context, runner proc.Runner, settings config.Harness, dir string) error {
	if err := cmp.Or(os.MkdirAll(dir, 0o755), os.WriteFile(filepath.Join(dir, "edit.txt"), []byte("wait\n"), 0o644)); err != nil {
		return ferr.Wrap(ferr.KindIO, "trial run", err)
	}
	session, err := Start(Request{Settings: settings, Worktree: dir, Prompt: trialPrompt, Runner: runner})
	if err != nil {
		return err
	}
	select {
	case <-session.done:
	case <-ctx.Done():
		_ = session.Stop(context.WithoutCancel(ctx))
		return ferr.New(ferr.KindProcess, "the trial run did not end in time")
	}
	for name, what := range map[string]string{"edit.txt": "edit a file", "command.txt": "run a command"} {
		text, _ := os.ReadFile(filepath.Join(dir, name))
		if strings.TrimSpace(string(text)) != "ok" {
			detail := ReadReport(settings, session.Log).Detail
			return ferr.New(ferr.KindProcess, "the trial run could not "+what+onlyIf(detail))
		}
	}
	return nil
}

func onlyIf(detail string) string {
	if detail == "" {
		return ""
	}
	return ": " + detail
}
