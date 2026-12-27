package loop

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/machine"
	"github.com/hemantic/fedor-the-developer/internal/recovery"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
)

const twoTries = `{"healEveryTicks":0,"retries":{"agent-run":{"count":1}}}`

// rescueRig has tasks that fail until the file "fixed" exists. The skill
// answers with the proposal.
func rescueRig(t *testing.T, proposal string) *rig {
	r := newRig(t, "[ -f \"$here/fixed\" ] || exit 1\n"+doneWork)
	r.settings(twoTries)
	r.answer(proposal)
	return r
}

func (r *rig) answer(proposal string) {
	put(r.t, filepath.Join(r.tools, "rescue"), "cat > .dispatch/recovery.json <<'EOF'\n"+proposal+"\nEOF\n")
}

func (r *rig) rescued() recovery.File { return LoadRecovery(r.svc.Dir.Recovery()) }

func (r *rig) rescues() int { return strings.Count(read(filepath.Join(r.tools, "launches")), "rescue") }

func (r *rig) rescueEnds() string {
	r.t.Helper()
	r.until("recovery ends", func() bool { state := r.rescued(); return state.Result != "" && state.PID == 0 && state.Fix == nil })
	return r.rescued().Result
}

func (r *rig) another(number int) {
	r.editGH(func(st ghState) {
		st.add("issues", map[string]any{"number": number, "title": "Fix it", "body": "Text.", "state": "OPEN", "labels": []string{"go"}, "updated": time.Now()})
		st.add("events", map[string]any{"issue": number, "event": "labeled", "actor": "writer", "label": "go", "at": time.Now()})
	})
}

func TestRecoveryContinuesTasksOfOneCause(t *testing.T) {
	t.Parallel()
	r := rescueRig(t, `{"status":"gone","tasks":[12,13],"summary":"The registry answers again","evidence":"ping passes"}`)
	service := strings.Replace(twoTries, "{", `{"recovery":false,`, 1)
	r.settings(service)
	r.issue("go")
	r.another(13)
	blocked := func() bool {
		slots, _ := registry.LoadSlots(r.svc.Dir.Slots())
		return slots.Slots["12"].WantLabel == "blocked" && slots.Slots["13"].WantLabel == "blocked"
	}
	r.until("both are blocked", blocked)
	r.settle()
	if r.rescues() != 0 {
		t.Fatal("recovery is off")
	}
	r.settings(twoTries)
	r.contains(r.rescueEnds(), "continued #12, #13: The registry answers again")
	r.contains(read(filepath.Join(r.tools, "rescue-prompt.md")), "- #12, blocked:", "- #13, blocked:", "owner/example-app")
	r.contains(r.said(), "/retry\n\nRecovery: The registry answers again")
	if r.rescues() != 1 {
		t.Fatalf("%d sessions for one cause", r.rescues())
	}

	// The same failure comes back. The count goes on, and nothing loops.
	r.until("blocked again", blocked)
	r.until("a second look", func() bool { return r.rescues() == 2 })
	r.until("it is refused", func() bool { return strings.Contains(r.rescued().Result, "came back after the last recovery") })
	r.contains(read(filepath.Join(r.tools, "rescue-prompt.md")), "already continued once")
	r.settle()
	if n := strings.Count(r.said(), "Recovery: The registry"); n != 2 || r.rescues() != 2 {
		t.Fatalf("%d comments, %d sessions", n, r.rescues())
	}
	put(t, filepath.Join(r.tools, "fixed"), "")
	r.comment(12, "writer", "/retry")
	r.until("a person continues", func() bool { return r.pull()["number"] != nil })
	r.setIssue("state", "CLOSED")
	r.until("the task ends", r.gone)
	r.settle()
	if retried := strings.Join(r.rescued().Retried, " "); strings.Contains(retried, "12/") || !strings.Contains(retried, "13/") {
		t.Fatal(retried)
	}
}

func TestRecoveryRepairsTheInstance(t *testing.T) {
	t.Parallel()
	r := rescueRig(t, `{"status":"change","tasks":[12],"summary":"The runs are too short","evidence":"the log","runTimeoutMin":240}`)
	r.issue("go")
	r.contains(r.rescueEnds(), "continued #12: The runs are too short")
	r.contains(read(r.svc.Dir.ServiceJSON()), `"runTimeoutMin": 240`)

	r = rescueRig(t, `{"status":"change","tasks":[12],"summary":"x","evidence":"y","retries":{"agent-run":{"maxPauseMin":9999}}}`)
	r.issue("go")
	r.contains(r.rescueEnds(), "refused: retries.agent-run.maxPauseMin")
	if strings.Contains(r.said(), "Recovery: ") {
		t.Fatal("the task went on without a repair")
	}
}

