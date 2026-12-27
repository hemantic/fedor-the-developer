package loop

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/e2e/testdata/ghstate"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/home"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/proc"
	"github.com/hemantic/fedor-the-developer/internal/registry"
)

// agentScript acts like a harness. It writes an outcome only when the prompt
// asks for one. The behaviour file sees the run number as $n.
const agentScript = `#!/bin/sh
here=$(cd "$(dirname "$0")" && pwd)
prompt=.dispatch/prompt.md
if [ "$1 $2" = "mcp list" ]; then
  cat "$here/servers"
  exit
fi
if grep -q 'Read one outside system' "$prompt"; then
  echo collect >> "$here/launches"
  pwd > "$here/collect-dir"
  cp "$prompt" "$here/collect-prompt.md"
  . "$here/collect"
  exit 0
fi
if grep -q 'Compare SDLC.md' "$prompt"; then
  digest=$(sed -n 's/^digest \([a-f0-9]*\)$/\1/p' "$prompt" | head -1)
  echo compare >> "$here/launches"
  [ -f "$here/compare" ] && . "$here/compare"
  exit 0
fi
if grep -q 'Repair .fedor/' "$prompt"; then
  echo repair >> "$here/launches"
  . "$here/repair"
  exit 0
fi
if grep -q 'Look at a repeated failure' "$prompt"; then
  cp "$prompt" "$here/heal-prompt.md"
  echo heal >> "$here/launches"
  . "$here/heal"
  exit 0
fi
if grep -q 'Recover stopped tasks' "$prompt"; then
  cp "$prompt" "$here/rescue-prompt.md"
  echo rescue >> "$here/launches"
  [ -f "$here/rescue" ] && . "$here/rescue"
  exit 0
fi
if grep -q 'Make one small change' "$prompt"; then
  echo mend >> "$here/launches"
  . "$here/mend"
  exit 0
fi
if grep -q 'You are the reviewer' "$prompt"; then
  cp "$prompt" "$here/review-prompt.md"
  echo review >> "$here/launches"
  . "$here/review"
  exit 0
fi
n=1
# Two sessions that start together must not get the same number.
while ! (set -C; : > "$here/run-$n") 2>/dev/null; do
  [ -d "$here" ] || exit 1 # The test is over.
  n=$((n + 1))
done
cp "$prompt" "$here/prompt-$n.md"
echo "task $n" >> "$here/launches"
grep -q 'outcome.json' "$prompt" || exit 0
. "$here/behaviour"
`

const (
	validCompare = "echo \"{\\\"status\\\":\\\"valid\\\",\\\"digest\\\":\\\"$digest\\\"}\" > .dispatch/sdlc-compare.json\n"
	doneWork     = "echo \"run $n\" >> work.txt\necho '{\"status\":\"done\",\"summary\":\"Fixed the login\"}' > .dispatch/outcome.json\n"
)

// faults is a real runner that fails the calls whose text contains a needle.
type faults struct {
	fail map[string]bool

	// failAt refuses exactly one call by its number.
	mu     sync.Mutex
	calls  int
	failAt int
	failed string
	// before runs ahead of each call.
	before func(call string)
}

func (f *faults) refuses(call string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.calls != f.failAt {
		return false
	}
	f.failed = call
	return true
}

func (f *faults) LookPath(name string) (string, error) { return proc.OS{}.LookPath(name) }

func (f *faults) Run(ctx context.Context, dir, name string, args ...string) (proc.Result, error) {
	call := filepath.Base(name) + " " + strings.Join(args, " ")
	if f.before != nil {
		f.before(call)
	}
	if f.refuses(call) {
		return proc.Result{}, ferr.New(ferr.KindProcess, "refused once")
	}
	for needle, on := range f.fail {
		if on && strings.Contains(call, needle) {
			return proc.Result{}, ferr.New(ferr.KindProcess, "refused "+needle)
		}
	}
	if filepath.Base(name) == "gh" {
		return serveGH(filepath.Dir(name), args)
	}
	return proc.OS{}.Run(ctx, dir, name, args...)
}

