package loop

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/ingress"
	"github.com/hemantic/fedor-the-developer/internal/machine"
	"github.com/hemantic/fedor-the-developer/internal/registry"
)

const sentryScope = `{"sentry":{"org":"example","project":"example-app","minEvents":5,"noise":["ResizeObserver loop"]%s}}`

// collector is the second process of the instance, with its own view of files.
func (r *rig) collector() *Service {
	r.t.Helper()
	svc, err := Open(r.svc.Home, r.name, r.checkout, r.runner)
	noError(r.t, err)
	svc.Now = func() time.Time { return r.clock }
	svc.collects = true
	r.t.Cleanup(func() {
		for _, session := range svc.Sessions {
			_ = session.Stop(context.Background())
		}
	})
	return svc
}

func collecting(t *testing.T, start, items string) (*rig, *Service) {
	t.Helper()
	r := newRig(t, doneWork)
	r.repoFile(".fedor/ingress.json", fmt.Sprintf(sentryScope, start))
	put(t, filepath.Join(r.tools, "servers"), "example-sentry: https://mcp.example.com - ready\nother: x\n")
	put(t, r.svc.Dir.IngressJSON(), `{"sentry":{"enabled":true}}`)
	r.found(items)
	r.tick()
	r.settle()
	return r, r.collector()
}

// found is what the next session returns.
func (r *rig) found(items string) { r.returns(`{"answered":true,"items":[` + items + `]}`) }

func (r *rig) returns(answer string) {
	quoted := strings.ReplaceAll(answer, `"`, `\"`)
	put(r.t, filepath.Join(r.tools, "collect"), "cat <<'END'\n"+`{"type":"assistant","message":{"content":[{"type":"text","text":"`+quoted+`"}]}}`+"\n"+`{"type":"result","is_error":false}`+"\nEND\n")
}

func problem(id, title string, events int) string {
	return fmt.Sprintf(`{"id":%q,"url":"https://example.sentry.io/issues/1","title":%q,"place":"app/login","level":"error","events":%d}`, id, title, events)
}

func (r *rig) collects() int {
	return strings.Count(read(filepath.Join(r.tools, "launches")), "collect")
}

func (r *rig) ingress() ingress.State {
	r.t.Helper()
	state, err := ingress.Load(r.svc.Dir.Ingress())
	noError(r.t, err)
	return state
}

// check runs the collectors until their session ended and was read.
func (r *rig) check(svc *Service) {
	r.t.Helper()
	before := r.collects()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		noError(r.t, svc.Collect(bg))
		if r.collects() > before && r.ingress().PID == 0 {
			return
		}
	}
	r.t.Fatalf("no check: %+v\n%s", r.ingress(), r.log())
}

func (r *rig) titled(text string) []map[string]any {
	var out []map[string]any
	for _, item := range r.gh().list("issues") {
		if strings.Contains(item["title"].(string), text) {
			out = append(out, item)
		}
	}
	return out
}

func (r *rig) closeAs(number any, reason string) {
	r.editGH(func(st ghState) {
		for _, item := range st.list("issues") {
			if item["number"] == number {
				item["state"], item["reason"], item["closed"], item["updated"] = "CLOSED", reason, time.Now(), time.Now()
			}
		}
	})
}

