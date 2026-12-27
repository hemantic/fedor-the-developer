package update

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/lock"
	"github.com/hemantic/fedor-the-developer/internal/machine"
	"github.com/hemantic/fedor-the-developer/internal/registry"
)

var background = context.Background()

func eventually(t *testing.T, done func() bool) {
	t.Helper()
	for range 2000 {
		if done() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("it did not happen")
}

const day = 24 * time.Hour

// A release reaches the machine after its delay, and both services run it.
func TestAutoFollowsTheReleases(t *testing.T) {
	t.Parallel()
	r := newRig(t, "1.0.0")
	dir := r.instance()
	r.serve(Unit{Instance: dir.Name}, good)
	r.serve(Unit{Instance: dir.Name, Collectors: true}, good)
	r.publish("1.1.0", time.Hour, false)
	must(t, r.u.Auto(background))
	r.uses("1.0.0")
	if state := r.state(); state.Waiting == nil || state.Waiting.Version != "1.1.0" || state.Checked.IsZero() {
		t.Fatalf("%+v", state)
	}
	must(t, r.u.Auto(background))
	if r.called("/releases") != 1 {
		t.Fatal("it looks once an hour")
	}
	r.list = nil
	r.publish("1.1.0", 25*time.Hour, false)
	r.publish("1.2.0", time.Hour, false)
	r.forget()
	must(t, slotWith(dir, "0.9.0"))
	r.have("0.9.0")
	r.have("0.8.0")
	must(t, r.u.Auto(background))
	r.uses("1.1.0")
	if Previous(r.paths) != "1.0.0" || r.state().Waiting == nil {
		t.Fatal(Previous(r.paths), r.state())
	}
	if _, err := os.Stat(Program(r.paths, "0.9.0")); err != nil {
		t.Fatal("a task still needs this version")
	}
	if _, err := os.Stat(Program(r.paths, "0.8.0")); err == nil {
		t.Fatal("nobody needs this version")
	}
	if r.called("attestation verify") != 1 || r.called("1.1.0/fedor "+Entry+" "+ModeSkills) != 1 {
		t.Fatal(r.calls)
	}
}

// forget makes the next look due.
func (r *rig) forget() {
	state := r.state()
	state.Checked = time.Time{}
	must(r.t, save(r.paths, state))
}

func TestChoice(t *testing.T) {
	t.Parallel()
	r := newRig(t, "1.0.0")
	r.publish("1.1.0", 5*day, false)
	r.publish("1.3.0", 3*day, true)
	r.publish("1.10.0", time.Hour, false)
	r.publish("0.9.0", 9*day, false)
	r.list = append(r.list, map[string]any{"tag_name": "v2.0.0", "draft": true}, map[string]any{"tag_name": "v3.0.0"}, map[string]any{"tag_name": "nightly", "assets": r.list[0]["assets"]})
	list, err := r.u.releases(background)
	must(t, err)
	if len(list) != 4 || list[0].version != "1.10.0" {
		t.Fatal(list)
	}
	for _, item := range []struct {
		current string
		skipped []string
		want    string
	}{
		{"1.0.0", nil, "1.1.0"},
		{"1.0.0", []string{"1.1.0"}, ""},
		{"1.1.0", nil, ""},
		// Its own version was withdrawn, so it does not wait.
		{"1.3.0", nil, "1.10.0"},
		{"dev-1", nil, "1.1.0"},
	} {
		if got, _ := newest(list, item.current, item.skipped, day, time.Now()); got != item.want {
			t.Fatal(item, got)
		}
	}
}

func TestDue(t *testing.T) {
	t.Parallel()
	r := newRig(t, "1.0.0")
	if !Due(r.paths, now) {
		t.Fatal("never looked")
	}
	must(t, SetAuto(r.paths, false, ""))
	if Due(r.paths, now) {
		t.Fatal("off")
	}
	must(t, SetAuto(r.paths, true, "0"))
	must(t, r.u.pin("1.0.0"))
	if Due(r.paths, now) {
		t.Fatal("pinned")
	}
	must(t, r.u.Unpin())
	settings, err := machine.LoadSettings(r.paths)
	if err != nil || settings.Update != (machine.Update{Auto: true}) {
		t.Fatal(settings, err)
	}
	must(t, writeName(currentFile(r.paths), "dev-1"))
	if Due(r.paths, now) {
		t.Fatal("a build of a developer")
	}
	if SetAuto(r.paths, true, "soon") == nil || SetAuto(r.paths, true, "-1") == nil {
		t.Fatal("no number of hours")
	}
	must(t, os.WriteFile(filepath.Join(r.paths.Machine(), "settings.json"), []byte("{"), 0o644))
	if SetAuto(r.paths, true, "") == nil || r.u.Unpin() == nil || Due(r.paths, now) {
		t.Fatal("damaged settings")
	}
}

// A version that cannot verify leaves, and nothing that a session or a person
// did meanwhile is taken back.
func TestRollBack(t *testing.T) {
	t.Parallel()
	for name, react := range map[string]func(Txn, Answer) Answer{
		"cannot work with it: bad slots": func(Txn, Answer) Answer { return Answer{Stage: StageStarting, Starts: 1, Problem: "bad slots"} },
		"started 3 times": func(_ Txn, before Answer) Answer {
			return Answer{Stage: StageStarting, Starts: min(3, before.Starts+1)}
		},
		"did not get ready in time": func(Txn, Answer) Answer { return Answer{Stage: StageStarting, Starts: 1} },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t, "1.0.0")
			must(t, writeName(previousFile(r.paths), "0.9.0"))
			dir := r.instance()
			must(t, slotWith(dir, ""))
			before, err := os.ReadFile(dir.Slots())
			must(t, err)
			result := filepath.Join(dir.Worktrees(), "12-fix", ".dispatch", "outcome.json")
			r.serve(Unit{Instance: dir.Name}, func(txn Txn, answer Answer) Answer {
				if txn.Step != StepVerifying {
					return good(txn, answer)
				}
				// The session ends, and the new version damages a file.
				_ = os.MkdirAll(filepath.Dir(result), 0o755)
				_ = os.WriteFile(result, []byte("{}"), 0o644)
				if answer.Version != txn.New {
					_ = os.WriteFile(dir.Slots(), []byte("{}"), 0o644)
				}
				after := react(txn, answer)
				after.Version = txn.New
				return after
			})
			r.publish("1.1.0", 2*day, false)
			if err := r.u.Auto(background); err == nil || !strings.Contains(err.Error(), name) {
				t.Fatal(err)
			}
			r.uses("1.0.0")
			state := r.state()
			if state.Failure == nil || state.Failure.Version != "1.1.0" || !slices.Equal(state.Skipped, []string{"1.1.0"}) || Previous(r.paths) != "0.9.0" || !strings.Contains(state.Problem, name) {
				t.Fatalf("%+v", state)
			}
			if after, _ := os.ReadFile(dir.Slots()); string(after) != string(before) {
				t.Fatal("the state did not come back")
			}
			if _, err := os.Stat(result); err != nil {
				t.Fatal("the result of the session is lost")
			}
			// The release that failed is not tried again by itself.
			r.forget()
			must(t, r.u.Auto(background))
			r.uses("1.0.0")
		})
	}
}

