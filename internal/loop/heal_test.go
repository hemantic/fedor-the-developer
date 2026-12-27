package loop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/internal/settings"
)

const healOften = `{"healEveryTicks":1,"healStrikes":1,"healCooldownMs":60000,"retries":{"agent-run":{"count":2}}}`

func healRig(t *testing.T, proposal string) *rig {
	r := newRig(t, "exit 1\n")
	r.settings(healOften)
	put(t, filepath.Join(r.tools, "heal"), "cat > .dispatch/heal.json <<'EOF'\n"+proposal+"\nEOF\n")
	return r
}

func (r *rig) healed() registry.HealFile {
	r.t.Helper()
	state, err := registry.LoadHeal(r.svc.Dir.Heal())
	if err != nil {
		r.t.Fatal(err)
	}
	return state
}

func (r *rig) healEnds() string {
	r.t.Helper()
	r.until("self-heal ends", func() bool { return r.healed().Result != "" && r.healed().PID == 0 })
	return r.healed().Result
}

func (r *rig) heals() int { return strings.Count(read(filepath.Join(r.tools, "launches")), "heal") }

func TestSelfHealChangesOnlyWhatItMay(t *testing.T) {
	t.Parallel()
	r := healRig(t, `{"status":"change","summary":"The suite is slow","runTimeoutMin":240,"model":"m2","note":"Run one test file at a time."}`)
	put(t, r.svc.Dir.Agents(), "Work on the interface.")
	harness := read(r.svc.Dir.HarnessJSON())
	r.issue("go")
	r.contains(r.healEnds(), "changed runTimeoutMin, model, notes", "fedor tune --undo")
	r.contains(read(filepath.Join(r.tools, "heal-prompt.md")), "issue 12, agent-run, 1 tries", "took back:\nnone", "agent-run, try 1")
	r.contains(read(r.svc.Dir.ServiceJSON()), `"runTimeoutMin": 240`, `"healStrikes": 1`)
	r.contains(read(r.svc.Dir.HarnessJSON()), `"model": "m2"`, `"kind": "cursor-cli"`)
	if read(r.svc.Dir.Agents()) != "Work on the interface." || r.git(r.checkout, "status", "--short") != "" {
		t.Fatal("self-heal went out of its bounds")
	}
	r.clock = r.clock.Add(6 * time.Minute)
	r.until("the next run", func() bool { return r.tasks() == 2 })
	r.contains(r.prompt(2), r.svc.Dir.Agents(), "Run one test file at a time.")
	if strings.Contains(r.prompt(2), "Work on the interface.") {
		t.Fatal("the instructions reached the session twice")
	}
	r.settle()
	if r.heals() != 1 {
		t.Fatalf("%d sessions for one problem", r.heals())
	}
	last, _ := settings.Latest(r.svc.Dir)
	if err := settings.Undo(r.svc.Dir, last); err != nil {
		t.Fatal(err)
	}
	if read(r.svc.Dir.ServiceJSON()) != healOften || read(r.svc.Dir.HarnessJSON()) != harness || read(r.svc.Dir.Notes()) != "" {
		t.Fatal("undo did not bring the files back")
	}
	r.setIssue("state", "CLOSED")
	r.until("the task ends", r.gone)
	r.setIssue("state", "OPEN")
	r.event("reopened", "writer", "")
	r.event("labeled", "writer", "go")
	r.setIssue("labels", []string{"go"})
	r.clock = r.clock.Add(time.Hour)
	r.until("a new task is looked at", func() bool { return r.heals() == 2 })
	r.contains(read(filepath.Join(r.tools, "heal-prompt.md")), "- runTimeoutMin, model, notes: The suite is slow")
}

func TestSelfHealProposals(t *testing.T) {
	t.Parallel()
	for proposal, want := range map[string]string{
		`{"status":"change","summary":"More room","maxSlots":50}`:                        "refused: json: unknown field",
		`{"status":"change","summary":"x","retries":{"agent-run":{"maxPauseMin":9999}}}`: "refused: retries.agent-run.maxPauseMin",
		`{"status":"nothing","summary":"The provider is down"}`:                          "nothing to change: The provider is down",
		`{"status":"dispatcher","summary":"The lock leaks"}`:                             "defect of the dispatcher: The lock leaks",
		`{"status":"repository","summary":"The setup script needs a database"}`:          "the cause is in the repository, see issue",
	} {
		r := healRig(t, proposal)
		r.issue("go")
		if got := r.healEnds(); !strings.Contains(got, want) {
			t.Fatalf("%s: %s", proposal, got)
		}
		if read(r.svc.Dir.ServiceJSON()) != healOften {
			t.Fatal("the settings changed")
		}
		if issues := r.gh().list("issues"); strings.Contains(want, "see issue") {
			r.contains(issues[1]["body"].(string), "needs a database", "#12", "fedor-agent")
			if len(issues[1]["labels"].([]any)) != 0 {
				t.Fatal("the new issue starts work")
			}
		} else if len(issues) != 1 {
			t.Fatal("an issue was opened")
		}
	}
}

func TestSelfHealProblems(t *testing.T) {
	t.Parallel()
	r := healRig(t, `{"status":"repository","summary":"x"}`)
	r.runner.fail["issue create"] = true
	r.issue("go")
	r.contains(r.healEnds(), "no issue was opened")

	// A session without a proposal. The service restarts while it runs.
	r = healRig(t, "")
	put(t, filepath.Join(r.tools, "heal"), "sleep 0.5\n")
	r.issue("go")
	r.until("a session", func() bool { return r.healed().PID != 0 })
	r.open()
	r.runner.fail["gh "] = true
	time.Sleep(700 * time.Millisecond)
	r.tick()
	if r.healed().PID == 0 {
		t.Fatal("the result is read when GitHub answers")
	}
	r.runner.fail["gh "] = false
	r.contains(r.healEnds(), "proposed nothing")

	// A session that does not end.
	r = healRig(t, "")
	put(t, filepath.Join(r.tools, "heal"), "sleep 60\n")
	r.issue("go")
	r.until("a session", func() bool { return r.healed().PID != 0 })
	r.clock = r.clock.Add(3 * time.Hour)
	r.contains(r.healEnds(), "proposed nothing")

	// A harness that is gone, and files in the way.
	r = healRig(t, "")
	r.settings(strings.Replace(healOften, `"healEveryTicks":1`, `"healEveryTicks":0`, 1))
	r.issue("go")
	r.until("a retry", r.waits(retry.WaitRetry))
	r.settle()
	if r.heals() != 0 {
		t.Fatal("zero turns self-heal off")
	}
	r.settings(healOften)
	put(t, filepath.Join(r.svc.Dir.State(), "self-heal"), "")
	r.tick()
	r.contains(r.log(), "self-heal: not a directory")
	_ = os.Remove(r.svc.healDir())
	agent := filepath.Join(r.tools, "agent")
	if err := os.Rename(agent, agent+".gone"); err != nil {
		t.Fatal(err)
	}
	r.tick()
	if r.healed().PID != 0 || !r.svc.launchesPaused() {
		t.Fatal("a session without a harness")
	}
	inTheWay(t, r.svc.Dir.Heal())
	r.tick()
	r.contains(r.log(), "self-heal.json")
	r.svc.saveHeal(registry.HealFile{})
}