func TestCollectSentry(t *testing.T) {
	t.Parallel()
	r, svc := collecting(t, "", problem("APP-1", "Login fails", 9)+","+problem("APP-2", "Rare", 2)+","+problem("APP-3", "ResizeObserver loop limit", 90)+`,{"id":"APP-4"}`)
	r.check(svc)
	issues := r.gh().list("issues")
	if len(issues) != 1 || issues[0]["title"] != "Sentry: Login fails" {
		t.Fatal(issues)
	}
	first := issues[0]["number"]
	r.contains(r.log(), "1 entries of sentry were refused")
	r.contains(issues[0]["body"].(string), "<!-- intake:sentry:APP-1 -->", "https://example.sentry.io/issues/1", "- Events: 9")
	if dir := read(filepath.Join(r.tools, "collect-dir")); !strings.Contains(dir, "/state/ingress/sentry") {
		t.Fatal("the session ran in " + dir)
	}
	r.contains(read(filepath.Join(r.tools, "collect-prompt.md")), `organization "example"`, "change nothing")
	// A manual source starts nothing, and nothing is due before an hour is over.
	r.settle()
	noError(t, svc.Collect(bg))
	if r.tasks() != 0 || r.collects() != 1 {
		t.Fatal("a manual issue started, or the check came too early")
	}

	// The same comment follows the problem, and a rare problem grew.
	r.clock = r.clock.Add(61 * time.Minute)
	r.found(problem("APP-1", "Login fails", 12) + "," + problem("APP-2", "Rare", 6))
	r.check(svc)
	r.contains(r.said(), "- Events: 12")
	if len(r.titled("Rare")) != 1 {
		t.Fatal("the threshold is passed")
	}
	r.clock = r.clock.Add(61 * time.Minute)
	r.found(problem("APP-1", "Login fails", 13) + "," + problem("APP-2", "Rare", 6))
	r.check(svc)
	if r.contains(r.said(), "- Events: 13"); strings.Contains(r.said(), "- Events: 12") {
		t.Fatal("the comment is not the same one")
	}

	// Not planned stays closed. Completed comes back a week later.
	r.closeAs(first, "completed")
	r.closeAs(r.titled("Rare")[0]["number"], "not_planned")
	r.clock = time.Now().Add(6 * 24 * time.Hour)
	r.check(svc)
	if len(r.gh().list("issues")) != 2 {
		t.Fatal("too early")
	}
	r.clock = time.Now().Add(8 * 24 * time.Hour)
	r.check(svc)
	again := r.titled("Login fails")
	if len(again) != 2 || len(r.titled("Rare")) != 1 {
		t.Fatal(r.gh().list("issues"))
	}
	r.contains(again[1]["body"].(string), fmt.Sprintf("closed as completed in #%v", first))
}

func TestCollectedIssueStarts(t *testing.T) {
	t.Parallel()
	r, svc := collecting(t, `,"start":"auto"`, problem("APP-1", "Login fails", 9))
	r.check(svc)
	r.until("the agent takes it", func() bool { return r.tasks() == 1 })
}

func TestCollectedIssueStartsWithoutLabels(t *testing.T) {
	t.Parallel()
	r, svc := collecting(t, `,"start":"auto"`, problem("APP-1", "Login fails", 9))
	svc.Record.Declined = []string{"labels"}
	r.check(svc)
	r.contains(r.said(), "/go")
}

func TestSourceFails(t *testing.T) {
	t.Parallel()
	r, svc := collecting(t, "", "")
	r.returns(`{"answered":false,"problem":"The login has expired.","items":[]}`)
	for i := range 4 {
		if len(r.titled("cannot read")) != 0 {
			t.Fatal("too early", i)
		}
		r.check(svc)
		r.clock = r.clock.Add(2 * time.Hour)
	}
	told := r.titled("Fedor cannot read Sentry")
	if len(told) != 1 || !strings.Contains(fmt.Sprint(told[0]["labels"]), "needs-input") {
		t.Fatal(told)
	}
	r.contains(told[0]["body"].(string), "The login has expired.")
	// Once a day is enough now, and one issue is enough.
	before := r.collects()
	noError(t, svc.Collect(bg))
	if r.collects() != before {
		t.Fatal("a try after two hours")
	}
	r.clock = r.clock.Add(24 * time.Hour)
	r.check(svc)
	if len(r.titled("cannot read")) != 1 {
		t.Fatal("a second issue")
	}
	r.clock = r.clock.Add(25 * time.Hour)
	r.found("")
	r.check(svc)
	if r.titled("cannot read")[0]["state"] != "CLOSED" {
		t.Fatal("the source answers again")
	}
}

