package harness

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/proc"
)

// TestMain lets this program be the watcher of a BB thread, as fedor is.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == WatchBB {
		ctx, cancel := context.WithCancel(context.Background())
		signals := make(chan os.Signal, 1)
		signal.Notify(signals, syscall.SIGTERM)
		go func() { <-signals; cancel() }()
		if (Watcher{Runner: proc.OS{}, Out: os.Stdout, Poll: 10 * time.Millisecond}).Run(ctx, os.Args[2:]) != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// The fake programs print the lines that the real ones were seen to print. The
// file mode next to a program says what happens to the run.
var fakes = map[string]string{
	"cursor-cli": `
case "$1" in status) [ "$mode" != login ]; exit;; esac
[ "$mode" = login ] && { echo "Error: Authentication required. Please run 'agent login' first." >&2; exit 1; }
id=made-1; for a; do [ "$last" = --resume ] && id=$a; last=$a; done
echo '{"type":"system","subtype":"init","session_id":"'$id'"}'
[ "$mode" = limit ] && { echo '{"type":"result","subtype":"error","is_error":true,"result":"You have hit your usage limit","session_id":"'$id'"}'; exit 1; }
. "$here/work"
echo '{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"I did it"}]},"session_id":"'$id'"}'
echo '{"type":"result","subtype":"success","is_error":false,"result":"I did it","session_id":"'$id'"}'
`,
	"claude-code": `
case "$1" in auth) [ "$mode" != login ]; exit;; esac
for a; do case "$last" in --resume|--session-id) id=$a;; esac; last=$a; done
echo '{"type":"system","subtype":"init","session_id":"'$id'"}'
[ "$mode" = login ] && { echo '{"type":"result","is_error":true,"result":"Not logged in · Please run /login","session_id":"'$id'"}'; exit 1; }
echo '{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","resetsAt":1},"session_id":"'$id'"}'
[ "$mode" = limit ] && { echo '{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","resetsAt":4102444800}}'; exit 1; }
. "$here/work"
echo '{"type":"assistant","message":{"content":[{"type":"tool_use"},{"type":"text","text":"I did it"}]},"session_id":"'$id'"}'
echo '{"type":"result","is_error":false,"result":"I did it","session_id":"'$id'"}'
`,
	"codex": `
case "$1" in login) [ "$mode" != login ]; exit;; esac
id=made-1; for a; do [ "$last" = resume ] && id=$a; last=$a; done
echo '{"type":"thread.started","thread_id":"'$id'"}'
echo '{"type":"error","message":"Reconnecting... 1/5"}'
[ "$mode" = login ] && { echo '{"type":"error","message":"unexpected status 401 Unauthorized"}'; echo '{"type":"turn.failed","error":{"message":"unexpected status 401 Unauthorized"}}'; exit 1; }
[ "$mode" = limit ] && { echo '{"type":"turn.failed","error":{"message":"You have hit your usage limit."}}'; exit 1; }
. "$here/work"
echo '{"type":"item.completed","item":{"type":"command_execution"}}'
echo '{"type":"item.completed","item":{"type":"agent_message","text":"I did it"}}'
echo '{"type":"turn.completed"}'
`,
	"bb": `
case "$1 $2" in
status*) [ "$mode" != login ]; exit;;
"project list") echo '[]';;
"project create") echo '{"id":"p1"}';;
"thread spawn") echo '{"thread":{"id":"made-1"}}'; cp "$(prompt_of "$@")" "$here/sent";;
"thread tell") echo '{}'; cp "$(prompt_of "$@")" "$here/sent";;
"thread stop") touch "$here/stopped"; echo '{}';;
"thread output") echo "I did it";;
"thread show")
  case "$mode" in
  login) echo '{"thread":{"id":"made-1","status":"error","failedTurn":{"message":"Not logged in"}}}';;
  limit) echo '{"thread":{"id":"made-1","status":"error","failedTurn":{"reason":"usage limit reached"}}}';;
  hang) echo '{"thread":{"id":"made-1","status":"active"}}';;
  *) if [ -f "$here/polled" ]; then . "$here/work"; echo '{"thread":{"id":"made-1","status":"idle"}}'; else touch "$here/polled"; echo '{"thread":{"id":"made-1","status":"active"}}'; fi;;
  esac;;
esac
`,
}