func TestRecoveryOnlySaysWhatItMayNotDo(t *testing.T) {
	t.Parallel()
	for status, want := range map[string]string{
		"wait": "only waits, and that is right", "question": "decision of a person", "person": "cannot continue without a person",
	} {
		r := rescueRig(t, `{"status":"`+status+`","tasks":[12],"summary":"The label is gone"}`)
		r.issue("go")
		r.contains(r.rescueEnds(), status+": The label is gone")
		r.contains(r.said(), want+": The label is gone")
		r.settle()
		if r.slot().WantLabel != "blocked" || r.rescues() != 1 {
			t.Fatalf("%s: %+v", status, r.slot())
		}
	}
}

func TestRecoveryLooksAtAPileOfQuestions(t *testing.T) {
	t.Parallel()
	r := newRig(t, "echo '{\"status\":\"needs_input\",\"summary\":\"Which color?\"}' > .dispatch/outcome.json\n")
	r.answer(`{"status":"question","tasks":[12,13,14],"summary":"The color is not chosen"}`)
	r.issue("go")
	r.another(13)
	r.another(14)
	r.until("three questions", func() bool { return len(r.rescued().Looks) == 3 })
	r.settle()
	if r.rescues() != 0 {
		t.Fatal("a person gets time to answer")
	}
	r.clock = r.clock.Add(recovery.Unanswered)
	r.contains(r.rescueEnds(), "question: The color is not chosen")
	r.settle()
	if r.slot().WantLabel != "needs-input" || r.tasks() != 3 {
		t.Fatalf("the question did not wait: %+v", r.slot())
	}
}

func TestRecoveryReportsACauseOutside(t *testing.T) {
	t.Parallel()
	r := rescueRig(t, `{"status":"repository","tasks":[12],"summary":"The setup script needs a pin","fix":"Pin the tool in setup.sh"}`)
	put(t, filepath.Join(r.tools, "mend"), "echo pin > setup.sh\necho '{\"status\":\"done\",\"summary\":\"Pinned the tool\"}' > .dispatch/outcome.json\n")
	r.issue("go")
	r.contains(r.rescueEnds(), "opened pull request")
	issue := int(r.gh().list("issues")[1]["number"].(float64))
	r.contains(r.pull()["body"].(string), fmt.Sprintf("Fixes #%d", issue), "Pinned the tool")
	r.contains(r.said(), fmt.Sprintf("The cause is described in #%d", issue))
	if r.git(r.checkout, "status", "--short") != "" || len(r.gh().list("issues")[1]["labels"].([]any)) != 0 {
		t.Fatal("recovery went out of its bounds")
	}

	// A second task with the same cause gets the same issue.
	r.answer(fmt.Sprintf(`{"status":"repository","tasks":[13],"summary":"The same","issue":%d,"fix":"Pin"}`, issue))
	r.another(13)
	r.until("the second is told", func() bool { return strings.Count(r.said(), "The cause is described in") == 2 })
	r.settle()
	if len(r.gh().list("issues")) != 3 || len(r.gh().list("pulls")) != 1 {
		t.Fatal("one cause got two issues or two repairs")
	}

	long := strings.Repeat("The lock leaks. ", 40)
	r = rescueRig(t, `{"status":"dispatcher","tasks":[12],"summary":"`+long+`"}`)
	r.runner.fail["issue create"] = true
	r.issue("go")
	refused := func() bool { return strings.Contains(r.rescued().Result, "no issue was opened") }
	r.until("the issue is refused", refused)
	r.settle()
	r.runner.fail["issue create"] = false
	r.until("the same answer is sent again", func() bool { return len(r.gh().list("issues")) == 2 })
	issue2 := r.gh().list("issues")[1]
	r.contains(issue2["body"].(string), "defect of the dispatcher", strings.TrimSpace(long))
	if title := issue2["title"].(string); len([]rune(title)) > 256 {
		t.Fatalf("GitHub refuses a title of %d characters", len([]rune(title)))
	}
	if n := r.rescues(); n != 1 {
		t.Fatalf("%d sessions for one answer", n)
	}
}

func TestRecoveryStopsSendingAnAnswer(t *testing.T) {
	t.Parallel()
	r := rescueRig(t, `{"status":"dispatcher","tasks":[12],"summary":"The lock leaks"}`)
	r.runner.fail["issue create"] = true
	r.issue("go")
	r.until("the issue is refused", func() bool { return strings.Contains(r.rescued().Result, "no issue was opened") })
	r.clock = r.clock.Add(recovery.SendAgain)
	r.rescueEnds()
	r.settle()
	if n := r.rescues(); n != 1 {
		t.Fatalf("%d sessions on one day", n)
	}
	r.clock = r.clock.Add(recovery.Again)
	r.until("another look on the next day", func() bool { return r.rescues() == 2 })
}

