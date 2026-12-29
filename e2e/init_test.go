//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type reply struct {
	OK       bool            `json:"ok"`
	Changed  []string        `json:"changed"`
	Result   json.RawMessage `json:"result"`
	Warnings []string        `json:"warnings"`
	Next     string          `json:"next"`
	Error    *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Flag    string `json:"flag"`
	} `json:"error"`
}

// connected makes the checkout look like a real one: its remote names GitHub,
// and git sends that address to the local origin.
func (w *world) connected() {
	w.git(w.checkout, "remote", "set-url", "origin", "https://github.com/owner/example-app.git")
	w.git(w.checkout, "config", "url."+w.origin+".insteadOf", "https://github.com/owner/example-app.git")
}

func (w *world) json(args ...string) reply {
	w.t.Helper()
	out, code := w.fedor(append(args, "--json")...)
	var got reply
	if err := json.NewDecoder(strings.NewReader(out)).Decode(&got); err != nil {
		w.t.Fatalf("%v: %v\n%s", args, err, out)
	}
	if got.OK != (code == 0) || got.Error != nil && got.Error.Code != code {
		w.t.Fatalf("%v: exit %d does not match\n%s", args, code, out)
	}
	return got
}

type status struct {
	Instances []struct {
		Name     string `json:"name"`
		Running  bool   `json:"running"`
		Claiming bool   `json:"claiming"`
		AtLogin  bool   `json:"startsAtLogin"`
		Setup    string `json:"setup"`
		Problem  string `json:"problem"`
		Places   int    `json:"places"`
		Tasks    []struct {
			Issue int `json:"issue"`
			PR    int `json:"pullRequest"`
		} `json:"tasks"`
	} `json:"instances"`
}

func (w *world) status() status {
	w.t.Helper()
	var got status
	answer := w.json("status")
	if err := json.Unmarshal(answer.Result, &got); err != nil || !answer.OK {
		w.t.Fatalf("status: %v %+v", err, answer.Error)
	}
	return got
}

// adopt points the helpers at the instance that fedor init created.
func (w *world) adopt() {
	w.t.Helper()
	w.instance = filepath.Join(w.home, ".fedor", w.status().Instances[0].Name)
	w.write(filepath.Join(w.instance, "settings", "service.json"), `{"tickIntervalMs":100,"accessTtlMs":1}`)
	if out, code := w.fedor("stop"); code != 0 {
		w.t.Fatal(out)
	}
	if out, code := w.fedor("start"); code != 0 {
		w.t.Fatal(out)
	}
}

func (w *world) mergeSetup() {
	w.t.Helper()
	pull := w.gh().list("pulls")[0]
	w.git(w.origin, "update-ref", "refs/heads/main", w.git(w.origin, "rev-parse", pull["head"].(string)))
	w.editGH(func(st ghState) {
		st.list("pulls")[0]["state"] = "MERGED"
		st.list("pulls")[0]["mergedAt"] = "2026-01-01T00:00:00Z"
	})
}

const doneBehaviour = "echo work > work.txt\necho '{\"status\":\"done\",\"summary\":\"Done\"}' > .dispatch/outcome.json\n"

func TestInitConnectsRepositoryAndFirstTicket(t *testing.T) {
	t.Parallel()
	w := newWorld(t, doneBehaviour)
	w.connected()
	w.editGH(func(st ghState) { st["labels"] = []string{"bug"} })
	w.dryInitWritesNothing()
	w.initNeedsConfig()
	got := w.json("init", "--harness", "cursor-cli", "--config", "base", "--no-ci")
	if !got.OK || !strings.Contains(got.Next, "merge the setup pull request https://github.com/") {
		t.Fatalf("reply %+v %+v", got, got.Error)
	}
	w.waitsForTheMerge()
	if _, err := os.Stat(filepath.Join(w.home, ".fedor", "machine", "first-run.json")); err == nil {
		t.Fatal("an ordinary setup recorded the minimal choice")
	}
	w.adopt()
	w.openIssue(12, "Fix login", "Broken.", "go")
	time.Sleep(500 * time.Millisecond)
	if len(w.gh().list("pulls")) != 1 {
		t.Fatal("work started before the setup was merged")
	}
	w.mergeSetup()
	w.until("the first ticket becomes a pull request", func() bool { return len(w.gh().list("pulls")) == 2 })
	w.until("the task is in status", func() bool {
		tasks := w.status().Instances[0].Tasks
		return len(tasks) == 1 && tasks[0].PR > 0
	})
	if out, code := w.fedor("why", "12"); code != 0 || !strings.Contains(out, "waits for a person") {
		t.Fatalf("why %d %s", code, out)
	}
	if got := w.json("remove", "--yes"); got.OK || got.Error.Code != 1 {
		t.Fatalf("removed an instance with a task: %+v", got)
	}
}

