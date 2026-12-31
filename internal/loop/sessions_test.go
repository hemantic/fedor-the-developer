package loop

import (
	"context"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/harness"
	"github.com/hemantic/fedor-the-developer/internal/proc"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
)

// TestMain lets this program be the watcher of a BB thread, as fedor is.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == harness.WatchBB {
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM)
		defer stop()
		_ = harness.Watcher{Runner: proc.OS{}, Out: os.Stdout, Poll: 10 * time.Millisecond}.Run(ctx, os.Args[2:])
		return
	}
	os.Exit(m.Run())
}

// speaker runs the ordinary fake agent and prints what the harness would. The
// file trouble holds a line that replaces the run.
const speaker = `#!/bin/sh
here=$(cd "$(dirname "$0")" && pwd)
kind=$(basename "$0")
echo "$@" | tr '\n' ' ' >> "$here/calls"; echo >> "$here/calls"
n=$(($(grep -c task "$here/launches") + 1))
id=s-$n
for a; do case "$last" in --resume|--session-id|resume) id=$a;; --prompt-file|--message-file) file=$a;; esac; last=$a; done
if [ "$kind" = bb ]; then
  case "$1 $2" in
  "project list") echo '[{"id":"p1","sources":[]}]'; exit;;
  "project create") echo '{"id":"p1"}'; exit;;
  "thread output") echo "I did run"; exit;;
  "thread show") [ -f "$here/trouble" ] && cat "$here/trouble" || echo '{"id":"'$3'","status":"idle"}'; exit;;
  "thread tell") id=$3;;
  esac
  [ -f "$here/trouble" ] || (cd "$(dirname "$file")/.." && "$here/agent") >&2
  echo '{"id":"'$id'"}'
  exit
fi
case "$kind" in
codex) echo '{"type":"thread.started","thread_id":"'$id'"}';;
*) echo '{"type":"system","session_id":"'$id'"}';;
esac
[ -f "$here/trouble" ] && { cat "$here/trouble"; exit 1; }
"$here/agent"
case "$kind" in
codex) echo '{"type":"item.completed","item":{"type":"agent_message","text":"I did run"}}'; echo '{"type":"turn.completed"}';;
*) echo '{"type":"assistant","message":{"content":[{"type":"text","text":"I did run"}]}}'; echo '{"type":"result","is_error":false}';;
esac
`

// speak gives the instance a harness of this kind.
func (r *rig) speak(kind string) {
	r.t.Helper()
	program := filepath.Join(r.tools, harness.For(config.Harness{Kind: kind}).Program())
	if kind == "cursor-cli" {
		program = filepath.Join(r.tools, "cursor")
	}
	put(r.t, program, speaker)
	put(r.t, r.svc.Dir.HarnessJSON(), `{"kind":"`+kind+`","command":"`+program+`","ghCommand":"`+filepath.Join(r.tools, "gh")+`"}`)
}

func (r *rig) calls() string { return read(filepath.Join(r.tools, "calls")) }

// With every harness a ticket becomes a pull request, a failed check gets a
// side session, and a comment goes on in the primary one.
func TestSessionsOfATask(t *testing.T) {
	t.Parallel()
	for _, kind := range harness.Kinds() {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			sessionsOfATask(t, kind)
		})
	}
}

func sessionsOfATask(t *testing.T, kind string) {
	t.Helper()
	r := ciRig(t, doneWork)
	r.speak(kind)
	r.issue("go")
	r.until("CI", r.waits(retry.WaitCI))
	first := r.slot().Sessions[0]
	if first.Role != registry.RolePrimary || first.ID == "" || first.Kind != kind || first.Cut {
		t.Fatalf("%+v", first)
	}
	r.ci(r.baseSHA(), "main", "completed", "success")
	r.ci(r.slot().HeadSHA, branch12, "completed", "failure")
	r.until("a retry", r.waits(retry.WaitRetry))
	r.clock = r.clock.Add(6 * time.Minute)
	head := r.slot().HeadSHA
	r.until("the fix", func() bool { return r.slot().HeadSHA != head && r.waits(retry.WaitCI)() })
	side := r.slot().Sessions[1]
	if side.Role != registry.RoleSide || side.For != "ci" || side.ID == first.ID {
		t.Fatalf("%+v", side)
	}
	r.contains(r.prompt(2), "one narrow job", "ci-failure.md", "- 1: primary, "+kind, "fedor "+ReadSession)
	r.contains(read(filepath.Join(r.slot().Worktree, ".dispatch", "ci-failure.md")), "expected 2, got 3")
	if strings.Contains(r.prompt(2), "The login is broken.") {
		t.Fatal("the side session got the whole task")
	}
	text, err := SessionText(filepath.Join(r.slot().Worktree, "sub"), "1")
	noError(t, err)
	r.contains(text, "I did run")
	r.comment(12, "writer", "Use the other form.")
	r.until("the comment is done", func() bool { return r.tasks() == 3 && r.waits(retry.WaitCI)() })
	r.contains(r.prompt(3), "This session goes on", "Use the other form.", "- 2: side ci")
	if strings.Contains(r.prompt(3), "The login is broken.") {
		t.Fatal("the primary session got the whole task again")
	}
	r.contains(read(filepath.Join(r.slot().Worktree, ".dispatch", taskFile)), "The login is broken.")
	sessions := r.slot().Sessions
	if last := sessions[len(sessions)-1]; len(sessions) != 2 || last.Name != "1" || last.ID != first.ID {
		t.Fatalf("%+v\n%s", sessions, r.calls())
	}
}