// serveGH answers like the stand-in program of the end-to-end tests, without a
// new process for every call.
func serveGH(tools string, args []string) (proc.Result, error) {
	out, code := ghstate.Serve(tools, args)
	if code != 0 {
		return proc.Result{ExitCode: code, Stderr: out + "\n"}, ferr.New(ferr.KindProcess, "gh "+strings.Join(args, " ")+" failed: "+out)
	}
	return proc.Result{Stdout: out}, nil
}

type rig struct {
	t        *testing.T
	svc      *Service
	runner   *faults
	tools    string
	origin   string
	checkout string
	clock    time.Time
	name     string
}

type ghState map[string]any

func (st ghState) list(name string) []map[string]any {
	raw, _ := st[name].([]any)
	var out []map[string]any
	for _, item := range raw {
		out = append(out, item.(map[string]any))
	}
	return out
}

func (st ghState) add(name string, item map[string]any) {
	raw, _ := st[name].([]any)
	st[name] = append(raw, item)
}

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
}

func read(path string) string {
	data, _ := os.ReadFile(path)
	return string(data)
}

// tempRoot is a directory that a helper session may still write to for a
// moment after its test ended.
func tempRoot(t *testing.T) string {
	t.Helper()
	root, err := os.MkdirTemp("", "rig")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for range 100 {
			if err = os.RemoveAll(root); err == nil {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Error(err)
	})
	return root
}

func newRig(t *testing.T, behaviour string) *rig {
	t.Helper()
	root := resolvePath(tempRoot(t))
	r := &rig{t: t, runner: &faults{fail: map[string]bool{}}, tools: filepath.Join(root, "tools"), origin: filepath.Join(root, "origin.git"), checkout: filepath.Join(root, "example-app"), clock: time.Now(), name: "example-app-abc123"}
	put(t, filepath.Join(r.tools, "agent"), agentScript)
	put(t, filepath.Join(r.tools, "behaviour"), behaviour)
	put(t, filepath.Join(r.tools, "compare"), validCompare)
	put(t, filepath.Join(r.tools, "launches"), "")
	put(t, filepath.Join(r.checkout, "README.md"), "# example\n")
	r.git(root, "init", "-q", "--bare", "-b", "main", r.origin)
	// Housekeeping after every push only slows the tests down.
	r.git(r.origin, "config", "receive.autogc", "false")
	r.git(r.origin, "config", "gc.auto", "0")
	r.git(r.origin, "config", "maintenance.auto", "false")
	r.git(r.checkout, "init", "-q", "-b", "main")
	r.git(r.checkout, "config", "gc.auto", "0")
	r.git(r.checkout, "config", "maintenance.auto", "false")
	r.git(r.checkout, "config", "user.name", "t")
	r.git(r.checkout, "config", "user.email", "t@example.com")
	r.git(r.checkout, "remote", "add", "origin", r.origin)
	r.push("init")
	r.saveGH(ghState{
		"login": "operator", "default": "main", "origin": r.origin, "nextId": 100,
		"perms":  map[string]string{"operator": "admin", "writer": "write", "stranger": "read"},
		"labels": []string{"go", "plan-required", "approved", "land", "1. claimed", "2. plan", "3. review", "needs-input", "blocked"},
	})
	r.create(`{}`)
	return r
}

// open starts a new service process on the same state.
func (r *rig) open() {
	r.t.Helper()
	root := filepath.Join(filepath.Dir(r.checkout), "home")
	svc, err := Open(home.New(root), r.name, r.checkout, r.runner)
	if err != nil {
		r.t.Fatal(err)
	}
	svc.Now = func() time.Time { return r.clock }
	r.svc = svc
}