// dryInitWritesNothing moves the base branch on GitHub first, so a fetch would
// show in the checkout.
func (w *world) dryInitWritesNothing() {
	w.t.Helper()
	tree := w.git(w.origin, "rev-parse", "refs/heads/main^{tree}")
	w.git(w.origin, "update-ref", "refs/heads/main", w.git(w.origin, "-c", "user.name=a", "-c", "user.email=a@example.com", "commit-tree", tree, "-p", "refs/heads/main", "-m", "Newer"))
	state := func() string {
		_, err := os.Stat(filepath.Join(w.home, ".fedor"))
		return w.git(w.checkout, "for-each-ref") + w.git(w.checkout, "count-objects", "-v") + w.git(w.checkout, "status", "--short") + fmt.Sprint(err == nil)
	}
	before := state()
	if out, code := w.fedor("init", "--harness", "cursor-cli", "--config", "base", "--no-ci", "--dry-run"); code != 0 || !strings.Contains(out, "Would do this") {
		w.t.Fatal(out)
	}
	if after := state(); after != before {
		w.t.Fatalf("a dry run wrote something:\n%s\n%s", before, after)
	}
}

// initNeedsConfig checks that a program is told which answer is missing.
func (w *world) initNeedsConfig() {
	t := w.t
	t.Helper()
	missing := w.json("init")
	if missing.OK || missing.Error.Code != 2 || missing.Error.Flag != "--config" || !strings.Contains(string(missing.Result), `"config": "base"`) {
		t.Fatalf("reply %+v %s", missing, missing.Result)
	}
	if _, err := os.Stat(filepath.Join(w.home, ".fedor")); err == nil {
		t.Fatal("a stopped init wrote files")
	}
}

// waitsForTheMerge checks the instance between init and the merge.
func (w *world) waitsForTheMerge() {
	t := w.t
	t.Helper()
	state := w.status().Instances[0]
	if !state.Running || state.Claiming || !state.AtLogin || !strings.Contains(state.Setup, "waits for the merge") {
		t.Fatalf("status %+v", state)
	}
	if n := len(w.gh()["labels"].([]any)); n != 10 {
		t.Fatalf("labels %v", w.gh()["labels"])
	}
	again := w.json("init", "--config", "base")
	if !again.OK || len(again.Changed) != 0 || !strings.Contains(again.Next, "fedor tune") {
		t.Fatalf("second init %+v", again)
	}
}