func TestRepairsThatFail(t *testing.T) {
	t.Parallel()
	const done = "echo '{\"status\":\"done\",\"summary\":\"x\"}' > .dispatch/outcome.json\n"
	for _, tc := range []struct{ mend, fail, want string }{
		{"exit 1\n", "", "made no repair"},
		{done, "", "changed nothing"},
		{"echo x > SDLC.md\n" + done, "", "changed SDLC.md"},
		{"mkdir .fedor; echo x > .fedor/project.json\n" + done, "", "changed .fedor/project.json"},
		{"echo x > a\n" + done, "git commit", "refused git commit"},
		{"echo x > a\n" + done, "diff --name-only", "refused diff"},
		{"echo x > a\n" + done, "git push", "refused git push"},
		{"echo x > a\n" + done, "pr create", "refused pr create"},
		{"echo x > a\n" + done, "worktree add --no-track -B recovery-", "did not start"},
	} {
		r := rescueRig(t, `{"status":"repository","tasks":[12],"summary":"A pin","fix":"Pin it"}`)
		put(t, filepath.Join(r.tools, "mend"), tc.mend)
		r.issue("go")
		r.until("blocked", func() bool { return r.slot().WantLabel == "blocked" })
		if tc.fail != "" {
			r.runner.fail[tc.fail] = true
		}
		if got := r.rescueEnds(); !strings.Contains(got, tc.want) {
			t.Fatalf("%+v: %s", tc, got)
		}
	}
}

func TestRecoverySessionsThatGoWrong(t *testing.T) {
	t.Parallel()
	// No answer, over a restart, while GitHub is away.
	r := rescueRig(t, "")
	put(t, filepath.Join(r.tools, "rescue"), "sleep 0.5\n")
	r.issue("go")
	r.until("a session", func() bool { return r.rescued().PID != 0 })
	r.open()
	r.runner.fail["gh "] = true
	time.Sleep(700 * time.Millisecond)
	r.tick()
	if r.rescued().PID == 0 {
		t.Fatal("the answer is carried out when GitHub answers")
	}
	r.runner.fail["gh "] = false
	r.contains(r.rescueEnds(), "proposed nothing")

	// A session that does not end, and a task that went on meanwhile.
	r = rescueRig(t, "")
	put(t, filepath.Join(r.tools, "rescue"), "sleep 60\n")
	put(t, filepath.Join(r.tools, "fixed.later"), "")
	r.issue("go")
	r.until("a session", func() bool { return r.rescued().PID != 0 })
	put(t, filepath.Join(r.tools, "fixed"), "")
	r.comment(12, "writer", "/retry")
	r.until("it goes on", func() bool { return r.slot().Wait != retry.WaitPerson })
	r.clock = r.clock.Add(4 * time.Hour)
	r.contains(r.rescueEnds(), "went on by themselves")

	// GitHub refuses the comment, so the task is looked at again.
	r = rescueRig(t, `{"status":"gone","tasks":[12],"summary":"Back","evidence":"x"}`)
	r.issue("go")
	r.until("blocked", func() bool { return r.slot().WantLabel == "blocked" })
	r.runner.fail["issues/12/comments"], r.runner.fail["issue comment"] = true, true
	r.contains(r.rescueEnds(), "continued nothing")

	// Files in the way, and a harness that is gone.
	r = rescueRig(t, "")
	put(t, filepath.Join(r.svc.Dir.State(), "recovery"), "")
	r.issue("go")
	r.until("blocked", func() bool { return r.slot().WantLabel == "blocked" })
	r.tick()
	r.contains(r.log(), "recovery: not a directory")

	r = rescueRig(t, "")
	r.settings(strings.Replace(twoTries, "{", `{"recovery":false,`, 1))
	r.issue("go")
	r.until("blocked", func() bool { return r.slot().WantLabel == "blocked" })
	put(t, r.svc.Dir.HarnessJSON(), strings.Replace(read(r.svc.Dir.HarnessJSON()), `/agent"`, `/none"`, 1))
	r.settings(twoTries)
	r.settle()
	r.contains(r.log(), "the harness did not start")
	if r.rescued().PID != 0 {
		t.Fatal("no session runs")
	}
}

func TestARepairWaitsForAPlace(t *testing.T) {
	t.Parallel()
	r := newRig(t, "sleep 30\n")
	noError(t, machine.SaveSettings(r.svc.Home, machine.Settings{MaxSessions: 1, GitHubReserve: 20}))
	r.issue("go")
	r.until("the only place is taken", func() bool { return r.slot().SessionPID != 0 })
	r.svc.saveRecovery(recovery.File{Fix: &recovery.Fix{Issue: 30, Branch: "recovery-30"}})
	r.tick()
	if state := r.rescued(); state.Fix == nil || state.PID != 0 {
		t.Fatalf("%+v", state)
	}
}
