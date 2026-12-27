package harness

import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/proc"
)

// Servers finds the MCP servers of the harness whose name has the name of an
// outside system in it. It returns nothing for a harness that has no list.
func Servers(ctx context.Context, runner proc.Runner, settings config.Harness, system string) ([]string, error) {
	adapter := For(settings)
	list := adapter.Abilities().ServerList
	if list == nil {
		return nil, nil
	}
	limited, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	result, err := runner.Run(limited, os.TempDir(), program(adapter, settings), list...)
	if err != nil {
		return nil, ferr.Wrap(ferr.KindProcess, "the MCP servers of the harness were not listed", err)
	}
	var out []string
	for line := range strings.Lines(result.Stdout) {
		name, _, ok := strings.Cut(line, ": ")
		if name = strings.TrimSpace(name); ok && strings.Contains(strings.ToLower(name), system) {
			out = append(out, name)
		}
	}
	if out == nil {
		return nil, ferr.New(ferr.KindNotFound, "the harness "+settings.Kind+" has no MCP server with the name "+system)
	}
	return out, nil
}

// LoginByFolder returns the command that logs in to an MCP server for one
// directory. It returns nothing when the harness has one login for all.
func LoginByFolder(settings config.Harness, server string) string {
	adapter := For(settings)
	login := adapter.Abilities().ServerLogin
	if login == nil {
		return ""
	}
	return strings.Join(append(append([]string{program(adapter, settings)}, login...), server), " ")
}

// Ask runs one session that only reads, waits for it, and returns its last
// message.
func Ask(ctx context.Context, runner proc.Runner, settings config.Harness, dir, prompt string, servers []string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", ferr.Wrap(ferr.KindIO, "directory of the session", err)
	}
	session, err := Start(Request{Settings: settings, Worktree: dir, Prompt: prompt, Runner: runner, ReadOnly: true, Servers: servers})
	if err != nil {
		return "", err
	}
	select {
	case <-session.done:
	case <-ctx.Done():
		_ = session.Stop(context.WithoutCancel(ctx))
		return "", ferr.New(ferr.KindProcess, "the session did not end in time")
	}
	if report := ReadReport(settings, session.Log); report.Problem != ProblemNone {
		return "", ferr.New(ferr.KindProcess, "the harness did not work: "+report.Detail)
	}
	return Answer(settings, session.Log), nil
}
