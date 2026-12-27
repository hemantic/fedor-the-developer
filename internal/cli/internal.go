package cli

import (
	"context"
	"fmt"
	"io"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/harness"
	"github.com/hemantic/fedor-the-developer/internal/loop"
	"github.com/hemantic/fedor-the-developer/internal/proc"
	"github.com/hemantic/fedor-the-developer/internal/update"
)

// watchPoll is how often the watcher asks about a BB thread.
var watchPoll = 5 * time.Second

// internal finds the entries that the dispatcher, the installer, and the agent
// of a slot use. They are not operator commands, so help does not list them.
func internal(name string) (func(args []string, stdout, stderr io.Writer, opt Options) int, bool) {
	switch name {
	case harness.WatchBB:
		return watchBB, true
	case loop.ReadSession:
		return readSession, true
	case update.Entry:
		return runUpdateEntry, true
	case installEntry:
		return runInstall, true
	default:
		return nil, false
	}
}

func watchBB(args []string, stdout, stderr io.Writer, opt Options) int {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	if opt.Runner == nil {
		opt.Runner = proc.OS{}
	}
	return internalEnd(harness.Watcher{Runner: opt.Runner, Out: stdout, Poll: watchPoll}.Run(ctx, args), stderr)
}

func readSession(args []string, stdout, stderr io.Writer, opt Options) int {
	if opt.Cwd == "" {
		opt.Cwd, _ = getwd()
	}
	text, err := loop.SessionText(opt.Cwd, strings.Join(args, " "))
	if err == nil {
		_, _ = fmt.Fprintln(stdout, text)
	}
	return internalEnd(err, stderr)
}

func internalEnd(err error, stderr io.Writer) int {
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "Error: "+err.Error())
		return ExitFail
	}
	return ExitOK
}