// A version that ends at once never answers. The starter counts its starts.
func TestVersionThatEndsAtOnce(t *testing.T) {
	t.Parallel()
	r := newRig(t, "1.0.0")
	r.u.Limits.Verify = time.Minute
	dir := r.instance()
	r.serve(Unit{Instance: dir.Name}, func(txn Txn, answer Answer) Answer {
		if txn.Step == StepVerifying {
			line := "1.1.0 daemon run --instance " + dir.Name + "\n"
			_ = os.WriteFile(startsFile(r.paths), []byte("1.1.0 status\n1.1.0 daemon run --collectors --instance "+dir.Name+"\n"+strings.Repeat(line, 4)), 0o644)
			return answer
		}
		return good(txn, answer)
	})
	r.have("1.1.0")
	if _, err := r.u.To(background, "1.1.0"); err == nil || !strings.Contains(err.Error(), "started 3 times") {
		t.Fatal(err)
	}
	r.uses("1.0.0")
}

// A service that hangs in the failed version is started again.
func TestRevive(t *testing.T) {
	t.Parallel()
	r := newRig(t, "1.0.0")
	dir := r.instance()
	unit := r.u.Services.UnitPath(dir.Name)
	must(t, os.MkdirAll(filepath.Dir(unit), 0o755))
	must(t, os.WriteFile(unit, nil, 0o644))
	r.serve(Unit{Instance: dir.Name}, func(txn Txn, answer Answer) Answer {
		if txn.Step == StepBarrier {
			return good(txn, answer)
		}
		return Answer{Version: txn.New, Stage: StageStarting}
	})
	r.have("1.1.0")
	if _, err := r.u.To(background, "1.1.0"); err == nil {
		t.Fatal("it never got ready")
	}
	r.uses("1.0.0")
	if r.called("systemctl --user stop") != 1 || r.called("systemctl --user start") != 1 {
		t.Fatal(r.calls)
	}
}

