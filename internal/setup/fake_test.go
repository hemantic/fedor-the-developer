package setup

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/home"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/lock"
	"github.com/hemantic/fedor-the-developer/internal/proc"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/service"
)

var nineLabels = []string{"go", "plan-required", "approved", "land", "1. claimed", "2. plan", "3. review", "needs-input", "blocked"}

// world answers for git, gh, the harnesses, and launchd.
type world struct {
	t        *testing.T
	home     home.Paths
	checkout string
	remote   string
	remotes  map[string]string
	branch   string
	common   string
	files    map[string]string
	labels   []string
	answers  map[string]string
	missing  map[string]bool
	fail     map[string]bool
	beat     string
	silent   bool
	// tried are the settings of the trial runs.
	tried  []config.Harness
	onCall func(call string)

	loaded bool
	pulls  int
	calls  int
	failAt int
	failed string
	log    []string
}

func newWorld(t *testing.T) (*world, Machine) {
	t.Helper()
	root := t.TempDir()
	w := &world{
		t: t, home: home.New(filepath.Join(root, "fedor")), checkout: filepath.Join(root, "example-app"), remote: "git@github.com:owner/example-app.git",
		branch: "main", files: map[string]string{}, answers: map[string]string{"commit-tree": "new"}, missing: map[string]bool{}, fail: map[string]bool{"claude auth": true, "codex login": true, "bb status": true},
	}
	w.common = filepath.Join(w.checkout, ".git")
	program := filepath.Join(root, "fedor-bin")
	must(t, os.WriteFile(program, []byte("program"), 0o755))
	must(t, os.MkdirAll(w.checkout, 0o755))
	return w, Machine{
		Home: w.home, Runner: w, Program: program, Version: "dev", Path: "/bin", Wait: time.Second, Trial: w.trial,
		Services: service.Manager{Runner: w, OS: "darwin", UserHome: root, UID: 501},
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (w *world) trial(_ context.Context, settings config.Harness, _ string) error {
	w.tried = append(w.tried, settings)
	if w.fail["trial"] {
		return ferr.New(ferr.KindProcess, "the trial run could not edit a file")
	}
	return nil
}

func (w *world) LookPath(program string) (string, error) {
	if w.missing[program] {
		return "", ferr.New(ferr.KindNotFound, program)
	}
	return program, nil
}

func (w *world) Run(_ context.Context, dir, name string, args ...string) (proc.Result, error) {
	call := name + " " + strings.Join(args, " ")
	w.calls++
	w.log = append(w.log, call)
	if w.onCall != nil {
		w.onCall(call)
	}
	refused := ferr.New(ferr.KindProcess, "refused: "+call)
	if w.calls == w.failAt {
		w.failed = call
		return proc.Result{}, refused
	}
	for part, on := range w.fail {
		if on && strings.Contains(call, part) {
			return proc.Result{}, refused
		}
	}
	if part := longest(w.answers, call); part != "" {
		return proc.Result{Stdout: w.answers[part]}, nil
	}
	if _, path, isFile := strings.Cut(call, "/contents/"); isFile {
		return w.content(path)
	}
	text, ok := "", true
	switch name {
	case "git":
		text, ok = w.git(dir, args)
	case "gh":
		text = w.gh(call, args)
	case "launchctl":
		ok = w.launchd(args)
	}
	if !ok {
		return proc.Result{}, refused
	}
	return proc.Result{Stdout: text}, nil
}

func (w *world) git(dir string, args []string) (string, bool) {
	switch args[0] {
	case "rev-parse":
		return w.checkout + "\n" + filepath.Join(w.checkout, ".git") + "\n" + w.common + "\n", true
	case "config":
		if other := w.remotes[dir]; other != "" {
			return other, true
		}
		return w.remote + "\n", w.remote != ""
	case "show":
		_, path, _ := strings.Cut(args[1], ":")
		text, ok := w.files[path]
		return text, ok
	default:
		return "", true
	}
}

func (w *world) gh(call string, args []string) string {
	switch {
	case strings.Contains(call, "/labels"):
		var list []map[string]string
		for _, name := range w.labels {
			list = append(list, map[string]string{"name": name})
		}
		data, _ := json.Marshal(list)
		return string(data)
	case strings.HasPrefix(call, "gh label create"):
		w.labels = append(w.labels, args[2])
		return ""
	case strings.Contains(call, "actions/workflows"):
		return `{"workflows":[]}`
	case strings.HasPrefix(call, "gh pr create"):
		w.pulls++
		return "https://github.com/owner/example-app/pull/7\n"
	case strings.HasPrefix(call, "gh pr list"):
		if w.pulls == 0 {
			return "[]"
		}
		return fmt.Sprintf(`[{"number":7,"headRefName":%q,"state":"OPEN"}]`, args[5])
	case strings.HasPrefix(call, "gh run"):
		return "[]"
	default:
		return fmt.Sprintf(`{"id":42,"default_branch":%q,"permissions":{"push":true}}`, w.branch)
	}
}

// launchd starts a dispatcher that gives one heartbeat.
func (w *world) launchd(args []string) bool {
	switch args[0] {
	case "print":
		return w.loaded
	case "bootout":
		w.loaded = false
	case "bootstrap":
		w.loaded = true
		if !w.silent {
			list, err := instance.List(w.home)
			must(w.t, err)
			dir := instance.Dir{Home: w.home, Name: list[0].Name}
			must(w.t, registry.SaveHeartbeat(dir.Heartbeat(), registry.Heartbeat{At: time.Now().Add(time.Second), Error: w.beat}))
		}
	}
	return true
}

// withCI gives the repository a workflow that ran with these jobs.
func (w *world) withCI(jobs ...string) {
	w.files[".github/workflows/ci.yml"] = "on:\n  push:\n  pull_request:\n"
	w.answers["/rules/branches/"] = "[]"
	w.answers["/branches/main"] = `{"protected":false}`
	w.answers["actions/workflows"] = `{"workflows":[{"name":"Deploy","path":".github/workflows/deploy.yml"},{"name":"Tests","path":".github/workflows/ci.yml"}]}`
	w.answers["gh run list"] = `[{"databaseId":3}]`
	var list []map[string]string
	for _, job := range jobs {
		list = append(list, map[string]string{"name": job})
	}
	data, _ := json.Marshal(map[string]any{"jobs": list})
	w.answers["gh run view"] = string(data)
}

func (w *world) wrote(part string) bool {
	return slices.ContainsFunc(w.log, func(call string) bool { return strings.Contains(call, part) })
}

func names(plan Plan) string { return strings.Join(slices.Sorted(maps.Keys(plan.Files)), " ") }

func startOfThis(t *testing.T) time.Time {
	t.Helper()
	started, err := lock.StartOf(os.Getpid())
	must(t, err)
	return started
}

func (w *world) content(path string) (proc.Result, error) {
	path, _, _ = strings.Cut(path, "?ref="+w.branch+" ")
	text, ok := w.files[path]
	if !ok {
		return proc.Result{}, ferr.New(ferr.KindProcess, "gh failed: gh: Not Found (HTTP 404)")
	}
	return proc.Result{Stdout: text}, nil
}

// longest is the most exact answer to a call, so the order of the map does not
// matter.
func longest(answers map[string]string, call string) string {
	found := ""
	for part := range answers {
		if strings.Contains(call, part) && len(part) > len(found) {
			found = part
		}
	}
	return found
}
