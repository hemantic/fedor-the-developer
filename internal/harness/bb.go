package harness

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/proc"
)

// WatchBB is the internal entry of the fedor program that follows one BB
// thread. A thread lives in the BB server, so without a watcher there would be
// no process whose end is the end of the session.
const WatchBB = "__bb"

// bb runs BB through the watcher.
type bb struct{}

func (bb) Program() string { return "bb" }

func (bb) Login() []string { return []string{"status"} }

func (bb) Abilities() Abilities { return Abilities{Place: ".bb/bin/bb"} }

func (bb) Command(launch Launch) (string, []string) {
	settings, _ := json.Marshal(launch.Settings)
	session := ""
	if launch.Continue {
		session = launch.Session
	}
	return launch.Fedor, []string{WatchBB, string(settings), launch.Worktree, launch.PromptFile, session}
}

func (bb) Read(line map[string]any) Event {
	return Event{Session: field(line, "session"), Text: field(line, "text"), Error: field(line, "error"), Done: line["done"] == true}
}

// bbThread is the part of bb's answers that the watcher needs. Some commands
// put the thread inside an object.
type bbThread struct {
	ID         string `json:"id"`
	Status     string `json:"status"`
	FailedTurn struct {
		Message string `json:"message"`
		Reason  string `json:"reason"`
	} `json:"failedTurn"`
	Thread *bbThread `json:"thread"`
}

type bbProject struct {
	ID      string `json:"id"`
	Sources []struct {
		Path string `json:"path"`
	} `json:"sources"`
}

// Watcher follows one BB thread and writes its log lines to Out.
type Watcher struct {
	Runner   proc.Runner
	Out      io.Writer
	Poll     time.Duration
	settings config.Harness
}

// Run starts or continues a thread and returns when its turn has ended. When
// ctx ends first, it stops the thread.
func (w Watcher) Run(ctx context.Context, args []string) error {
	if len(args) != 4 || json.Unmarshal([]byte(args[0]), &w.settings) != nil {
		return ferr.New(ferr.KindConfig, WatchBB+" is an internal entry")
	}
	if server := w.settings.BB.ServerURL; server != "" {
		_ = os.Setenv("BB_SERVER_URL", server)
	}
	err := w.follow(ctx, args[1], args[2], args[3])
	if err != nil {
		w.say(map[string]any{"error": err.Error()})
	}
	return err
}

func (w Watcher) follow(ctx context.Context, worktree, promptFile, session string) error {
	thread, err := w.send(ctx, worktree, promptFile, session)
	if err != nil {
		return err
	}
	w.say(map[string]any{"session": thread})
	for {
		now, err := w.thread(ctx, "show", thread)
		if err != nil {
			// One signal ends this program and its child, in any order.
			w.pause(ctx, max(w.Poll, 100*time.Millisecond))
		}
		if ctx.Err() != nil {
			// The thread would go on in the BB server without its watcher.
			_, _ = w.thread(context.WithoutCancel(ctx), "stop", thread)
			return ctx.Err()
		}
		if err != nil {
			return err
		}
		switch now.Status {
		case "idle":
			result, _ := w.bb(ctx, "thread", "output", thread)
			w.say(map[string]any{"text": result.Stdout, "done": true})
			return nil
		case "error", "cancelled", "canceled":
			return errors.New(cmp.Or(now.FailedTurn.Message, now.FailedTurn.Reason, "the BB thread ended as "+now.Status+", see: bb thread log "+thread))
		}
		w.pause(ctx, w.Poll)
	}
}

func (Watcher) pause(ctx context.Context, limit time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(limit):
	}
}

func (w Watcher) send(ctx context.Context, worktree, promptFile, session string) (string, error) {
	mode := "auto"
	if full(w.settings) {
		mode = config.PermissionsFull
	}
	common := append([]string{"--permission-mode", mode}, modelArgs(w.settings.Model)...)
	common = append(common, w.settings.ExtraArgs...)
	if session != "" {
		_, err := w.thread(ctx, "tell", append([]string{session, "--message-file", promptFile, "--mode", "auto"}, common...)...)
		return session, err
	}
	project, err := w.project(ctx, worktree)
	if err != nil {
		return "", err
	}
	if w.settings.BB.Provider != "" {
		common = append(common, "--provider", w.settings.BB.Provider)
	}
	started, err := w.thread(ctx, "spawn", append([]string{"--project", project, "--environment", worktree, "--prompt-file", promptFile}, common...)...)
	if err == nil && started.ID == "" {
		err = errors.New("bb named no thread")
	}
	return started.ID, err
}

// project finds the BB project of the repository, or makes one.
func (w Watcher) project(ctx context.Context, worktree string) (string, error) {
	if w.settings.BB.ProjectID != "" {
		return w.settings.BB.ProjectID, nil
	}
	root := worktree
	if result, err := w.Runner.Run(ctx, worktree, "git", "rev-parse", "--path-format=absolute", "--git-common-dir"); err == nil {
		root = filepath.Dir(strings.TrimSpace(result.Stdout))
	}
	result, err := w.bb(ctx, "project", "list", "--json")
	if err != nil {
		return "", err
	}
	var projects []bbProject
	_ = json.Unmarshal([]byte(result.Stdout), &projects)
	for _, project := range projects {
		for _, source := range project.Sources {
			if source.Path == root {
				return project.ID, nil
			}
		}
	}
	var made bbProject
	result, err = w.bb(ctx, "project", "create", "--name", filepath.Base(root), "--root", root, "--json")
	if err == nil {
		err = json.Unmarshal([]byte(result.Stdout), &made)
	}
	return made.ID, err
}

func (w Watcher) thread(ctx context.Context, verb string, args ...string) (bbThread, error) {
	result, err := w.bb(ctx, append(append([]string{"thread", verb}, args...), "--json")...)
	if err != nil {
		return bbThread{}, err
	}
	var thread bbThread
	if text := result.Stdout; text != "" {
		if err := json.Unmarshal([]byte(text), &thread); err != nil {
			return bbThread{}, fmt.Errorf("bb thread %s: %w", verb, err)
		}
	}
	if thread.Thread != nil {
		return *thread.Thread, nil
	}
	return thread, nil
}

func (w Watcher) bb(ctx context.Context, args ...string) (proc.Result, error) {
	return w.Runner.Run(ctx, "", locate(w.Runner, bb{}, w.settings), args...)
}

func (w Watcher) say(line map[string]any) {
	data, _ := json.Marshal(line)
	_, _ = fmt.Fprintln(w.Out, string(data))
}