// A service that does not stop writing keeps the version that it has.
func TestHoldIsLate(t *testing.T) {
	t.Parallel()
	r := newRig(t, "1.0.0")
	dir := r.instance()
	r.serve(Unit{Instance: dir.Name, Collectors: true}, func(_ Txn, answer Answer) Answer { return answer })
	r.have("1.1.0")
	_, err := r.u.To(background, "1.1.0")
	if err == nil || !strings.Contains(err.Error(), dir.Name+".ingress did not stop its work") {
		t.Fatal(err)
	}
	r.uses("1.0.0")
	if len(r.state().Skipped) != 0 {
		t.Fatal("the version did nothing wrong")
	}
}

// Services that ended, and ones that run from a checkout, do not block.
func TestServicesOutsideTheUpdate(t *testing.T) {
	t.Parallel()
	r := newRig(t, "1.0.0")
	dir := r.instance()
	r.serve(Unit{Instance: dir.Name}, func(Txn, Answer) Answer { return Answer{Stage: StageHeld} })
	r.have("1.1.0")
	state := r.state()
	must(t, r.u.switchTo(background, &state, "1.1.0", false))
	r.uses("1.1.0")
	state.Txn = &Txn{ID: "x", Old: "1.1.0", New: "1.0.0", Step: StepVerifying, Since: time.Now(), Expected: []Unit{{Instance: "gone"}}}
	must(t, r.u.finish(background, &state))
}

func TestBack(t *testing.T) {
	t.Parallel()
	r := newRig(t, "1.0.0")
	if _, err := r.u.Back(background); err == nil {
		t.Fatal("there is no earlier version")
	}
	r.publish("1.1.0", time.Hour, false)
	result, err := r.u.Update(background)
	if err != nil || !result.Changed || result.To != "1.1.0" {
		t.Fatal(result, err)
	}
	if again, err := r.u.Update(background); err != nil || again.Changed || again.To != "1.1.0" {
		t.Fatal(again, err)
	}
	back, err := r.u.Back(background)
	if err != nil || back.To != "1.0.0" || !slices.Equal(r.state().Skipped, []string{"1.1.0"}) {
		t.Fatal(back, err, r.state())
	}
	r.list = nil
	r.publish("1.1.0", 2*day, false)
	must(t, r.u.Auto(background))
	r.uses("1.0.0")
	// A person may still ask for it, and then it is not skipped any more.
	if _, err := r.u.Update(background); err != nil || len(r.state().Skipped) != 0 {
		t.Fatal(err, r.state())
	}
}

func TestLook(t *testing.T) {
	t.Parallel()
	r := newRig(t, "1.0.0")
	r.publish("1.1.0", time.Hour, false)
	look, err := r.u.Look(background)
	if err != nil || look.To != "1.1.0" || look.Waiting == nil {
		t.Fatal(look, err)
	}
	r.uses("1.0.0")
}

func TestPin(t *testing.T) {
	t.Parallel()
	r := newRig(t, "1.1.0")
	r.have("1.0.0")
	pinned, err := r.u.To(background, "1.0.0")
	if err != nil || !pinned.Changed {
		t.Fatal(pinned, err)
	}
	if again, err := r.u.To(background, "1.0.0"); err != nil || again.Changed {
		t.Fatal(again, err)
	}
	if _, err := r.u.Update(background); err == nil || !strings.Contains(err.Error(), "--unpin") {
		t.Fatal(err)
	}
}

// Going back must not lose what the newer version wrote.
func TestDowngradeIsRefused(t *testing.T) {
	t.Parallel()
	r := newRig(t, "1.1.0")
	r.have("1.0.0")
	must(t, writeName(previousFile(r.paths), "1.0.0"))
	r.about["1.0.0"] = About{Version: "1.0.0", State: StateFormat - 1}
	if _, err := r.u.Back(background); err == nil || !strings.Contains(err.Error(), "work would be lost") {
		t.Fatal(err)
	}
	r.uses("1.1.0")
}