func TestExpiredLoginAndUsageLimitCostNoRetry(t *testing.T) {
	t.Parallel()
	trouble := map[string][2]string{
		"cursor-cli":  {"Error: Authentication required. Please run 'agent login' first.", `{"type":"result","is_error":true,"result":"You have hit your usage limit"}`},
		"claude-code": {`{"type":"result","is_error":true,"result":"Not logged in · Please run /login"}`, `{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","resetsAt":4102444800}}`},
		"codex":       {`{"type":"turn.failed","error":{"message":"401 Unauthorized"}}`, `{"type":"turn.failed","error":{"message":"You have hit your usage limit."}}`},
		"bb":          {`{"status":"error","failedTurn":{"message":"Not logged in"}}`, `{"status":"error","failedTurn":{"message":"usage limit reached"}}`},
	}
	for kind, lines := range trouble {
		for i, want := range []string{"is not logged in", "usage limit of the harness is reached"} {
			t.Run(kind+" "+want, func(t *testing.T) {
				t.Parallel()
				r := newRig(t, doneWork)
				r.speak(kind)
				put(t, filepath.Join(r.tools, "trouble"), lines[i]+"\n")
				r.issue("go")
				r.until("launches pause", r.svc.launchesPaused)
				r.settle()
				beat, err := registry.LoadHeartbeat(r.svc.Dir.Heartbeat())
				noError(t, err)
				r.contains(beat.Error, want)
				pause, _ := registry.LoadHarnessPause(r.svc.Dir.HarnessPause())
				if len(taskCounts(r)) != 0 {
					t.Fatalf("counts %v", taskCounts(r))
				}
				noError(t, os.Remove(filepath.Join(r.tools, "trouble")))
				r.clock = pause.Until.Add(time.Minute)
				r.until("review", r.inReview)
				r.contains(read(filepath.Join(r.slot().Worktree, ".dispatch", taskFile))+r.prompt(1), "The login is broken.")
			})
		}
	}
}

// Words of a person that a failed run took with it reach the next one.
func TestCommentSurvivesAHarnessOutage(t *testing.T) {
	t.Parallel()
	r := newRig(t, doneWork)
	r.speak("codex")
	r.issue("go")
	r.until("review", r.inReview)
	put(t, filepath.Join(r.tools, "trouble"), `{"type":"turn.failed","error":{"message":"usage limit"}}`)
	r.comment(12, "writer", "Use blue.")
	r.until("launches pause", r.svc.launchesPaused)
	r.comment(12, "writer", "And green.")
	r.settle()
	noError(t, os.Remove(filepath.Join(r.tools, "trouble")))
	r.clock = r.clock.Add(time.Hour)
	r.until("the comments are done", func() bool { return r.tasks() == 2 && r.inReview() })
	r.contains(r.prompt(2), "Use blue.", "And green.")
}

// A session that its harness lost starts again with the whole task and the
// state of the worktree.
func TestLostSessionStartsAgain(t *testing.T) {
	t.Parallel()
	r := newRig(t, doneWork)
	r.speak("claude-code")
	r.issue("go")
	r.until("review", r.inReview)
	first := r.slot().Sessions[0].ID
	put(t, filepath.Join(r.tools, "trouble"), `{"type":"result","is_error":true,"errors":["No conversation found with session ID x"]}`)
	r.comment(12, "writer", "Use blue.")
	r.until("a retry", r.waits(retry.WaitRetry))
	noError(t, os.Remove(filepath.Join(r.tools, "trouble")))
	r.clock = r.clock.Add(6 * time.Minute)
	r.until("review", func() bool { return r.tasks() == 2 && r.inReview() })
	r.contains(r.prompt(2), "The login is broken.", "An earlier session worked here", "Use blue.")
	sessions := r.slot().Sessions
	if last := sessions[len(sessions)-1]; last.ID == "" || last.ID == first || last.Role != registry.RolePrimary {
		t.Fatalf("%+v", sessions)
	}
}

