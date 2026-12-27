package harness

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/proc"
)

type stubRunner struct {
	present bool
}

func (s stubRunner) LookPath(name string) (string, error) {
	if s.present {
		return name, nil
	}
	return "", ferr.New(ferr.KindNotFound, name)
}

func (stubRunner) Run(context.Context, string, string, ...string) (proc.Result, error) {
	return proc.Result{}, nil
}

func TestAvailable(t *testing.T) {
	t.Parallel()
	if Available(nil, config.Harness{Kind: "cursor-cli"}) || Available(stubRunner{}, config.Harness{Kind: "cursor-cli"}) {
		t.Fatal("missing")
	}
	if !Available(stubRunner{present: true}, config.Harness{Kind: "cursor-cli", Command: "agent"}) {
		t.Fatal("present")
	}
}

// script writes an executable harness and returns the settings that run it.
func script(t *testing.T, body string) config.Harness {
	t.Helper()
	path := filepath.Join(t.TempDir(), "agent")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return config.Harness{Kind: "cursor-cli", Command: path}
}

func start(t *testing.T, body string) (*Session, string) {
	t.Helper()
	worktree := t.TempDir()
	session, err := Start(Request{Settings: script(t, body), Worktree: worktree, Prompt: "go", Runner: stubRunner{present: true}, Env: []string{"SECRET=42"}})
	if err != nil {
		t.Fatal(err)
	}
	return session, worktree
}

func TestStartGivesOutcome(t *testing.T) {
	t.Parallel()
	session, worktree := start(t, "echo \"{\\\"status\\\":\\\"done\\\",\\\"summary\\\":\\\" secret $SECRET \\\"}\" > .dispatch/outcome.json\necho hello\n")
	session.Wait()
	if !session.Ended() || session.Stop(context.Background()) != nil {
		t.Fatal("session is still live")
	}
	if out := ReadOutcome(worktree); out == nil || !out.Valid || out.Summary != "secret 42" {
		t.Fatalf("outcome %#v", out)
	}
	if log, _ := os.ReadFile(filepath.Join(worktree, ".dispatch", "session.log")); string(log) != runMark+"\nhello\n" {
		t.Fatalf("log %q", log)
	}
	// The next run does not see the outcome of this one.
	next, err := Start(Request{Settings: script(t, "exit 0\n"), Worktree: worktree, Runner: stubRunner{present: true}, Prompt: strings.Repeat("long ", 30_000)})
	if err != nil {
		t.Fatal(err)
	}
	next.Wait()
	if ReadOutcome(worktree) != nil {
		t.Fatal("the stale outcome is still there")
	}
}

func TestReadOutcomeStates(t *testing.T) {
	t.Parallel()
	worktree := t.TempDir()
	if err := Prepare(worktree); err != nil {
		t.Fatal(err)
	}
	for text, valid := range map[string]bool{"{": false, `{"status":"finished"}`: false, `{"status":"needs_input"}`: true, `{"status":"no_change"}`: true, `{"status":"blocked"}`: true} {
		if err := os.WriteFile(filepath.Join(worktree, ".dispatch", "outcome.json"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if out := ReadOutcome(worktree); out == nil || out.Valid != valid {
			t.Fatalf("%s: %#v", text, out)
		}
	}
}

func TestStopEndsTheWholeGroupAndAttachFindsIt(t *testing.T) {
	t.Parallel()
	session, worktree := start(t, "set -m\nsh -c 'trap \"sleep 0.3; exit\" TERM; echo $$ > child; while :; do sleep 0.1; done' &\nwait\n")
	child := filepath.Join(worktree, "child")
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if data, _ := os.ReadFile(child); len(data) > 0 {
			break
		}
	}
	again := Attach(session.PID, session.Started, worktree)
	again.Wait()
	if again.Ended() || session.Ended() {
		t.Fatal("ended too soon")
	}
	if !Attach(session.PID, session.Started.Add(-time.Hour), worktree).Ended() {
		t.Fatal("another process with the same pid is not the session")
	}
	if err := again.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(child)
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the child still runs")
		}
	}
}