func TestSourceWithoutServerOrScope(t *testing.T) {
	t.Parallel()
	r, svc := collecting(t, "", "")
	put(t, filepath.Join(r.tools, "servers"), "other: x\n")
	noError(t, svc.Collect(bg))
	if source := r.ingress().Sources["sentry"]; source.Failed != 1 || !strings.Contains(source.Problem, "has no MCP server") {
		t.Fatal(source)
	}
	r.repoFile(".fedor/ingress.json", `{}`)
	r.git(r.checkout, "fetch", "-q", "origin")
	r.clock = r.clock.Add(time.Hour)
	noError(t, svc.Collect(bg))
	if source := r.ingress().Sources["sentry"]; !strings.Contains(source.Problem, "sentry.org, sentry.project is not set") || r.collects() != 0 {
		t.Fatal(source)
	}
}

func TestCollectorsWait(t *testing.T) {
	t.Parallel()
	r, svc := collecting(t, "", "")
	stopped := func(want string) {
		t.Helper()
		noError(t, svc.Collect(bg))
		if state := r.ingress(); !strings.Contains(state.Problem, want) || r.collects() != 0 {
			t.Fatalf("want %q: %+v", want, state)
		}
	}
	noError(t, registry.SaveClaiming(r.svc.Dir.Claiming(), registry.Claiming{Paused: true}))
	stopped("paused")
	put(t, r.svc.Dir.Claiming(), "{")
	stopped("claiming.json")
	noError(t, registry.SaveClaiming(r.svc.Dir.Claiming(), registry.Claiming{}))
	r.runner.fail["issues?state=all"] = true
	stopped("the issues were not read")
	r.runner.fail = map[string]bool{"ls-remote": true, "fetch": true}
	stopped("refused")
	r.runner.fail = map[string]bool{}
	r.set("remaining", map[string]int{"core": 0})
	r.clock = r.clock.Add(time.Minute)
	stopped("budget")
	r.set("remaining", map[string]int{})
	r.clock = r.clock.Add(2 * time.Hour)
	// The dispatcher's limit of sessions holds for the collectors too.
	noError(t, machine.SaveSettings(r.svc.Home, machine.Settings{MaxSessions: 1}))
	other := machine.Pool{Home: r.svc.Home, Instance: "other-app-1", Own: 1, Now: svc.now, Patience: time.Hour}
	if ok, err := other.Take("12", machine.KindWork); !ok || err != nil {
		t.Fatal(ok, err)
	}
	noError(t, svc.Collect(bg))
	if r.collects() != 0 {
		t.Fatal("no place was free")
	}
	put(t, r.svc.Dir.IngressJSON(), "{")
	stopped("the last valid settings stay in effect")
	// A new process has no earlier settings to go on with.
	svc = r.collector()
	stopped("ingress.json")
	put(t, r.svc.Dir.Policy(), "{")
	stopped("policy.json")
	noError(t, os.Remove(r.svc.Dir.Policy()))
	stopped("no active process")
	put(t, r.svc.Dir.Ingress(), "{")
	if svc.Collect(bg) == nil {
		t.Fatal("a damaged state")
	}
}

func TestCollectorsLeaveTheRoleToItsHolder(t *testing.T) {
	t.Parallel()
	r, _ := collecting(t, "", problem("APP-1", "Login fails", 9))
	o := r.beside("example-app-def456", `{}`)
	put(t, o.svc.Dir.IngressJSON(), `{"sentry":{"enabled":true}}`)
	o.tick()
	o.settle()
	other := o.collector()
	noError(t, other.Collect(bg))
	if state := o.ingress(); !strings.Contains(state.Problem, "another instance has the role") {
		t.Fatal(state)
	}
}

func TestInterruptedOpening(t *testing.T) {
	t.Parallel()
	r, svc := collecting(t, `,"start":"auto"`, problem("APP-1", "Login fails", 9))
	// The issue was opened, but its label and the end of the check were lost.
	r.runner.fail["--add-label"] = true
	r.check(svc)
	if len(r.gh().list("issues")) != 1 || len(r.ingress().Pending) != 1 {
		t.Fatal(r.ingress())
	}
	delete(r.runner.fail, "--add-label")
	noError(t, svc.Collect(bg))
	if len(r.ingress().Pending) != 0 || !strings.Contains(r.labels(), "go") {
		t.Fatal(r.ingress())
	}
	// A refused opening is forgotten, and the next check opens the issue.
	r.found(problem("APP-7", "Second", 9))
	r.runner.fail["issue create"] = true
	r.clock = r.clock.Add(61 * time.Minute)
	r.check(svc)
	state := r.ingress()
	svc.open(bg, stepInput{}, &state, ingress.Action{Key: "sentry:APP-7"})
	if len(state.Pending) != 1 {
		t.Fatal(state.Pending)
	}
	r.runner.fail = map[string]bool{}
	r.clock = r.clock.Add(61 * time.Minute)
	r.check(svc)
	if len(r.titled("Second")) != 1 {
		t.Fatal("not opened")
	}
}