func TestReviewerHasItsOwnHarness(t *testing.T) {
	r := reviewRig(t, clearReview)
	r.speak("codex")
	put(t, filepath.Join(r.tools, "claude"), speaker)
	t.Setenv("PATH", r.tools+string(os.PathListSeparator)+os.Getenv("PATH"))
	put(t, r.svc.Dir.HarnessJSON(), strings.Replace(read(r.svc.Dir.HarnessJSON()), "{", `{"reviewKind":"claude-code",`, 1))
	r.issue("go")
	r.green("review", r.inReview)
	last := r.slot().Sessions[1]
	if last.Role != registry.RoleReview || last.Kind != "claude-code" || r.reviews() != 1 {
		t.Fatalf("%+v", last)
	}
	text, err := SessionText(r.slot().Worktree, last.Name)
	noError(t, err)
	r.contains(text, "I did run")
}

// A reviewer that cannot work does not spend a retry of the task, and the
// operator sees why.
func TestReviewerWithoutLogin(t *testing.T) {
	t.Parallel()
	r := reviewRig(t, clearReview)
	r.speak("codex")
	r.issue("go")
	r.until("CI", r.waits(retry.WaitCI))
	put(t, filepath.Join(r.tools, "trouble"), `{"type":"turn.failed","error":{"message":"401 Unauthorized"}}`)
	r.green("launches pause", r.svc.launchesPaused)
	r.settle()
	if len(taskCounts(r)) != 0 || r.slot().Phase != phaseCheck {
		t.Fatalf("%v %s", taskCounts(r), r.slot().Phase)
	}
	beat, _ := registry.LoadHeartbeat(r.svc.Dir.Heartbeat())
	r.contains(beat.Error, "not logged in")
	noError(t, os.Remove(filepath.Join(r.tools, "trouble")))
	r.clock = r.clock.Add(time.Hour)
	r.green("review", r.inReview)
}

func TestSessionTextProblems(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if _, err := SessionText(dir, "1"); err == nil {
		t.Fatal("not a worktree")
	}
	put(t, filepath.Join(dir, ".dispatch", catalogName), "{")
	if _, err := SessionText(dir, "1"); err == nil {
		t.Fatal("damaged catalog")
	}
	put(t, filepath.Join(dir, ".dispatch", catalogName), "[]")
	if _, err := SessionText(dir, "1"); err == nil {
		t.Fatal("no such session")
	}
}

// The approved plan goes to the session that wrote it.
func TestPrimarySessionGoesOnAfterThePlan(t *testing.T) {
	t.Parallel()
	r := newRig(t, "[ \"$n\" = 1 ] && echo 'Change the form.' > .dispatch/plan.md\n"+doneWork)
	r.speak("claude-code")
	r.issue("go", "plan-required")
	r.until("a plan", r.waits(retry.WaitPerson))
	r.comment(12, "writer", "/approve")
	r.until("review", r.inReview)
	r.contains(r.prompt(2), "This session goes on", "A new phase begins", "Plan approved. Follow it:\nChange the form.", "Go on with the task")
	if sessions := r.slot().Sessions; len(sessions) != 1 || sessions[0].Phase != phaseImplement {
		t.Fatalf("%+v", sessions)
	}
}

func TestWordsDuringAFailedRunComeAfterTheEarlierOnes(t *testing.T) {
	t.Parallel()
	svc, in, item := bare(t)
	item.Given, item.Inbox = "Use blue.", "And green."
	item.Sessions = []registry.Session{{Name: "1", Role: registry.RolePrimary, Kind: "codex", Log: "sessions/1.log"}}
	put(t, filepath.Join(item.Worktree, ".dispatch", "sessions", "1.log"), `{"type":"turn.failed","error":{"message":"usage limit"}}`)
	got, usable := svc.endSession(in, item, time.Time{})
	if usable || strings.Index(got.Inbox, "Use blue.") != 0 || !strings.Contains(got.Inbox, "And green.") {
		t.Fatalf("%v %q", usable, got.Inbox)
	}
}

func TestSessionPromptWithoutPlaceForTheTask(t *testing.T) {
	t.Parallel()
	svc, in, item := bare(t)
	put(t, filepath.Join(item.Worktree, ".dispatch", taskFile, "x"), "")
	if _, err := svc.sessionPrompt(bg, in.layers, item, registry.Session{}, true); err == nil {
		t.Fatal("task.md is a directory")
	}
	// A slot from before the catalog has no sessions.
	if got, usable := svc.endSession(in, item, time.Time{}); !usable || len(got.Sessions) != 0 {
		t.Fatal(got)
	}
}