const fakeHead = `#!/bin/sh
here=$(cd "$(dirname "$0")" && pwd)
mode=$(cat "$here/mode")
echo "$@" >> "$here/calls"
prompt_of() { for a; do case "$l" in --prompt-file|--message-file) echo "$a"; return;; esac; l=$a; done; }
[ "$mode" = hang ] && [ "$(basename "$0")" != bb ] && { sleep 1000 & wait; }
`

// fake is one harness with a fake program.
type fake struct {
	t        *testing.T
	settings config.Harness
	dir      string
	worktree string
}

func newFake(t *testing.T, kind, mode, work string) fake {
	t.Helper()
	dir := t.TempDir()
	f := fake{t: t, dir: dir, worktree: t.TempDir(), settings: config.Harness{Kind: kind, Command: filepath.Join(dir, adapters[kind].Program())}}
	f.put(filepath.Base(f.settings.Command), fakeHead+fakes[kind])
	f.put("mode", mode)
	f.put("work", work)
	return f
}

func (f fake) put(name, text string) {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, name), []byte(text), 0o755); err != nil {
		f.t.Fatal(err)
	}
}

func (f fake) calls() string {
	data, _ := os.ReadFile(filepath.Join(f.dir, "calls"))
	return string(data)
}

func (f fake) start(prompt, session string) *Session {
	f.t.Helper()
	got, err := Start(Request{Settings: f.settings, Worktree: f.worktree, Prompt: prompt, Runner: proc.OS{}, Log: "sessions/1.log", Continue: session})
	if err != nil {
		f.t.Fatal(err)
	}
	return got
}

// each runs one shared test with every adapter.
func each(t *testing.T, mode, work string, test func(t *testing.T, f fake)) {
	t.Helper()
	if len(Kinds()) != len(adapters) || len(fakes) != len(adapters) {
		t.Fatal("an adapter has no fake program")
	}
	for _, kind := range Kinds() {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			test(t, newFake(t, kind, mode, work))
		})
	}
}

func TestEveryAdapterStartsAndContinues(t *testing.T) {
	t.Parallel()
	each(t, "ok", "", func(t *testing.T, f fake) {
		session := f.start("first task", "")
		session.Wait()
		report := ReadReport(f.settings, session.Log)
		if report.Problem != ProblemNone || report.Detail != "" || report.Session == "" || session.Name != "" && session.Name != report.Session {
			t.Fatalf("%+v %q\n%s", report, session.Name, f.calls())
		}
		again := f.start("second task", report.Session)
		again.Wait()
		if got := ReadReport(f.settings, again.Log); got.Session != report.Session || got.Problem != ProblemNone {
			t.Fatalf("%+v", got)
		}
		if !strings.Contains(f.calls(), report.Session) {
			t.Fatal(f.calls())
		}
		if said, err := Messages(f.settings, again.Log); err != nil || said != "I did it\n\nI did it" {
			t.Fatalf("%q %v", said, err)
		}
	})
}

func TestEveryAdapterReportsLoginAndLimit(t *testing.T) {
	t.Parallel()
	for mode, want := range map[string]Problem{"login": ProblemLogin, "limit": ProblemLimit} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			each(t, mode, "", func(t *testing.T, f fake) {
				session := f.start("task", "")
				session.Wait()
				report := ReadReport(f.settings, session.Log)
				if report.Problem != want || report.Detail == "" {
					t.Fatalf("%+v", report)
				}
				if f.settings.Kind == "claude-code" && want == ProblemLimit && report.Until.Unix() != 4102444800 {
					t.Fatal(report.Until)
				}
				if LoggedIn(context.Background(), proc.OS{}, f.settings) != (want != ProblemLogin) {
					t.Fatal("login check")
				}
			})
		})
	}
}

func TestEveryAdapterCancels(t *testing.T) {
	t.Parallel()
	each(t, "hang", "", func(t *testing.T, f fake) {
		session := f.start("task", "")
		for deadline := time.Now().Add(20 * time.Second); f.settings.Kind == "bb" && !strings.Contains(f.calls(), "thread show"); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal(f.calls())
			}
		}
		if err := Attach(session.PID, session.Started, f.worktree).Stop(context.Background()); err != nil {
			t.Fatal(err)
		}
		if len(descendants(proc.Table(), session.PID)) != 0 {
			t.Fatal("a process is left")
		}
		if _, err := os.Stat(filepath.Join(f.dir, "stopped")); f.settings.Kind == "bb" && err != nil {
			t.Fatal("the thread goes on")
		}
	})
}

