package harness

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/lock"
	"github.com/hemantic/fedor-the-developer/internal/proc"
	"github.com/hemantic/fedor-the-developer/internal/safety"
)

// Request is one harness launch in a worktree.
type Request struct {
	Settings config.Harness
	Worktree string
	Prompt   string
	Env      []string
	Runner   proc.Runner
	// Log is the name of the session log in .dispatch/. The usual one is
	// session.log. The log of a continued session grows.
	Log string
	// ReadOnly lets the session only read, through the named MCP servers.
	ReadOnly bool
	Servers  []string
	// Continue is the name of an earlier session to go on with.
	Continue string
}

// Session is a live or finished harness process.
type Session struct {
	PID      int
	Started  time.Time
	Worktree string
	// Name is how the harness finds the session again. It is empty until the
	// log says it, unless the dispatcher chose it.
	Name string
	// Log is the path of the session log.
	Log  string
	done chan struct{}
}

const (
	// pidFile is where a session writes its own pid before the harness runs.
	pidFile = "session.pid"
	// recordAndRun keeps the pid: the harness takes the place of the shell.
	recordAndRun = `echo $$ > .dispatch/` + pidFile + `; exec "$0" "$@"`
	// recordWait is how far the note of the pid may be from the start. The
	// machine gives the start of a process in whole seconds.
	recordWait = 10 * time.Second
)

var (
	// executable is this program, which watches a BB thread.
	executable = os.Executable
	startOf    = lock.StartOf
	killGroup  = syscall.Kill
	stopWait   = 10 * time.Second
	stopPoll   = 50 * time.Millisecond
)

// Available reports whether the configured harness command exists.
func Available(runner proc.Runner, settings config.Harness) bool {
	if runner == nil {
		return false
	}
	return proc.Available(runner, locate(runner, For(settings), settings))
}

// Prepare makes .dispatch/ in a worktree. The directory ignores itself, so
// its files never reach a commit and never make the worktree look changed.
func Prepare(worktree string) error {
	dir := filepath.Join(worktree, ".dispatch")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ferr.Wrap(ferr.KindIO, "dispatch directory", err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*\n"), 0o644); err != nil {
		return ferr.Wrap(ferr.KindIO, "dispatch directory", err)
	}
	return nil
}

// maxArgument is below the longest single argument that Linux accepts.
const maxArgument = 100_000

// Start launches the harness in the worktree and returns at once. The session
// outlives the dispatcher process, so a service restart does not cancel it.
func Start(req Request) (*Session, error) {
	if !Available(req.Runner, req.Settings) {
		return nil, ferr.New(ferr.KindNotFound, "harness is not available")
	}
	if err := Prepare(req.Worktree); err != nil {
		return nil, err
	}
	dir := filepath.Join(req.Worktree, ".dispatch")
	for _, name := range []string{"outcome.json", pidFile} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !os.IsNotExist(err) {
			return nil, ferr.Wrap(ferr.KindIO, "earlier "+name, err)
		}
	}
	promptFile := filepath.Join(dir, "prompt.md")
	if err := os.WriteFile(promptFile, []byte(req.Prompt), 0o644); err != nil {
		return nil, ferr.Wrap(ferr.KindIO, "prompt", err)
	}
	log, err := openLog(filepath.Join(dir, cmp.Or(req.Log, "session.log")), req.Continue != "")
	if err != nil {
		return nil, ferr.Wrap(ferr.KindIO, "session log", err)
	}
	defer func() { _ = log.Close() }()
	if req.ReadOnly {
		req.Settings.Permissions = config.PermissionsNarrow
	}
	launch := Launch{ReadOnly: req.ReadOnly, Servers: req.Servers, Settings: req.Settings, Worktree: req.Worktree, Prompt: req.Prompt, PromptFile: promptFile, Session: req.Continue, Continue: req.Continue != ""}
	launch.Fedor, _ = executable()
	if len(req.Prompt) > maxArgument {
		launch.Prompt = "Read .dispatch/prompt.md in this directory and follow it."
	}
	adapter := For(req.Settings)
	if !launch.Continue && adapter.Abilities().NamesSession {
		launch.Session = newName()
	}
	if err := writeReaderFile(adapter, req); err != nil {
		return nil, err
	}
	name, args := adapter.Command(launch)
	program, err := exec.LookPath(name)
	if err != nil {
		return nil, ferr.Wrap(ferr.KindProcess, name+" failed to start", err)
	}
	cmd := exec.Command("/bin/sh", append([]string{"-c", recordAndRun, program}, args...)...)
	cmd.Dir = req.Worktree
	cmd.Env = append(os.Environ(), req.Env...)
	cmd.Stdout = log
	cmd.Stderr = log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, ferr.Wrap(ferr.KindProcess, name+" failed to start", err)
	}
	session := &Session{PID: cmd.Process.Pid, Worktree: req.Worktree, Name: launch.Session, Log: log.Name(), done: make(chan struct{})}
	session.Started, _ = startOf(session.PID)
	go func() {
		_ = cmd.Wait()
		close(session.done)
	}()
	return session, nil
}