func TestInitTakesExistingNamesAndCI(t *testing.T) {
	t.Parallel()
	w := newWorld(t, doneBehaviour)
	w.git(w.checkout, "checkout", "-q", "-b", "trunk")
	w.write(filepath.Join(w.checkout, ".github", "workflows", "tests.yml"), "name: Tests\non:\n  pull_request:\n  push:\n")
	w.write(filepath.Join(w.checkout, "CONTRIBUTING.md"), "Be kind.\n")
	w.git(w.checkout, "add", ".")
	w.git(w.checkout, "commit", "-qm", "ci")
	w.git(w.checkout, "push", "-q", "origin", "trunk")
	w.connected()
	w.editGH(func(st ghState) {
		st["default"] = "trunk"
		st["labels"] = []string{"Go", "Needs Input", "Claimed"}
		st["workflows"] = []string{"Tests"}
		st.add("runs", map[string]any{"id": 7, "sha": "abc", "branch": "trunk", "workflow": "Tests", "status": "completed", "conclusion": "success", "job": "unit"})
	})
	got := w.json("init", "--config", "from-repository")
	if !got.OK {
		t.Fatalf("reply %+v %+v", got, got.Error)
	}
	head := w.gh().list("pulls")[0]["head"].(string)
	process := w.git(w.origin, "show", head+":.fedor/process.json")
	for _, want := range []string{`"baseBranch": "trunk"`, `"go": "Go"`, `"needsInput": "Needs Input"`, `"claimed": "Claimed"`, `"workflow": "Tests"`, `"job": "unit"`} {
		if !strings.Contains(process, want) {
			t.Fatalf("missing %s in %s", want, process)
		}
	}
	if text := w.git(w.origin, "show", head+":SDLC.md"); !strings.Contains(text, "`trunk`") || !strings.Contains(text, "`unit`") {
		t.Fatal(text)
	}
	w.adopt()
	w.mergeSetupTo("trunk")
	w.openIssue(12, "Fix login", "Broken.", "Go")
	defer func() {
		t.Log(w.read(filepath.Join(w.instance, "state", "sdlc-compare", ".dispatch", "session.log")))
	}()
	w.until("work starts under the new process", func() bool { return len(w.gh().list("pulls")) == 2 })
	if base := w.gh().list("pulls")[1]["base"]; base != "trunk" {
		t.Fatalf("base %v", base)
	}
}

func (w *world) mergeSetupTo(base string) {
	w.git(w.origin, "update-ref", "refs/heads/"+base, w.git(w.origin, "rev-parse", w.gh().list("pulls")[0]["head"].(string)))
	w.editGH(func(st ghState) {
		st.list("pulls")[0]["state"], st.list("pulls")[0]["mergedAt"] = "MERGED", "2026-01-01T00:00:00Z"
	})
}

func TestMinimalInitAndServiceCommands(t *testing.T) {
	t.Parallel()
	w := newWorld(t, doneBehaviour)
	w.connected()
	w.editGH(func(st ghState) { st["labels"] = []string{} })
	w.openIssue(12, "Fix login", "Broken.")
	if got := w.json("init", "--config", "minimal"); !got.OK {
		t.Fatalf("reply %+v %+v", got, got.Error)
	}
	if len(w.gh()["labels"].([]any)) != 0 || len(w.gh().list("pulls")) != 0 {
		t.Fatal("the minimal path changed the repository")
	}
	w.adopt()
	w.until("the first pass takes the open issue", func() bool { return len(w.gh().list("pulls")) == 1 })
	if !strings.Contains(w.read(filepath.Join(w.home, ".fedor", "machine", "first-run.json")), "consumed") {
		t.Fatal("the minimal choice may be used again")
	}
	if labels := w.gh().labels(12); labels != "[]" && labels != "null" {
		t.Fatalf("labels %s", labels)
	}
	w.editGH(func(st ghState) {
		st.list("pulls")[0]["state"], st.list("pulls")[0]["mergedAt"] = "MERGED", "2026-01-01T00:00:00Z"
	})
	w.until("the task ends", func() bool { return len(w.status().Instances[0].Tasks) == 0 })

	w.serviceCommands()
	if got := w.json("remove"); got.OK || got.Error.Code != 3 {
		t.Fatalf("remove without --yes: %+v", got)
	}
	if got := w.json("remove", "--yes"); !got.OK || len(w.status().Instances) != 0 {
		t.Fatalf("remove: %+v", got.Error)
	}
}

// serviceCommands runs each command and compares the status after it.
func (w *world) serviceCommands() {
	t := w.t
	t.Helper()
	for _, step := range []struct {
		args                       []string
		running, claiming, atLogin bool
	}{
		{[]string{"pause"}, true, false, true},
		{[]string{"disable"}, false, false, false},
		{[]string{"start", "--all", "--yes"}, true, false, false},
		{[]string{"resume"}, true, true, false},
		{[]string{"enable"}, true, true, true},
		{[]string{"stop", "--dry-run"}, true, true, true},
		{[]string{"stop"}, false, true, true},
	} {
		if got := w.json(step.args...); !got.OK {
			t.Fatalf("%v: %+v", step.args, got.Error)
		}
		if state := w.status().Instances[0]; state.Running != step.running || state.Claiming != step.claiming || state.AtLogin != step.atLogin {
			t.Fatalf("after %v: %+v", step.args, state)
		}
	}
}