func TestEndedWithoutProcess(t *testing.T) {
	t.Parallel()
	if !(*Session)(nil).Ended() || !Attach(0, time.Time{}, "").Ended() || !Attach(1<<30, time.Time{}, "").Ended() {
		t.Fatal("no process is an ended session")
	}
}

// Nobody starts a second writer while the status of a session is unknown.
func TestUnknownStatusIsALiveSession(t *testing.T) {
	old := startOf
	t.Cleanup(func() { startOf = old })
	startOf = func(int) (time.Time, error) { return time.Time{}, ferr.New(ferr.KindProcess, "ps failed") }
	if Attach(os.Getpid(), time.Now(), "").Ended() {
		t.Fatal("the session may still run")
	}
}

func TestStopReportsLiveSession(t *testing.T) {
	oldKill, oldWait := killGroup, stopWait
	t.Cleanup(func() { killGroup, stopWait = oldKill, oldWait })
	killGroup = func(int, syscall.Signal) error { return nil }
	stopWait = time.Millisecond
	if err := Attach(os.Getpid(), time.Time{}, "").Stop(context.Background()); err == nil {
		t.Fatal("the process still runs")
	}
}

func TestStartErrors(t *testing.T) {
	t.Parallel()
	ready := stubRunner{present: true}
	if _, err := Start(Request{Runner: stubRunner{}, Settings: config.Harness{Kind: "cursor-cli"}}); err == nil {
		t.Fatal("no harness")
	}
	blocked := t.TempDir()
	if err := os.WriteFile(filepath.Join(blocked, ".dispatch"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Start(Request{Runner: ready, Settings: script(t, ""), Worktree: blocked}); err == nil {
		t.Fatal(".dispatch is a file")
	}
	for _, name := range []string{".gitignore", "prompt.md", "session.log", "outcome.json/x", "session.pid/x"} {
		worktree := t.TempDir()
		if err := os.MkdirAll(filepath.Join(worktree, ".dispatch", name), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := Start(Request{Runner: ready, Settings: script(t, ""), Worktree: worktree}); err == nil {
			t.Fatalf("%s is a directory", name)
		}
	}
	taken := t.TempDir()
	if err := Prepare(taken); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(taken, ".dispatch", "sessions"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Start(Request{Runner: ready, Settings: script(t, ""), Worktree: taken, Log: "sessions/1.log"}); err == nil {
		t.Fatal("sessions is a file")
	}
	if _, err := Start(Request{Runner: ready, Settings: config.Harness{Kind: "codex", Command: "/missing/harness"}, Worktree: t.TempDir()}); err == nil {
		t.Fatal("no program")
	}
	if _, err := Start(Request{Runner: ready, Settings: script(t, ""), Worktree: t.TempDir(), Prompt: "a\x00b"}); err == nil {
		t.Fatal("no process can take this argument")
	}
}

func TestDescendants(t *testing.T) {
	t.Parallel()
	got := descendants(" 2 1\n 3 2\n 9 8\nnoise\n 4 3\n 5 2\n", 2)
	if fmt.Sprint(got) != "[3 5 4]" {
		t.Fatal(got)
	}
}

func TestUnrecorded(t *testing.T) {
	t.Parallel()
	session, worktree := start(t, "while [ ! -e go ]; do sleep 0.05; done\n")
	path := filepath.Join(worktree, ".dispatch", pidFile)
	var found *Session
	for deadline := time.Now().Add(10 * time.Second); found == nil && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		found = Unrecorded(worktree)
	}
	if found == nil || found.PID != session.PID || !found.Started.Equal(session.Started) || found.Ended() {
		t.Fatalf("%+v, want %+v", found, session)
	}
	// The pid went to a process that started at another time.
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if Unrecorded(worktree) != nil {
		t.Fatal("another process")
	}
	if err := os.WriteFile(filepath.Join(worktree, "go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	session.Wait()
	if Unrecorded(worktree) != nil {
		t.Fatal("the session has ended")
	}
	if err := os.WriteFile(path, []byte("noise"), 0o644); err != nil {
		t.Fatal(err)
	}
	if Unrecorded(worktree) != nil || Unrecorded(t.TempDir()) != nil {
		t.Fatal("no pid")
	}
}