// second is another instance of the same repository on another machine. It has
// its own checkout and files, and shares GitHub, the agent, and the clock.
func (r *rig) second(name, service string) *rig {
	r.t.Helper()
	root := filepath.Join(filepath.Dir(r.tools), name)
	o := &rig{t: r.t, runner: &faults{fail: map[string]bool{}}, tools: r.tools, origin: r.origin, checkout: filepath.Join(root, "example-app"), clock: r.clock, name: name}
	r.git(filepath.Dir(r.tools), "clone", "-q", r.origin, o.checkout)
	r.git(o.checkout, "config", "user.name", name)
	r.git(o.checkout, "config", "user.email", "t@example.com")
	o.create(service)
	return o
}

// beside is another instance on the same machine that shares the checkout.
func (r *rig) beside(name, service string) *rig {
	r.t.Helper()
	o := &rig{t: r.t, runner: &faults{fail: map[string]bool{}}, tools: r.tools, origin: r.origin, checkout: r.checkout, clock: r.clock, name: name}
	o.create(service)
	return o
}

// create makes the files of the instance and opens its service.
func (r *rig) create(service string) {
	r.t.Helper()
	paths := home.New(filepath.Join(filepath.Dir(r.checkout), "home"))
	dir, err := instance.Create(paths, instance.Record{Name: r.name, Repository: "owner/example-app", Checkout: r.checkout})
	if err != nil {
		r.t.Fatal(err)
	}
	put(r.t, dir.HarnessJSON(), `{"kind":"cursor-cli","command":"`+filepath.Join(r.tools, "agent")+`","ghCommand":"`+filepath.Join(r.tools, "gh")+`"}`)
	r.settings(service)
	r.open()
	r.t.Cleanup(func() {
		// A job may still be starting a session.
		r.svc.jobs.wait.Wait()
		for _, session := range r.svc.Sessions {
			_ = session.Stop(context.Background())
		}
		r.svc.jobs.wait.Wait()
	})
}

func (r *rig) settings(service string) {
	dir := filepath.Join(filepath.Dir(r.checkout), "home", r.name, "settings")
	put(r.t, filepath.Join(dir, "service.json"), service)
}

