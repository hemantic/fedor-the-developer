//go:build e2e

package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	instanceName = "example-app-e2e222"
	marker       = "<!-- fedor-agent -->"
)

// agentScript behaves like a harness: it knows only what the prompt says. It
// writes an outcome only when the prompt asks for .dispatch/outcome.json.
const agentScript = `#!/bin/sh
case "$1" in --help|--version|status|login) echo ok; exit 0;; esac
here=$(cd "$(dirname "$0")" && pwd)
prompt=.dispatch/prompt.md
if grep -q 'short trial run' "$prompt"; then
  echo ok > edit.txt; echo ok > command.txt
  exit 0
fi
if grep -q 'Compare SDLC.md' "$prompt"; then
  digest=$(sed -n 's/^digest \([a-f0-9]*\)$/\1/p' "$prompt" | head -1)
  echo "{\"status\":\"valid\",\"digest\":\"$digest\"}" > .dispatch/sdlc-compare.json
  echo compare >> "$here/launches"
  exit 0
fi
n=$(grep -c task "$here/launches" 2>/dev/null)
n=$((${n:-0} + 1))
cp "$prompt" "$here/prompt-$n.md"
echo "task $n" >> "$here/launches"
grep -q 'outcome.json' "$prompt" || exit 0
. "$here/behaviour"
`

type world struct {
	t        *testing.T
	bin      string
	home     string
	tools    string
	origin   string
	checkout string
	instance string
	daemon   *exec.Cmd
}

type ghState map[string]any