func TestHarnessProblemIsNoSourceProblem(t *testing.T) {
	t.Parallel()
	r, svc := collecting(t, "", "")
	put(t, filepath.Join(r.tools, "collect"), "echo 'Not logged in'\n")
	r.check(svc)
	if state := r.ingress(); state.Sources["sentry"].Failed != 0 {
		t.Fatal(state)
	}
	if pause, _ := registry.LoadHarnessPause(r.svc.Dir.HarnessPause()); !strings.Contains(pause.Reason, "not logged in") {
		t.Fatal(pause)
	}
}

func TestLongCheckIsStopped(t *testing.T) {
	t.Parallel()
	r, svc := collecting(t, "", "")
	put(t, filepath.Join(r.tools, "collect"), "sleep 60\n")
	noError(t, svc.Collect(bg))
	noError(t, svc.Collect(bg))
	if r.ingress().PID == 0 {
		t.Fatal("the session runs")
	}
	r.clock = r.clock.Add(readLimit)
	r.check2(svc)
	if r.ingress().Sources["sentry"].Failed != 1 {
		t.Fatal(r.ingress())
	}
}

// check2 ends the check that runs already.
func (r *rig) check2(svc *Service) {
	r.t.Helper()
	for deadline := time.Now().Add(20 * time.Second); r.ingress().PID != 0; time.Sleep(10 * time.Millisecond) {
		noError(r.t, svc.Collect(bg))
		if time.Now().After(deadline) {
			r.t.Fatal("the session did not end")
		}
	}
}

func brokenRig(t *testing.T) (*rig, *Service) {
	t.Helper()
	r := ciRig(t, doneWork)
	put(t, r.svc.Dir.IngressJSON(), `{"maxOpen":0,"brokenBase":{"enabled":true}}`)
	return r, r.collector()
}

func TestBrokenBase(t *testing.T) {
	t.Parallel()
	r, svc := brokenRig(t)
	noError(t, svc.Collect(bg))
	r.ci(r.baseSHA(), "main", "completed", "startup_failure")
	noError(t, svc.Collect(bg))
	if len(r.gh().list("issues")) != 0 {
		t.Fatal("a lost runner says nothing about the branch")
	}
	r.ci(r.baseSHA(), "main", "completed", "failure")
	noError(t, svc.Collect(bg))
	noError(t, svc.Collect(bg))
	issues := r.titled("The checks fail on main")
	if len(issues) != 1 || len(r.ingress().Pending) != 0 {
		t.Fatal(r.gh().list("issues"), r.log())
	}
	r.contains(issues[0]["body"].(string), "Failed checks: check.", "<!-- intake:broken-base:")
	// Another commit is red too.
	r.repoFile("other.txt", "x")
	r.ci(r.baseSHA(), "main", "completed", "failure")
	noError(t, svc.Collect(bg))
	if r.contains(r.said(), "The checks still fail"); len(r.titled("The checks fail")) != 1 {
		t.Fatal("a second issue")
	}
	// Somebody closed it by hand: the same commit gets no new one.
	r.closeAs(issues[0]["number"], "completed")
	noError(t, svc.Collect(bg))
	r.ci(r.baseSHA(), "main", "in_progress", "")
	noError(t, svc.Collect(bg))
	if len(r.titled("The checks fail")) != 2 {
		t.Fatal("the later commit is another problem")
	}
	noError(t, svc.Collect(bg))
	r.closeAs(r.titled("The checks fail")[1]["number"], "completed")
	noError(t, svc.Collect(bg))
	if len(r.titled("The checks fail")) != 2 {
		t.Fatal("closed by a person")
	}
}

