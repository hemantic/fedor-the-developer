package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/home"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/lock"
	"github.com/hemantic/fedor-the-developer/internal/proc"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/service"
)

// world answers for git, gh, the harnesses, and launchd.
type world struct {
	t        *testing.T
	home     home.Paths
	checkout string
	remote   string
	branch   string
	common   string
	files    map[string]string
	labels   []string
	answers  map[string]string
	missing  map[string]bool
	fail     map[string]bool
	stuck    bool
	// tried are the settings of the trial runs.
	tried []config.Harness
	opt   Options

	loaded map[string]bool
	// collectors are the instances whose second service runs.
	collectors map[string]bool
	pulls      int
	log        []string
	// after runs when a call has ended.
	after func(call string)
}

func newWorld(t *testing.T) *world {
	t.Helper()
	root := t.TempDir()
	w := &world{
		t: t, home: home.New(filepath.Join(root, "fedor")), checkout: filepath.Join(root, "example-app"), remote: "git@github.com:owner/example-app.git",
		branch: "main", files: map[string]string{}, answers: map[string]string{"commit-tree": "new"}, missing: map[string]bool{}, loaded: map[string]bool{}, collectors: map[string]bool{}, fail: map[string]bool{"claude auth": true, "codex login": true, "bb status": true},
	}
	w.common = filepath.Join(w.checkout, ".git")
	w.opt = Options{
		Home: w.home.Root, Cwd: w.checkout, Runner: w, Program: filepath.Join(root, "fedor-bin"), Wait: 100 * time.Millisecond, Trial: w.trial, Look: w.look,
		Services: &service.Manager{Runner: w, OS: "darwin", UserHome: root, UID: 501},
	}
	must(t, os.WriteFile(w.opt.Program, []byte("program"), 0o755))
	must(t, os.MkdirAll(w.checkout, 0o755))
	return w
}

// dirOf finds the instance whose launchd label is in args.
func (w *world) dirOf(args []string) instance.Dir {
	list, err := instance.List(w.home)
	must(w.t, err)
	for _, rec := range list {
		if strings.Contains(strings.Join(args, " "), rec.Name) {
			return instance.Dir{Home: w.home, Name: rec.Name}
		}
	}
	return instance.Dir{Home: w.home, Name: "none"}
}

// launchd starts a dispatcher that holds the lock and gives one heartbeat.
func (w *world) launchd(args []string) bool {
	dir := w.dirOf(args)
	if strings.Contains(strings.Join(args, " "), ".ingress") {
		return w.launchCollectors(dir, args[0])
	}
	switch args[0] {
	case "print":
		return w.loaded[dir.Name]
	case "bootout":
		delete(w.loaded, dir.Name)
		if !w.stuck {
			must(w.t, os.Remove(dir.Lock()))
		}
	case "bootstrap":
		w.loaded[dir.Name] = true
		if !w.stuck {
			started, err := lock.StartOf(os.Getpid())
			must(w.t, err)
			must(w.t, durable.WriteJSON(dir.Lock(), durable.Lock{PID: os.Getpid(), StartedAt: started}))
			must(w.t, registry.SaveHeartbeat(dir.Heartbeat(), registry.Heartbeat{At: time.Now().Add(time.Second)}))
		}
	}
	return true
}

func (w *world) launchCollectors(dir instance.Dir, verb string) bool {
	switch verb {
	case "print":
		return w.collectors[dir.Name]
	case "bootout":
		delete(w.collectors, dir.Name)
		must(w.t, os.Remove(dir.IngressLock()))
	case "bootstrap":
		w.collectors[dir.Name] = true
		started, err := lock.StartOf(os.Getpid())
		must(w.t, err)
		must(w.t, durable.WriteJSON(dir.IngressLock(), durable.Lock{PID: os.Getpid(), StartedAt: started}))
	}
	return true
}

func (w *world) look(_ context.Context, _ string, _ config.Harness, source string, _ config.RepoIngress) error {
	if w.fail["look "+source] {
		return ferr.New(ferr.KindProcess, "the login has expired")
	}
	return nil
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

func (w *world) Run(_ context.Context, _, name string, args ...string) (proc.Result, error) {
	call := name + " " + strings.Join(args, " ")
	w.log = append(w.log, call)
	if w.after != nil {
		defer w.after(call)
	}
	refused := ferr.New(ferr.KindProcess, "refused: "+call)
	for part, on := range w.fail {
		if on && strings.Contains(call, part) {
			return proc.Result{}, refused
		}
	}
	if part := longest(w.answers, call); part != "" {
		return proc.Result{Stdout: w.answers[part]}, nil
	}
	text, ok := "", true
	switch name {
	case "git":
		text, ok = w.git(args)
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

func (w *world) git(args []string) (string, bool) {
	switch args[0] {
	case "rev-parse":
		return w.checkout + "\n" + filepath.Join(w.checkout, ".git") + "\n" + w.common + "\n", true
	case "config":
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