func TestEveryAdapterCompletesTheTrial(t *testing.T) {
	t.Parallel()
	work := map[string]string{"both": "echo ok > edit.txt; echo ok > command.txt", "edit": "echo ok > edit.txt"}
	for name, body := range work {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			each(t, "ok", "cd \"$(cat \"$here/where\")\"; "+body+"\n", func(t *testing.T, f fake) {
				f.put("where", f.worktree)
				err := Trial(context.Background(), proc.OS{}, f.settings, f.worktree)
				if (err == nil) != (name == "both") {
					t.Fatal(err)
				}
				if err != nil && !strings.Contains(err.Error(), "could not run a command") {
					t.Fatal(err)
				}
			})
		})
	}
}

func TestTrialFailures(t *testing.T) {
	t.Parallel()
	f := newFake(t, "codex", "login", "")
	if err := Trial(context.Background(), proc.OS{}, f.settings, f.worktree); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatal(err)
	}
	f.put("mode", "hang")
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := Trial(ctx, proc.OS{}, f.settings, f.worktree); err == nil || !strings.Contains(err.Error(), "in time") {
		t.Fatal(err)
	}
	if err := Trial(ctx, stubRunner{}, f.settings, f.worktree); err == nil {
		t.Fatal("no program")
	}
	if err := Trial(ctx, proc.OS{}, f.settings, filepath.Join(f.dir, "mode", "x")); err == nil {
		t.Fatal("no directory")
	}
	if LoggedIn(ctx, stubRunner{}, f.settings) {
		t.Fatal("no program")
	}
}

func TestPermissionsAndModels(t *testing.T) {
	t.Parallel()
	for kind, want := range map[string][2]string{
		"cursor-cli":  {"--sandbox enabled", "--sandbox disabled"},
		"claude-code": {"--permission-mode acceptEdits", "--dangerously-skip-permissions"},
		"codex":       {"--sandbox workspace-write", "--dangerously-bypass-approvals-and-sandbox"},
	} {
		for i, mode := range []string{config.PermissionsNarrow, config.PermissionsFull} {
			name, args := For(config.Harness{Kind: kind}).Command(Launch{Settings: config.Harness{Kind: kind, Permissions: mode, Model: "m1", ExtraArgs: []string{"--more"}}, Prompt: "task"})
			line := strings.Join(args, " ")
			if name != adapters[kind].Program() || !strings.Contains(line, want[i]) || strings.Contains(line, want[1-i]) || !strings.Contains(line, "--model m1") || args[0] != "--more" {
				t.Fatalf("%s %s", name, line)
			}
		}
	}
	if !For(config.Harness{Kind: "other"}).Abilities().ParentInstructions || For(config.Harness{Kind: "codex"}).Abilities().ParentInstructions {
		t.Fatal("only Cursor CLI reads the directories above")
	}
}

func TestReadReportDetails(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "log")
	for text, want := range map[string]Report{
		`{"type":"result","is_error":true,"errors":["No conversation found with session ID x"]}`: {Detail: "No conversation found with session ID x"},
		"plain\nlast words\n": {Detail: "last words"},
		`{"type":"result","is_error":true,"result":"401"}` + "\n" + runMark + "\nnothing": {Detail: "nothing"},
	} {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := ReadReport(config.Harness{Kind: "claude-code"}, path); got != want {
			t.Fatalf("%+v", got)
		}
	}
	if _, err := Messages(config.Harness{}, path+"x"); err == nil {
		t.Fatal("no log")
	}
	if got := For(config.Harness{Kind: "codex"}).Read(map[string]any{"type": "error", "message": "Reconnecting... 2/5"}); got != (Event{}) {
		t.Fatal(got)
	}
}

// bbRunner answers for bb without a process.
type bbRunner struct {
	answers map[string]string
	fail    string
	log     *[]string
}

func (bbRunner) LookPath(name string) (string, error) { return name, nil }