func TestBrokenBaseRepairs(t *testing.T) {
	t.Parallel()
	r, svc := brokenRig(t)
	r.ci(r.baseSHA(), "main", "completed", "failure")
	noError(t, svc.Collect(bg))
	r.editGH(func(st ghState) { st.list("issues")[0]["assignees"] = []string{"writer"} })
	r.ci(r.baseSHA(), "main", "completed", "success")
	noError(t, svc.Collect(bg))
	if r.gh().list("issues")[0]["state"] != "OPEN" {
		t.Fatal("somebody works on it")
	}
	r.editGH(func(st ghState) {
		st.list("issues")[0]["assignees"] = []string{}
		st.list("issues")[0]["updated"] = time.Now().Add(time.Hour)
	})
	r.runner.fail["issue close"] = true
	noError(t, svc.Collect(bg))
	r.runner.fail = map[string]bool{}
	noError(t, svc.Collect(bg))
	if r.gh().list("issues")[0]["state"] != "CLOSED" {
		t.Fatal(r.ingress())
	}
	r.contains(r.said(), "The checks pass on `main` again.")
}

func TestCommentsOfTheCollectorsFail(t *testing.T) {
	t.Parallel()
	r, svc := collecting(t, "", problem("APP-1", "Login fails", 9))
	r.check(svc)
	r.runner.fail["comments"] = true
	r.found(problem("APP-1", "Login fails", 10))
	r.clock = r.clock.Add(61 * time.Minute)
	r.check(svc)
	if r.ingress().Known["sentry:APP-1"].Said != "" {
		t.Fatal("nothing was said")
	}
}

func TestRunCollectors(t *testing.T) {
	t.Parallel()
	r, svc := collecting(t, "", "")
	r.settings(`{"ingressTickIntervalMs":10}`)
	ctx, cancel := context.WithCancel(bg)
	ended := make(chan error)
	go func() { ended <- svc.RunCollectors(ctx) }()
	for deadline := time.Now().Add(20 * time.Second); r.ingress().Sources["sentry"].Checked.IsZero(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal(r.ingress())
		}
	}
	// A check that runs now may still replace the damaged file.
	for deadline := time.Now().Add(20 * time.Second); !strings.Contains(r.log(), "collectors: state/ingress.json"); time.Sleep(10 * time.Millisecond) {
		put(t, r.svc.Dir.Ingress(), "{")
		if time.Now().After(deadline) {
			t.Fatal(r.log())
		}
	}
	cancel()
	noError(t, <-ended)
}

func TestCollectorFiles(t *testing.T) {
	t.Parallel()
	svc, in, _ := bare(t, [2]string{"mcp list", "sentry: ready\n"}, [2]string{"issue create", ""})
	in.layers.Harness = config.Harness{Kind: "claude-code"}
	state, err := ingress.Load(svc.Dir.Ingress())
	noError(t, err)
	svc.open(bg, in, &state, ingress.Action{Key: "sentry:1", Title: "x"})
	svc.logged(t, "no issue about sentry:1")
	inTheWay(t, filepath.Join(svc.Dir.State(), "ingress"))
	noError(t, os.RemoveAll(filepath.Join(svc.Dir.State(), "ingress")))
	put(t, filepath.Join(svc.Dir.State(), "ingress"), "")
	svc.startRead(bg, in, &state, "sentry")
	svc.logged(t, "ingress")
	noError(t, os.Remove(filepath.Join(svc.Dir.State(), "ingress")))
	put(t, filepath.Join(svc.Dir.State(), "ingress", "sentry", ".dispatch"), "")
	svc.startRead(bg, in, &state, "sentry")
	if state.PID != 0 {
		t.Fatal("no session")
	}
	inTheWay(t, svc.Dir.Ingress())
	svc.open(bg, in, &state, ingress.Action{Key: "sentry:2", Title: "x"})
	if _, known := state.Known["sentry:2"]; known {
		t.Fatal("the wish was not saved")
	}
}