func (w *world) git(dir string, args ...string) string {
	w.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = w.env()
	out, err := cmd.CombinedOutput()
	if err != nil {
		w.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (w *world) env() []string {
	return append(os.Environ(), "HOME="+w.home, "PATH="+w.tools+string(os.PathListSeparator)+os.Getenv("PATH"),
		"GIT_CONFIG_GLOBAL="+filepath.Join(w.home, "gitconfig"), "GIT_CONFIG_NOSYSTEM=1")
}

func (w *world) write(path, text string) {
	w.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) read(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

// newWorld builds an origin, a checkout, a stateful gh, and a fake agent.
func newWorld(t *testing.T, behaviour string) *world {
	t.Helper()
	root := t.TempDir()
	w := &world{t: t, bin: artifactPath(t), home: filepath.Join(root, "home"), tools: filepath.Join(root, "tools"), origin: filepath.Join(root, "origin.git"), checkout: filepath.Join(root, "example-app")}
	w.instance = filepath.Join(w.home, ".fedor", instanceName)
	w.write(filepath.Join(w.home, "gitconfig"), "[user]\n\tname = t\n\temail = t@example.com\n[init]\n\tdefaultBranch = main\n")
	w.write(filepath.Join(w.tools, "agent"), agentScript)
	w.write(filepath.Join(w.tools, "behaviour"), behaviour)
	for _, name := range []string{"claude", "codex", "bb"} {
		w.write(filepath.Join(w.tools, name), "#!/bin/sh\nexit 1\n")
	}
	w.write(filepath.Join(w.tools, "launchctl"), launchctlScript)
	w.write(filepath.Join(w.tools, "systemctl"), systemctlScript)
	build := exec.Command("go", "build", "-tags=e2e", "-o", filepath.Join(w.tools, "gh"), "./fakegh")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build fakegh: %v\n%s", err, out)
	}
	if err := os.MkdirAll(w.checkout, 0o755); err != nil {
		t.Fatal(err)
	}
	w.git(root, "init", "--bare", w.origin)
	w.git(w.checkout, "init")
	w.write(filepath.Join(w.checkout, "README.md"), "# example\n")
	w.git(w.checkout, "add", ".")
	w.git(w.checkout, "commit", "-m", "init")
	w.git(w.checkout, "remote", "add", "origin", w.origin)
	w.git(w.checkout, "push", "-u", "origin", "main")
	w.saveGH(ghState{
		"login": "operator", "default": "main", "origin": w.origin, "nextId": 100,
		"perms":  map[string]string{"operator": "admin", "writer": "write", "stranger": "read"},
		"labels": []string{"go", "plan-required", "approved", "land", "1. claimed", "2. plan", "3. review", "needs-input", "blocked"},
	})
	t.Cleanup(w.stop)
	t.Cleanup(w.stopService)
	return w
}

func (w *world) ghPath() string { return filepath.Join(w.tools, "github.json") }

func (w *world) saveGH(st ghState) {
	w.t.Helper()
	data, err := json.MarshalIndent(st, "", " ")
	if err != nil {
		w.t.Fatal(err)
	}
	w.write(w.ghPath(), string(data))
}

// editGH changes GitHub state under the lock the fake gh uses.
func (w *world) editGH(change func(ghState)) {
	w.t.Helper()
	hold, err := os.OpenFile(filepath.Join(w.tools, "gh.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() { _ = hold.Close() }()
	if err := syscall.Flock(int(hold.Fd()), syscall.LOCK_EX); err != nil {
		w.t.Fatal(err)
	}
	st := w.gh()
	change(st)
	w.saveGH(st)
}

func (w *world) gh() ghState {
	st := ghState{}
	if err := json.Unmarshal([]byte(w.read(w.ghPath())), &st); err != nil {
		w.t.Fatal(err)
	}
	return st
}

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

func (st ghState) labels(issue int) string {
	for _, item := range st.list("issues") {
		if int(item["number"].(float64)) == issue {
			data, _ := json.Marshal(item["labels"])
			return string(data)
		}
	}
	return ""
}

func (w *world) openIssue(number int, title, body string, labels ...string) {
	w.editGH(func(st ghState) {
		st.add("issues", map[string]any{"number": number, "title": title, "body": body, "state": "OPEN", "labels": labels})
		for _, label := range labels {
			st.add("events", map[string]any{"issue": number, "event": "labeled", "actor": "writer", "label": label})
		}
	})
}

func (w *world) comment(issue int, author, body string) {
	w.editGH(func(st ghState) {
		id := st["nextId"].(float64) + 1
		st["nextId"] = id
		st.add("comments", map[string]any{"id": id, "issue": issue, "author": author, "body": body, "created_at": time.Now()})
	})
}

func (w *world) commentsBy(author string) []string {
	var out []string
	for _, item := range w.gh().list("comments") {
		if item["author"] == author {
			out = append(out, item["body"].(string))
		}
	}
	return out
}

func (w *world) launches() int {
	return strings.Count(w.read(filepath.Join(w.tools, "launches")), "task")
}

func (w *world) prompt(n string) string {
	return w.read(filepath.Join(w.tools, "prompt-"+n+".md"))
}

func (w *world) createInstance(service string) {
	for _, dir := range []string{"state", "history", "logs", "worktrees"} {
		if err := os.MkdirAll(filepath.Join(w.instance, dir), 0o755); err != nil {
			w.t.Fatal(err)
		}
	}
	w.write(filepath.Join(w.instance, "instance.json"), `{"name":"`+instanceName+`","repository":"owner/example-app","checkout":"`+w.checkout+`","dispatcherVersion":"","declined":[]}`)
	w.write(filepath.Join(w.instance, "AGENTS.md"), "")
	w.write(filepath.Join(w.instance, "settings", "service.json"), service)
	w.write(filepath.Join(w.instance, "settings", "harness.json"), `{"kind":"cursor-cli","command":"agent"}`)
}

func (w *world) start() {
	w.t.Helper()
	cmd := exec.Command(w.bin, "daemon", "run", "--instance", instanceName)
	cmd.Dir = w.checkout
	cmd.Env = w.env()
	log, err := os.Create(filepath.Join(w.home, "daemon.log"))
	if err != nil {
		w.t.Fatal(err)
	}
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		w.t.Fatal(err)
	}
	w.daemon = cmd
}

// The service managers below run the program that the unit names and keep its
// process id. The end-to-end tests never touch the real ones.
const (
	launchctlScript = `#!/bin/sh
here=$(cd "$(dirname "$0")" && pwd)
echo "$*" >> "$here/service-calls"
case "$1" in
bootstrap) name=$(basename "$3" .plist);;
*) name=${2##*/};;
esac
file="$here/$name.pid"
alive() { [ -f "$file" ] && kill -0 "$(cat "$file")" 2>/dev/null; }
case "$1" in
print) alive || exit 113;;
bootstrap)
  field() { grep -A1 "<key>$1</key>" "$2" | sed -n 's/.*<string>\(.*\)<\/string>.*/\1/p'; }
  log=$(field StandardOutPath "$3")
  program=$(sed -n 's/.*<string>\(.*\/fedor\)<\/string>.*/\1/p' "$3" | head -1)
  name=$(grep -A1 '<string>--instance</string>' "$3" | sed -n '2s/.*<string>\(.*\)<\/string>.*/\1/p')
  cd "$(field WorkingDirectory "$3")" || exit 1
  PATH=$(field PATH "$3") nohup "$program" daemon run --instance "$name" >> "$log" 2>&1 < /dev/null &
  echo $! > "$file";;
bootout)
  kill "$(cat "$file")"
  while alive; do sleep 0.05; done;;
esac
exit 0
`
	systemctlScript = `#!/bin/sh
here=$(cd "$(dirname "$0")" && pwd)
echo "$*" >> "$here/service-calls"
file="$here/$3.pid"
alive() { [ -f "$file" ] && kill -0 "$(cat "$file")" 2>/dev/null; }
unit="$HOME/.config/systemd/user/$3"
case "$2" in
start)
  alive && exit 0
  cd "$(sed -n 's/^WorkingDirectory=//p' "$unit")" || exit 1
  eval "nohup $(sed -n 's/^ExecStart=//p' "$unit") > /dev/null 2>&1 < /dev/null &"
  echo $! > "$file";;
stop)
  alive || exit 0
  kill "$(cat "$file")"
  while alive; do sleep 0.05; done;;
esac
exit 0
`
)

func (w *world) stopService() {
	files, _ := filepath.Glob(filepath.Join(w.tools, "*.pid"))
	for _, file := range files {
		pid, err := strconv.Atoi(strings.TrimSpace(w.read(file)))
		for err == nil && syscall.Kill(pid, syscall.SIGTERM) == nil {
			time.Sleep(50 * time.Millisecond)
		}
	}
}

func (w *world) stop() {
	if w.daemon == nil {
		return
	}
	_ = w.daemon.Process.Signal(syscall.SIGTERM)
	_ = w.daemon.Wait()
	w.daemon = nil
}

func (w *world) fedor(args ...string) (string, int) {
	cmd := exec.Command(w.bin, args...)
	cmd.Dir = w.checkout
	cmd.Env = w.env()
	var diagnostics strings.Builder
	cmd.Stderr = &diagnostics
	out, err := cmd.Output()
	if exit, ok := err.(*exec.ExitError); ok {
		return string(out) + diagnostics.String(), exit.ExitCode()
	}
	if err != nil {
		w.t.Fatal(err)
	}
	return string(out), 0
}

// callLine is one entry of the call list, which is too long to print.
var callLine = regexp.MustCompile(`(?m)^ +"(api|issue|pr|run|label|auth) .*\n`)

func (w *world) until(what string, ok func() bool) {
	w.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	w.t.Fatalf("timed out: %s\n--- daemon\n%s\n--- log\n%s\n--- heartbeat\n%s\n--- slots\n%s\n--- policy\n%s\n--- launches\n%s\n--- github\n%s", what,
		w.read(filepath.Join(w.home, "daemon.log")), w.read(filepath.Join(w.instance, "logs", "dispatcher.log")),
		w.read(filepath.Join(w.instance, "state", "heartbeat.json")), w.read(filepath.Join(w.instance, "state", "slots.json")),
		w.read(filepath.Join(w.instance, "state", "policy.json")), w.read(filepath.Join(w.tools, "launches")), callLine.ReplaceAllString(w.read(w.ghPath()), ""))
}

// ticks waits until the service has completed n more heartbeats.
func (w *world) ticks(n int) {
	w.t.Helper()
	path := filepath.Join(w.instance, "state", "heartbeat.json")
	last := w.read(path)
	w.until("heartbeats", func() bool {
		if now := w.read(path); now != "" && now != last {
			last = now
			n--
		}
		return n <= 0
	})
}