// openLog marks where the new run begins.
func openLog(path string, grow bool) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	mode := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if !grow {
		mode |= os.O_TRUNC
	}
	log, err := os.OpenFile(path, mode, 0o644)
	if err == nil {
		_, _ = log.WriteString(runMark + "\n")
	}
	return log, err
}

// newName makes a random UUID.
func newName() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// Unrecorded finds a live session in the worktree by what the session itself
// wrote. It is for a dispatcher that was killed right after it started one. A
// pid that a later process got does not count.
func Unrecorded(worktree string) *Session {
	path := filepath.Join(worktree, ".dispatch", pidFile)
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}
	data, _ := os.ReadFile(path)
	pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	if pid <= 0 {
		return nil
	}
	started, _ := startOf(pid)
	age, err := lock.Age(pid)
	if err != nil || (time.Since(info.ModTime())-age).Abs() > recordWait {
		return nil
	}
	return Attach(pid, started, worktree)
}

// Attach rebuilds a session handle from a stored pid and its start time. A
// pid that now belongs to another process is an ended session.
func Attach(pid int, started time.Time, worktree string) *Session {
	return &Session{PID: pid, Started: started, Worktree: worktree}
}

// Ended reports whether the harness process has finished. When the machine
// does not say when the process started, the session counts as live, so nobody
// starts a second writer in its worktree.
func (s *Session) Ended() bool {
	if s == nil || s.PID == 0 {
		return true
	}
	if s.done != nil {
		select {
		case <-s.done:
			return true
		default:
			return false
		}
	}
	now, err := startOf(s.PID)
	if err != nil {
		return ferr.IsKind(err, ferr.KindNotFound)
	}
	return !s.Started.IsZero() && !now.Equal(s.Started)
}

// Wait blocks until a session of this process has ended.
func (s *Session) Wait() {
	if s.done != nil {
		<-s.done
	}
}

// Stop ends the harness process and everything it started, and waits until it
// has ended. A harness may run its commands in process groups of their own, so
// the whole tree is stopped and not only the group of the session.
func (s *Session) Stop(context.Context) error {
	if s.Ended() {
		return nil
	}
	tree := map[int]bool{}
	for _, signal := range []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL} {
		for _, pid := range descendants(proc.Table(), s.PID) {
			tree[pid] = true
		}
		_ = killGroup(-s.PID, signal)
		for pid := range tree {
			_ = killGroup(pid, signal)
		}
		for deadline := time.Now().Add(stopWait); time.Now().Before(deadline); time.Sleep(stopPoll) {
			if s.Ended() && !anyAlive(tree) {
				return nil
			}
		}
	}
	return ferr.New(ferr.KindProcess, "the harness session did not stop")
}

func anyAlive(tree map[int]bool) bool {
	for pid := range tree {
		if syscall.Kill(pid, 0) == nil {
			return true
		}
	}
	return false
}

// descendants returns every process that root started, directly or not.
func descendants(table string, root int) []int {
	children := map[int][]int{}
	for line := range strings.Lines(table) {
		var pid, parent int
		if n, _ := fmt.Sscan(line, &pid, &parent); n == 2 {
			children[parent] = append(children[parent], pid)
		}
	}
	var found []int
	for queue := children[root]; len(queue) > 0; queue = queue[1:] {
		found = append(found, queue[0])
		queue = append(queue, children[queue[0]]...)
	}
	return found
}

// ReadOutcome loads .dispatch/outcome.json. Missing or invalid is not ready.
func ReadOutcome(worktree string) *safety.Outcome {
	data, err := os.ReadFile(filepath.Join(worktree, ".dispatch", "outcome.json"))
	if err != nil {
		return nil
	}
	var raw struct {
		Status  string `json:"status"`
		Summary string `json:"summary"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return &safety.Outcome{Valid: false}
	}
	switch raw.Status {
	case "done", "needs_input", "no_change", "blocked":
		return &safety.Outcome{Status: raw.Status, Summary: strings.TrimSpace(raw.Summary), Valid: true}
	default:
		return &safety.Outcome{Valid: false}
	}
}

// writeReaderFile gives a reading session its limits before it starts.
func writeReaderFile(adapter Adapter, req Request) error {
	reader, ok := adapter.(readerFile)
	if !ok || !req.ReadOnly {
		return nil
	}
	name, text := reader.ReaderFile(req.Servers)
	path := filepath.Join(req.Worktree, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return ferr.Wrap(ferr.KindIO, "limits of the session", err)
	}
	if err := os.WriteFile(path, text, 0o644); err != nil {
		return ferr.Wrap(ferr.KindIO, "limits of the session", err)
	}
	return nil
}