func (r *rig) git(dir string, args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// push commits everything in the checkout to main on GitHub.
func (r *rig) push(subject string) {
	r.t.Helper()
	r.git(r.checkout, "add", "-A")
	r.git(r.checkout, "commit", "-q", "-m", subject)
	r.git(r.checkout, "push", "-q", "origin", "HEAD:main")
}

func (r *rig) repoFile(name, text string) {
	put(r.t, filepath.Join(r.checkout, name), text)
	r.push(name)
}

func (r *rig) ghFile() string { return filepath.Join(r.tools, "github.json") }

func (r *rig) saveGH(st ghState) {
	r.t.Helper()
	data, err := json.Marshal(st)
	if err != nil {
		r.t.Fatal(err)
	}
	put(r.t, r.ghFile(), string(data))
}

func (r *rig) gh() ghState {
	r.t.Helper()
	st := ghState{}
	if err := json.Unmarshal([]byte(read(r.ghFile())), &st); err != nil {
		r.t.Fatal(err)
	}
	return st
}

func (r *rig) editGH(change func(ghState)) {
	r.t.Helper()
	hold, err := os.OpenFile(filepath.Join(r.tools, "gh.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		r.t.Fatal(err)
	}
	defer func() { _ = hold.Close() }()
	if err := syscall.Flock(int(hold.Fd()), syscall.LOCK_EX); err != nil {
		r.t.Fatal(err)
	}
	st := r.gh()
	change(st)
	r.saveGH(st)
}

func (r *rig) issue(labels ...string) {
	r.editGH(func(st ghState) {
		st.add("issues", map[string]any{"number": 12, "title": "Fix login", "body": "The login is broken.", "state": "OPEN", "labels": labels, "updated": time.Now()})
	})
	for _, label := range labels {
		r.event("labeled", "writer", label)
	}
}

func (r *rig) event(kind, actor, label string) {
	r.editGH(func(st ghState) {
		st.add("events", map[string]any{"issue": 12, "event": kind, "actor": actor, "label": label, "at": time.Now()})
	})
}

func (r *rig) setIssue(field string, value any) {
	r.editGH(func(st ghState) {
		st.list("issues")[0][field] = value
		st.list("issues")[0]["updated"] = time.Now()
	})
}

func (r *rig) labelIssue(actor, label string) {
	r.event("labeled", actor, label)
	r.editGH(func(st ghState) {
		item := st.list("issues")[0]
		labels, _ := item["labels"].([]any)
		item["labels"] = append(labels, label)
	})
}

func (r *rig) comment(issue int, author, body string) {
	r.editGH(func(st ghState) {
		id := st["nextId"].(float64) + 1
		st["nextId"] = id
		st.add("comments", map[string]any{"id": id, "issue": issue, "author": author, "body": body, "created_at": time.Now()})
		for _, item := range append(st.list("issues"), st.list("pulls")...) {
			item["updated"] = time.Now()
		}
	})
}

func (r *rig) said() string {
	var out []string
	for _, item := range r.gh().list("comments") {
		if item["author"] == "operator" {
			out = append(out, item["body"].(string))
		}
	}
	return strings.Join(out, "\n====\n")
}

func (r *rig) labels() string {
	return fmt.Sprint(r.gh().list("issues")[0]["labels"])
}

func (r *rig) pull() map[string]any {
	for _, item := range r.gh().list("pulls") {
		if item["state"] == "OPEN" {
			return item
		}
	}
	return map[string]any{}
}

func (r *rig) merge() string {
	head := ""
	r.editGH(func(st ghState) {
		for _, item := range st.list("pulls") {
			if item["state"] == "OPEN" {
				head = r.git(r.origin, "rev-parse", item["head"].(string))
				item["state"], item["mergedAt"], item["headOid"] = "MERGED", "2026-01-01T00:00:00Z", head
			}
		}
	})
	return head
}

// run records a workflow run of one head.
func (r *rig) ci(sha, branch, status, conclusion string) {
	r.editGH(func(st ghState) {
		id := st["nextId"].(float64) + 1
		st["nextId"] = id
		st.add("runs", map[string]any{"id": id, "sha": sha, "branch": branch, "workflow": "Tests", "status": status, "conclusion": conclusion, "job": "check", "logs": "expected 2, got 3"})
	})
}

func (r *rig) slot() registry.Slot {
	r.t.Helper()
	slots, err := registry.LoadSlots(r.svc.Dir.Slots())
	if err != nil {
		r.t.Fatal(err)
	}
	return slots.Slots["12"]
}

func (r *rig) tasks() int {
	return strings.Count(read(filepath.Join(r.tools, "launches")), "task")
}

func (r *rig) prompt(n int) string {
	return read(filepath.Join(r.tools, fmt.Sprintf("prompt-%d.md", n)))
}

func (r *rig) log() string {
	return read(filepath.Join(r.svc.Dir.Logs(), "dispatcher.log"))
}

func (r *rig) tick() {
	r.t.Helper()
	if err := r.svc.Tick(context.Background()); err != nil {
		r.t.Fatal(err)
	}
}

// until ticks until ok holds.
func (r *rig) until(what string, ok func() bool) {
	r.t.Helper()
	// A batch that splits needs most of half a minute on a busy machine.
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		r.tick()
		if ok() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	slot, _ := json.MarshalIndent(r.slot(), "", " ")
	r.t.Fatalf("timed out: %s\nslot %s\nlog %s\nsaid %s\nlaunches %s\nruns %v", what, slot, r.log(), r.said(), read(filepath.Join(r.tools, "launches")), r.gh()["runs"])
}

// settle ticks a few times more, to show that nothing else happens.
func (r *rig) settle() {
	r.t.Helper()
	for range 4 {
		r.svc.jobs.wait.Wait()
		for _, session := range r.svc.Sessions {
			session.Wait()
		}
		r.tick()
	}
}