func (r bbRunner) Run(_ context.Context, _, name string, args ...string) (proc.Result, error) {
	call := name + " " + strings.Join(args, " ")
	*r.log = append(*r.log, call)
	if r.fail != "" && strings.Contains(call, r.fail) {
		return proc.Result{}, fmt.Errorf("refused %s", r.fail)
	}
	for part, text := range r.answers {
		if strings.Contains(call, part) {
			return proc.Result{Stdout: text}, nil
		}
	}
	return proc.Result{}, nil
}

func watch(t *testing.T, settings string, session string, runner bbRunner) (string, []string, error) {
	t.Helper()
	runner.log = &[]string{}
	var out bytes.Buffer
	err := Watcher{Runner: runner, Out: &out, Poll: time.Millisecond}.Run(context.Background(), []string{settings, "/repo/wt", "/prompt.md", session})
	return out.String(), *runner.log, err
}

func TestWatcherChoosesTheProject(t *testing.T) {
	answers := func(more map[string]string) map[string]string {
		all := map[string]string{"git rev-parse": "/repo/.git\n", "project list": `[{"id":"p9","sources":[{"path":"/other"},{"path":"/repo"}]}]`, "thread spawn": `{"id":"t1"}`, "thread show": `{"id":"t1","status":"idle"}`}
		for key, value := range more {
			all[key] = value
		}
		return all
	}
	t.Setenv("BB_SERVER_URL", "")
	_, log, err := watch(t, `{"kind":"bb","model":"m1","permissions":"full","extraArgs":["--more"],"bb":{"provider":"pi","serverUrl":"http://localhost:1"}}`, "", bbRunner{answers: answers(nil)})
	if err != nil || !slices.ContainsFunc(log, func(call string) bool {
		return strings.Contains(call, "--project p9 --environment /repo/wt --prompt-file /prompt.md --permission-mode full --model m1 --more --provider pi")
	}) || os.Getenv("BB_SERVER_URL") != "http://localhost:1" {
		t.Fatal(log, err)
	}
	_, log, err = watch(t, `{"kind":"bb","bb":{"projectId":"p3"}}`, "", bbRunner{answers: answers(nil)})
	if err != nil || !strings.Contains(log[0], "--project p3") || !strings.Contains(log[0], "--permission-mode auto") {
		t.Fatal(log, err)
	}
	for name, runner := range map[string]bbRunner{
		"refused project list":   {answers: answers(nil), fail: "project list"},
		"refused project create": {answers: answers(map[string]string{"project list": "[]"}), fail: "project create"},
		"refused thread spawn":   {answers: answers(nil), fail: "thread spawn"},
		"refused thread show":    {answers: answers(nil), fail: "thread show"},
		"bb named no thread":     {answers: answers(map[string]string{"thread spawn": "{}"})},
		"bb thread show":         {answers: answers(map[string]string{"thread show": "{"})},
		"ended as cancelled":     {answers: answers(map[string]string{"thread show": `{"status":"cancelled"}`})},
		"unexpected end of JSON": {answers: answers(map[string]string{"project list": "[]", "project create": ""})},
	} {
		if out, _, err := watch(t, `{"kind":"bb"}`, "", runner); err == nil || !strings.Contains(out, name) {
			t.Fatalf("%s: %s %v", name, out, err)
		}
	}
	if (Watcher{}).Run(context.Background(), nil) == nil {
		t.Fatal("no arguments")
	}
}

func TestNamesAreUnique(t *testing.T) {
	t.Parallel()
	if a, b := newName(), newName(); a == b || len(a) != 36 {
		t.Fatal(a, b)
	}
}

func TestTheProgramThatAnApplicationInstalled(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", t.TempDir())
	settings := config.Harness{Kind: "bb"}
	if got := locate(proc.OS{}, bb{}, settings); got != "bb" {
		t.Fatal(got)
	}
	path := filepath.Join(home, ".bb", "bin", "bb")
	if err := cmp.Or(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, nil, 0o755)); err != nil {
		t.Fatal(err)
	}
	if got := locate(proc.OS{}, bb{}, settings); got != path {
		t.Fatal(got)
	}
	settings.Command = "/other/bb"
	if got := locate(proc.OS{}, bb{}, settings); got != "/other/bb" {
		t.Fatal(got)
	}
	if got := locate(proc.OS{}, claude{}, config.Harness{Kind: "claude-code"}); got != "claude" {
		t.Fatal(got)
	}
}