// A process that dies at any step leaves one usable version.
func TestInterrupted(t *testing.T) {
	t.Parallel()
	for name, item := range map[string]struct {
		step    Step
		current string
		want    string
	}{
		"before the new version was active": {StepBarrier, "1.0.0", "1.0.0"},
		"between the files and the step":    {StepBarrier, "1.1.0", "1.0.0"},
		"while it verifies":                 {StepVerifying, "1.1.0", "1.1.0"},
		"while the old one comes back":      {StepRollingBack, "1.1.0", "1.0.0"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t, item.current)
			r.have("1.0.0")
			r.have("1.1.0")
			dir := r.instance()
			r.serve(Unit{Instance: dir.Name}, good)
			txn := &Txn{ID: "x", Old: "1.0.0", New: "1.1.0", Step: item.step, Since: time.Now(), Expected: []Unit{{Instance: dir.Name}}}
			must(t, writeName(recoverFile(r.paths), "1.0.0"))
			must(t, save(r.paths, State{Txn: txn, Failure: &Failure{Reason: "it hung"}}))
			if !Orphaned(r.paths) {
				t.Fatal("nobody works on it")
			}
			must(t, r.u.Resume(background))
			r.uses(item.want)
			must(t, r.u.Resume(background))
		})
	}
}

// Only one process works on a switch, and one that is stopped leaves it open.
func TestResumeWaitsForNobody(t *testing.T) {
	t.Parallel()
	r := newRig(t, "1.1.0")
	r.have("1.0.0")
	hold, ok, err := lock.Try(lockPath(r.paths))
	if err != nil || !ok || Orphaned(r.paths) {
		t.Fatal(ok, err)
	}
	must(t, r.u.Resume(background))
	if _, err := r.u.Update(background); err == nil || !strings.Contains(err.Error(), "another update") {
		t.Fatal(err)
	}
	must(t, hold.Close())
	dir := r.instance()
	r.serve(Unit{Instance: dir.Name}, func(_ Txn, answer Answer) Answer { return answer })
	must(t, save(r.paths, State{Txn: &Txn{ID: "x", Old: "1.0.0", New: "1.1.0", Step: StepVerifying, Since: time.Now(), Expected: []Unit{{Instance: dir.Name}}}}))
	stopped, stop := context.WithCancel(background)
	stop()
	if err := r.u.Resume(stopped); err == nil || r.state().Txn == nil {
		t.Fatal("the next process has to go on", err)
	}
	if _, err := r.u.Update(stopped); err == nil {
		t.Fatal("the open switch comes first")
	}
}

// A question of the new version becomes one issue, and the machine stays.
func TestQuestion(t *testing.T) {
	t.Parallel()
	r := newRig(t, "1.0.0")
	dir := r.instance()
	policy := registry.PolicyFile{}
	policy.Process.Labels.NeedsInput = "needs-input"
	must(t, registry.SavePolicy(dir.Policy(), policy))
	r.publish("1.1.0", 2*day, false)
	r.doubts[ModeCheck+"1.1.0"] = "service.json: unknown key"
	for range 2 {
		r.forget()
		if err := r.u.Auto(background); err == nil || !strings.Contains(err.Error(), "cannot use the settings of "+dir.Name) {
			t.Fatal(err)
		}
	}
	r.uses("1.0.0")
	question := r.state().Question
	if question == nil || question.Issue != 77 || question.Repository != "owner/example-app" || r.called("--title Fedor cannot update") != 1 || r.called("needs-input") != 1 {
		t.Fatalf("%+v %v", question, r.calls)
	}
	// GitHub does not close the issue the first time.
	delete(r.doubts, ModeCheck+"1.1.0")
	r.fail["issue close 77"] = true
	r.forget()
	must(t, r.u.Auto(background))
	r.uses("1.1.0")
	if r.state().Question == nil {
		t.Fatal("the issue is still open")
	}
	r.fail["issue close 77"] = false
	state := r.state()
	r.u.answered(background, &state)
	if state.Question != nil {
		t.Fatal("the question is answered")
	}
}

func TestQuestionWithoutAnInstance(t *testing.T) {
	t.Parallel()
	r := newRig(t, "1.0.0")
	state := State{}
	r.u.ask(background, &state, "1.1.0", Doubt{Text: "the machine settings"})
	if state.Question == nil || state.Question.Issue != 0 || (Doubt{}).place() != "this machine" {
		t.Fatal(state.Question)
	}
}
